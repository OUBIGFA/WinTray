package orchestrator

import (
	"path/filepath"
	"strings"
	"unicode"

	"wintray/internal/shellapp"
)

// closeAllowedScoreThreshold is the minimum confidence score required before
// any window action (close/hide) is taken. The scoring system works as follows:
//   - +1000: exact PID match (launched by us)
//   - +500:  executable path match (including a verified launcher/main pair)
//   - +250:  process name match (case-insensitive)
//   - +200:  window not in pre-launch baseline (new window)
//   - +50:   window has a non-empty title
//   - +10:   window has a non-empty class name
//   - -80:   window has WS_EX_TOOLWINDOW style (auxiliary window)
//   - -60:   window has a non-zero owner (child/owned window)
//
// The score ranks candidates only after a PID or executable-path match has
// established their identity. Title/name/new-window bonuses are not identity
// evidence: several weak signals must never authorize an unrelated window.
const closeAllowedScoreThreshold = 500

func normalizePath(path string) string {
	if path == "" {
		return ""
	}
	p := strings.Trim(path, " \t\r\n\"")
	if p == "" {
		return ""
	}
	if shellapp.IsPath(p) {
		return shellapp.PathPrefix + shellapp.ID(p)
	}
	full, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return strings.TrimRight(full, `\/`)
}

func normalizeIdentity(value string) string {
	if value == "" {
		return ""
	}
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(value))
	for _, r := range value {
		if r == '-' || r == '_' || unicode.IsSpace(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func containsNormalizedIdentity(haystack, needle string) bool {
	n := normalizeIdentity(needle)
	if n == "" {
		return false
	}
	h := normalizeIdentity(haystack)
	if h == "" {
		return false
	}
	return strings.Contains(h, n)
}

func matchesExecutable(window ManagedWindowInfo, expectedExePath, expectedProcessName string) bool {
	norm := normalizePath(window.ProcessPath)
	if shellapp.IsPath(expectedExePath) {
		return strings.EqualFold(window.ApplicationID, shellapp.ID(expectedExePath)) || strings.EqualFold(norm, expectedExePath)
	}
	if norm != "" && expectedExePath != "" {
		return executablePathsMatch(norm, expectedExePath)
	}
	return expectedProcessName != "" && strings.EqualFold(window.ProcessName, expectedProcessName)
}

func hasTrustedWindowIdentity(window ManagedWindowInfo, expectedExePath string, launchedPID *uint32) bool {
	if launchedPID != nil && *launchedPID != 0 && window.ProcessID == *launchedPID {
		return true
	}
	return matchesExecutable(window, expectedExePath, "")
}

func matchesExecutableWithIdentityFallback(window ManagedWindowInfo, expectedExePath, expectedProcessName string) bool {
	if matchesExecutable(window, expectedExePath, expectedProcessName) {
		return true
	}
	if shellapp.IsPath(expectedExePath) {
		return false
	}
	if containsNormalizedIdentity(window.ProcessName, expectedProcessName) {
		return true
	}
	if containsNormalizedIdentity(window.Title, expectedProcessName) {
		return true
	}
	if containsNormalizedIdentity(window.ClassName, expectedProcessName) {
		return true
	}

	return false
}

func computeCandidateScore(window ManagedWindowInfo, expectedExePath, expectedProcessName string, launchedPID *uint32, baseline map[uintptr]struct{}) int {
	score := 0
	if launchedPID != nil && window.ProcessID == *launchedPID {
		score += 1000
	}
	if matchesExecutable(window, expectedExePath, "") {
		score += 500
	}
	if expectedProcessName != "" && normalizeIdentity(window.ProcessName) == normalizeIdentity(expectedProcessName) {
		score += 250
	}
	if normalizeIdentity(window.Title) == normalizeIdentity(expectedProcessName) && expectedProcessName != "" {
		score += 180
	} else if containsNormalizedIdentity(window.Title, expectedProcessName) {
		score += 90
	}
	if containsNormalizedIdentity(window.ClassName, expectedProcessName) {
		score += 40
	}
	if launchedPID != nil && isLikelyShellHost(window.ProcessName) && containsNormalizedIdentity(window.Title, expectedProcessName) {
		score += 180
	}
	if baseline != nil {
		if _, ok := baseline[window.Handle]; !ok {
			score += 200
		}
	}
	if window.Title != "" {
		score += 50
	}
	if window.ClassName != "" {
		score += 10
	}
	if window.IsToolWindow {
		score -= 80
	}
	if window.OwnerHandle != 0 {
		score -= 60
	}
	return score
}

func isLikelyShellHost(processName string) bool {
	p := strings.ToLower(strings.TrimSpace(processName))
	return p == "windowsterminal" || p == "cmd" || p == "conhost" || p == "powershell" || p == "pwsh" || p == "wt"
}

// isConsoleHostWindow reports whether the window is a console host window
// (legacy conhost or Windows Terminal) or belongs to a shell process. Closing
// such a window terminates every program attached to it, so window actions on
// it must hide rather than close.
func isConsoleHostWindow(window ManagedWindowInfo) bool {
	className := strings.ToLower(strings.TrimSpace(window.ClassName))
	if className == "consolewindowclass" || className == "cascadia_hosting_window_class" {
		return true
	}
	return isLikelyShellHost(window.ProcessName)
}

func isUnmanageableWindow(window ManagedWindowInfo) bool {
	className := strings.ToLower(strings.TrimSpace(window.ClassName))

	if className == "pseudoconsolewindow" {
		return true
	}

	if className == "tao thread event target" {
		return true
	}

	// Windows creates input indicators in application processes. Their PID
	// matches the app, but they are system UI and cannot close into its tray.
	if className == "uac input indicator" || className == "uac_inputindicatoroverlaywnd" {
		return true
	}

	return false
}
