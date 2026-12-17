package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
	"wintray/internal/config"
	"wintray/internal/shellapp"
	"wintray/internal/stringutil"
)

// startOptions describes how a managed entry should be brought up.
// hideProcessWindow requests background launch; recoverable console programs
// additionally use hideConsoleWindow to retain their native input and output.
// manageWindow closes/hides the top-level window opened afterwards.
// windowOptional treats window handling as best effort: a program that never
// opens a window (background scripts) still counts as a successful launch.
// externalOwned marks an entry whose launch belongs to the logon task WinTray
// registered for it: WinTray must never launch it, only wait for the task to
// do so; externalWait bounds that wait.
type startOptions struct {
	hideProcessWindow      bool
	hideConsoleWindow      bool
	manageWindow           bool
	autoLogin              bool
	waitQQLogin            bool
	windowOptional         bool
	respectExternalStartup bool
	externalOwned          bool
	externalWait           time.Duration
	launchViaTask          bool
	limitFrequency         bool
	turn                   *startupTurn
}

func (o startOptions) launchMode() launchMode {
	switch {
	case o.hideConsoleWindow:
		return launchHiddenConsole
	case o.hideProcessWindow:
		return launchNoWindow
	default:
		return launchVisible
	}
}

func managedStartOptions(entry config.ManagedAppEntry) startOptions {
	opts := startOptions{
		respectExternalStartup: true,
		hideProcessWindow:      entry.LaunchHiddenInBackground,
		manageWindow:           !entry.LaunchHiddenInBackground && entry.TrayBehavior.AutoMinimizeAndHideOnLaunch,
		externalOwned:          entry.LaunchViaLogonTask,
		autoLogin:              config.WeChatAutoLoginEnabled(entry),
		waitQQLogin:            entry.QQWaitForLogin && config.IsQQExecutable(entry.ExePath),
	}
	// A task-launched program runs outside WinTray: no launch mode of
	// WinTray's own can apply to it, and its window is left alone.
	if opts.externalOwned {
		opts.hideProcessWindow = false
		opts.manageWindow = false
	}
	if config.StartupFrequencyEnabled(entry) {
		opts.limitFrequency = true
		opts.externalOwned = false
		opts.launchViaTask = shellapp.IsPath(entry.ExePath) || strings.EqualFold(filepath.Ext(entry.ExePath), ".exe")
		opts.respectExternalStartup = !opts.launchViaTask
	}
	return opts
}

func (s *Service) StartAndManage(ctx context.Context, entry config.ManagedAppEntry, retrySeconds int) Result {
	return s.start(ctx, entry, retrySeconds, managedStartOptions(entry))
}

// StartNow launches the entry on demand using the very same behavior configured
// on it (normal, hidden in background, or close the window after launch). Window
// handling is best effort here: the launch itself already succeeded, so it must
// not be reported as a failure.
func (s *Service) StartNow(ctx context.Context, entry config.ManagedAppEntry, retrySeconds int) Result {
	if entry.LaunchViaLogonTask {
		return s.start(ctx, entry, retrySeconds, startOptions{windowOptional: true, launchViaTask: true, autoLogin: config.WeChatAutoLoginEnabled(entry)})
	}
	return s.start(ctx, entry, retrySeconds, startOptions{
		hideProcessWindow: entry.LaunchHiddenInBackground,
		manageWindow:      !entry.LaunchHiddenInBackground && entry.TrayBehavior.AutoMinimizeAndHideOnLaunch,
		autoLogin:         config.WeChatAutoLoginEnabled(entry),
		waitQQLogin:       entry.QQWaitForLogin && config.IsQQExecutable(entry.ExePath),
		windowOptional:    true,
	})
}

// lockProcessLaunch protects the final running check through process creation.
// A task launch holds its gate until the process is observed, not just submitted.
// Scheduled, external-startup and window-management waits stay outside the gate;
// unrelated executables never wait for each other's manual launch.
func (s *Service) lockProcessLaunch(ctx context.Context, expectedPath string) (func(), bool) {
	if ctx.Err() != nil {
		return nil, false
	}
	value, _ := s.launchGates.LoadOrStore(strings.ToLower(expectedPath), make(chan struct{}, 1))
	gate := value.(chan struct{})
	select {
	case gate <- struct{}{}:
		return sync.OnceFunc(func() { <-gate }), true
	case <-ctx.Done():
		return nil, false
	}
}

func (s *Service) start(ctx context.Context, entry config.ManagedAppEntry, retrySeconds int, opts startOptions) (result Result) {
	// Every validation/error path must let the next queued entry proceed.
	defer opts.turn.finish(false)
	if opts.limitFrequency && entry.LaunchViaLogonTask {
		// Launch-at-boot retains its independent timing when a quota transfers
		// the trigger back to WinTray; it never waits behind staggered entries.
		opts.turn.finish(false)
		opts.turn = nil
	}
	if ctx.Err() != nil {
		return cancelledResult(entry)
	}
	if entry.ExePath == "" {
		return Result{AppName: entry.Name, Managed: false, Code: ResultEmptyExePath, Message: "empty exe path"}
	}
	if !shellapp.IsPath(entry.ExePath) {
		if _, err := os.Stat(entry.ExePath); err != nil {
			s.logger.Warn(fmt.Sprintf("skip invalid exe path: %s", entry.ExePath))
			return Result{AppName: entry.Name, Managed: false, Code: ResultInvalidExePath, Message: "invalid exe path"}
		}
	}

	expectedName := stringutil.TrimExt(filepath.Base(entry.ExePath))
	expectedPath := normalizePath(entry.ExePath)
	if shellapp.IsPath(entry.ExePath) && opts.hideProcessWindow {
		opts.hideProcessWindow = false
		opts.manageWindow = true
	}
	// Keep the native console for both background launch and tray hosting.
	// A console close would terminate the program; a console-free launch
	// would make both its output and the requested Show Window unavailable.
	consoleProgram := (opts.manageWindow || opts.hideProcessWindow) && hasNativeConsole(entry.ExePath)
	// Authentication may need a QR code or phone confirmation. Keep its UI
	// visible throughout login instead of applying the startup window shield.
	if opts.manageWindow && !consoleProgram && !opts.autoLogin && !opts.waitQQLogin {
		var err error
		s, err = s.withStartupVisibility(entry.ExePath)
		if err != nil {
			return Result{AppName: entry.Name, Code: ResultProcessStartFailed, Message: err.Error()}
		}
		defer s.finishStartupVisibility(&result)
	}

	running := s.hasExistingManagedProcess(expectedPath, expectedName) || s.hasExistingManagedWindow(expectedPath, expectedName)
	externalSource, externalWait := "", time.Duration(0)
	if opts.externalOwned {
		// WinTray registered a logon task for this program; the launch
		// belongs to it however Windows startup is set up, so no Run entry
		// needs probing and WinTray must never launch a second instance.
		externalSource = "logon task"
		externalWait = opts.externalWait
		if externalWait <= 0 {
			externalWait = s.externalStartupWait
		}
	} else if !running && opts.respectExternalStartup && !shellapp.IsPath(entry.ExePath) {
		source, err := s.externalStartupLookup(entry.ExePath)
		if err != nil {
			s.logger.Error(fmt.Sprintf("startup check failed: %s err=%v (not launching to avoid a duplicate)", entry.Name, err))
			return Result{AppName: entry.Name, Code: ResultStartupCheckFailed, Message: "startup check failed"}
		}
		if source != "" {
			if opts.limitFrequency {
				return Result{AppName: entry.Name, Code: ResultFrequencyCheckFailed, Message: "external script startup cannot be frequency-controlled: " + source}
			}
			externalSource, externalWait = source, s.externalStartupWait
		}
	}
	if !running && externalSource != "" {
		opts.turn.finish(false)
		s.logger.Info(fmt.Sprintf("external startup owns launch: %s source=%s wait=%s", entry.Name, externalSource, externalWait))
		running = s.waitForExternalStartup(ctx, expectedPath, expectedName, externalWait)
		if ctx.Err() != nil {
			return cancelledResult(entry)
		}
		if !running {
			s.logger.Warn(fmt.Sprintf("external startup timed out: %s source=%s (no fallback launch to avoid a duplicate)", entry.Name, externalSource))
			return Result{AppName: entry.Name, Code: ResultExternalStartupTimeout, Message: "external startup timeout"}
		}
	}
	if running {
		return s.manageRunning(ctx, entry, retrySeconds, opts, consoleProgram, expectedPath, expectedName)
	}

	if !opts.turn.wait(ctx) {
		return cancelledResult(entry)
	}
	unlockLaunch, ok := s.lockProcessLaunch(ctx, expectedPath)
	if !ok {
		return cancelledResult(entry)
	}
	defer unlockLaunch()
	baseline := s.captureBaseline(func(w ManagedWindowInfo) bool {
		return matchesExecutableWithIdentityFallback(w, expectedPath, expectedName)
	})
	// Window enumeration takes time; an externally started process may have
	// appeared since the first check. Recheck before creating a new process.
	if ctx.Err() != nil {
		return cancelledResult(entry)
	}
	if s.hasExistingManagedProcess(expectedPath, expectedName) || s.hasExistingManagedWindow(expectedPath, expectedName) {
		unlockLaunch()
		return s.manageRunning(ctx, entry, retrySeconds, opts, consoleProgram, expectedPath, expectedName)
	}
	if consoleProgram {
		s.logger.Info(fmt.Sprintf("console executable detected, launching with hidden console for tray hosting: %s", entry.Name))
		opts.hideConsoleWindow = true
		opts.manageWindow = false
	}

	if ctx.Err() != nil {
		return cancelledResult(entry)
	}
	if opts.launchViaTask {
		admitted, err := s.launchWithFrequency(entry, opts, func() error { return s.logonTaskLaunch(entry) })
		if err != nil {
			s.logger.Error(fmt.Sprintf("original startup task failed: %s err=%v", entry.Name, err))
			return frequencyLaunchError(entry, opts, err)
		}
		if !admitted {
			return frequencyLimitResult(entry)
		}
		opts.turn.finish(true)
		// schtasks /Run only confirms submission. Observe the actual process
		// before reporting success; never compensate with a bare exe launch.
		if !s.waitForExternalStartup(ctx, expectedPath, expectedName, s.logonTaskLaunchWait) {
			if ctx.Err() != nil {
				return cancelledResult(entry)
			}
			return Result{AppName: entry.Name, Code: ResultExternalStartupTimeout, Message: "original startup task did not start the process"}
		}
		unlockLaunch()
		if opts.manageWindow || consoleProgram || opts.autoLogin {
			return s.manageRunning(ctx, entry, retrySeconds, opts, consoleProgram, expectedPath, expectedName)
		}
		return startedResult(entry, opts)
	}
	var cmd *startedProcess
	admitted, err := s.launchWithFrequency(entry, opts, func() error {
		var err error
		cmd, err = startConfiguredProcess(entry, opts.launchMode())
		return err
	})
	opts.turn.finish(err == nil && admitted)
	if err != nil {
		s.logger.Error(fmt.Sprintf("start failed: %s err=%v", entry.Name, err))
		return frequencyLaunchError(entry, opts, err)
	}
	if !admitted {
		return frequencyLimitResult(entry)
	}
	pid := uint32(cmd.Process.Pid)
	defer cmd.Process.Release()
	unlockLaunch()
	s.logger.Info(fmt.Sprintf("started: %s pid=%d mode=%d", entry.Name, pid, opts.launchMode()))

	if opts.hideConsoleWindow {
		result := s.hostLaunchedConsole(ctx, entry, pid)
		if opts.hideProcessWindow {
			result.Code, result.Message = ResultStartedHidden, "started hidden"
		}
		return result
	}

	loginWindow, err := s.completeWeChatLogin(ctx, entry, opts)
	if err != nil {
		return weChatLoginFailure(entry, err)
	}
	if !opts.manageWindow {
		return startedResult(entry, opts)
	}
	if opts.autoLogin || opts.waitQQLogin {
		return s.finishLoginToTray(ctx, entry, opts, loginWindow, ResultManaged)
	}

	if !s.waitQuietPeriod(ctx, entry, &pid, expectedPath, expectedName) {
		return windowNotManagedResult(entry, opts)
	}

	managed, ok := s.manageFirstMatchingWindow(ctx, func(w ManagedWindowInfo) bool {
		return weChatManagedWindowMatches(opts.autoLogin, loginWindow, w) && (w.ProcessID == pid || matchesExecutableWithIdentityFallback(w, expectedPath, expectedName))
	}, expectedPath, expectedName, &pid, baseline, retrySeconds, "close", closeDelay(entry))
	if !ok {
		if !opts.windowOptional {
			if ctx.Err() != nil {
				return cancelledResult(entry)
			}
			if s.hasQuietProgramState(expectedPath, expectedName) {
				s.logger.Info(fmt.Sprintf("started silently in background/tray: %s pid=%d", entry.Name, pid))
				return Result{AppName: entry.Name, Managed: true, Code: ResultStartedHidden, Message: "started hidden"}
			}
		}
		return windowNotManagedResult(entry, opts)
	}
	return managedResult(entry, managed, ResultManaged, "managed")
}

// Manual launches and already-running programs never touch the automatic quota.
func (s *Service) launchWithFrequency(entry config.ManagedAppEntry, opts startOptions, launch func() error) (bool, error) {
	if opts.limitFrequency {
		return s.startupHistory.Launch(entry, time.Now(), launch)
	}
	return true, launch()
}

func frequencyLimitResult(entry config.ManagedAppEntry) Result {
	return Result{AppName: entry.Name, Managed: true, Code: ResultFrequencyLimit, Message: "automatic startup limit reached"}
}

func frequencyLaunchError(entry config.ManagedAppEntry, opts startOptions, err error) Result {
	code := ResultProcessStartFailed
	if opts.limitFrequency {
		code = ResultFrequencyCheckFailed
	}
	if isAutoHotkeyScript(entry.ExePath) && errors.Is(err, windows.ERROR_NO_ASSOCIATION) {
		code = ResultScriptNoAssociation
	}
	return Result{AppName: entry.Name, Code: code, Message: err.Error()}
}

// waitForExternalStartup observes a registered launch; it must never fall back
// to launching itself, even after timeout. Windows may defer Run entries longer
// than any fixed grace period, and QQ permits more than one main instance.
// wait bounds the observation, covering the delay a program's own logon task
// was registered with plus some margin for slow process creation.
func (s *Service) waitForExternalStartup(ctx context.Context, expectedPath, expectedName string, wait time.Duration) bool {
	waitCtx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	for waitCtx.Err() == nil {
		if s.hasExistingManagedProcess(expectedPath, expectedName) || s.hasExistingManagedWindow(expectedPath, expectedName) {
			return true
		}
		if !waitWithContext(waitCtx, 250*time.Millisecond) {
			break
		}
	}
	return false
}

func cancelledResult(entry config.ManagedAppEntry) Result {
	return Result{AppName: entry.Name, Code: ResultCancelled, Message: "cancelled"}
}

func (s *Service) manageRunning(ctx context.Context, entry config.ManagedAppEntry, retrySeconds int, opts startOptions, consoleProgram bool, expectedPath, expectedName string) Result {
	opts.turn.finish(false)
	if ctx.Err() != nil {
		return cancelledResult(entry)
	}
	s.logger.Info(fmt.Sprintf("skip start: already running %s", entry.Name))
	loginWindow, err := s.completeWeChatLogin(ctx, entry, opts)
	if err != nil {
		return weChatLoginFailure(entry, err)
	}
	if consoleProgram {
		if hidden, ok := s.adoptRunningConsole(ctx, entry, expectedPath, expectedName); ok {
			result := hiddenToTrayResult(entry, hidden)
			if opts.hideProcessWindow {
				result.Code, result.Message = ResultAlreadyRunningSkipped, "already running skipped"
			}
			return result
		}
	}
	if opts.manageWindow {
		if opts.autoLogin || opts.waitQQLogin {
			return s.finishLoginToTray(ctx, entry, opts, loginWindow, ResultAlreadyRunningManaged)
		}
		// A self-started process gets the same login-window protection.
		if !s.waitQuietPeriod(ctx, entry, nil, expectedPath, expectedName) {
			return cancelledResult(entry)
		}
		managed, ok := s.manageFirstMatchingWindow(ctx, func(w ManagedWindowInfo) bool {
			return weChatManagedWindowMatches(opts.autoLogin, loginWindow, w) && matchesExecutableWithIdentityFallback(w, expectedPath, expectedName)
		}, expectedPath, expectedName, nil, nil, retrySeconds, "close", closeDelay(entry))
		if ok {
			return managedResult(entry, managed, ResultAlreadyRunningManaged, "already running managed existing")
		}
		if ctx.Err() != nil {
			return cancelledResult(entry)
		}
		if !s.hasExistingManagedProcess(expectedPath, expectedName) && !s.hasExistingManagedWindow(expectedPath, expectedName) {
			return Result{AppName: entry.Name, Code: ResultNoWindowManaged, Message: "program exited while dismissing its window"}
		}
		if opts.windowOptional || s.hasQuietProgramState(expectedPath, expectedName) {
			return Result{AppName: entry.Name, Managed: true, Code: ResultAlreadyRunningSkipped, Message: "already running skipped"}
		}
		s.logger.Warn(fmt.Sprintf("window was not dismissed within the configured wait: %s retrySeconds=%d; check the window wait or close delay", entry.Name, retrySeconds))
		return windowNotManagedResult(entry, opts)
	}
	return Result{AppName: entry.Name, Managed: true, Code: ResultAlreadyRunningSkipped, Message: "already running skipped"}
}

// closeDelay is how long the program must have been running before its
// window is looked up and acted on.
func closeDelay(entry config.ManagedAppEntry) time.Duration {
	return time.Duration(config.ClampCloseDelaySeconds(entry.TrayBehavior.CloseDelaySeconds)) * time.Second
}

// quietPeriodRemaining reports how much of the entry's close delay is still
// ahead. Some programs (the NT-based QQ) show a login window first and quit
// when it is closed, so the delay counts from the creation of the program's
// process whoever started it: WinTray (launchedPID) or the program's own
// autorun entry, in which case the oldest running process of the program is
// the anchor (helpers spawned from the same image are younger). A program
// that has been running longer than the delay is handled right away.
func quietPeriodRemaining(entry config.ManagedAppEntry, launchedPID *uint32, expectedPath, expectedName string, now time.Time) time.Duration {
	delay := closeDelay(entry)
	if delay <= 0 {
		return 0
	}
	var started time.Time
	var known bool
	if launchedPID != nil && *launchedPID != 0 {
		started, known = processStartLookup(*launchedPID)
		if !known {
			// A launch that cannot be inspected any more is treated as brand new.
			return delay
		}
	} else {
		started, known = runningProcessStartLookup(expectedPath, expectedName)
		if !known {
			return 0
		}
	}
	if remaining := delay - now.Sub(started); remaining > 0 {
		return remaining
	}
	return 0
}

// waitQuietPeriod holds window handling until the program has been running
// for its close delay. It reports false when the context ends first.
func (s *Service) waitQuietPeriod(ctx context.Context, entry config.ManagedAppEntry, launchedPID *uint32, expectedPath, expectedName string) bool {
	remaining := quietPeriodRemaining(entry, launchedPID, expectedPath, expectedName, time.Now())
	if remaining <= 0 {
		return true
	}
	s.logger.Info(fmt.Sprintf("window handling delayed: %s wait=%s (close delay %s from process start)", entry.Name, remaining.Round(time.Millisecond), closeDelay(entry)))
	if !waitWithContext(ctx, remaining) {
		s.logger.Info(fmt.Sprintf("window handling cancelled during delay: %s", entry.Name))
		return false
	}
	return true
}

// windowNotManagedResult reports a launch whose window was not handled. When
// window handling is best effort the launch itself still counts as a success.
func windowNotManagedResult(entry config.ManagedAppEntry, opts startOptions) Result {
	if opts.windowOptional {
		return startedResult(entry, opts)
	}
	return Result{AppName: entry.Name, Managed: false, Code: ResultNoWindowManaged, Message: "no window managed"}
}

// hostLaunchedConsole locates the hidden console window of a console program
// WinTray just started so the caller can host it behind a tray icon. The
// window is created hidden, so nothing needs to be closed; when the lookup
// fails the program still runs and is hosted by process id only.
func (s *Service) hostLaunchedConsole(ctx context.Context, entry config.ManagedAppEntry, pid uint32) Result {
	// Once a hidden process exists, finish the bounded lookup even during
	// shutdown so its caller can restore the window instead of orphaning it.
	hwnd := consoleWindowLookup(context.WithoutCancel(ctx), pid, consoleWindowWait)
	if hwnd == 0 {
		s.logger.Warn(fmt.Sprintf("console window not found after launch: %s pid=%d (hosted by process only)", entry.Name, pid))
	} else {
		s.logger.Info(fmt.Sprintf("console window hidden for tray hosting: %s pid=%d hwnd=0x%X", entry.Name, pid, hwnd))
	}
	return hiddenToTrayResult(entry, HiddenWindow{Handle: hwnd, ProcessID: pid})
}

// adoptRunningConsole handles a console program that is already running: it
// finds the program's console window (visible or already hidden, e.g. after a
// WinTray restart), hides it when needed and reports it for tray hosting.
// ok is false when no matching process is running.
func (s *Service) adoptRunningConsole(ctx context.Context, entry config.ManagedAppEntry, expectedPath, expectedName string) (HiddenWindow, bool) {
	pid := runningProcessLookup(expectedPath, expectedName)
	if pid == 0 {
		return HiddenWindow{}, false
	}
	hwnd := consoleWindowLookup(ctx, pid, 0)
	if hwnd == 0 {
		s.logger.Warn(fmt.Sprintf("running console program has no console window: %s pid=%d (hosted by process only)", entry.Name, pid))
		return HiddenWindow{ProcessID: pid}, true
	}
	if windowVisibleCheck(hwnd) {
		if ok, err := s.manager.HideWindow(hwnd); !ok {
			s.logger.Warn(fmt.Sprintf("hide running console failed: %s pid=%d hwnd=0x%X err=%v", entry.Name, pid, hwnd, err))
			return HiddenWindow{}, false
		}
		s.logger.Info(fmt.Sprintf("running console window hidden for tray hosting: %s pid=%d hwnd=0x%X", entry.Name, pid, hwnd))
	} else {
		s.logger.Info(fmt.Sprintf("adopted already hidden console window: %s pid=%d hwnd=0x%X", entry.Name, pid, hwnd))
	}
	return HiddenWindow{Handle: hwnd, ProcessID: pid}, true
}

func hiddenToTrayResult(entry config.ManagedAppEntry, hidden HiddenWindow) Result {
	h := hidden
	return Result{AppName: entry.Name, Managed: true, Action: "hide", Code: ResultHiddenToTray, Message: "hidden to tray", Hidden: &h}
}

// managedResult reports a successful window action. When WinTray hid the
// window itself the program has no tray icon to get it back, so the result
// carries the hidden window for tray hosting.
func managedResult(entry config.ManagedAppEntry, managed managedWindow, code ResultCode, message string) Result {
	if managed.Hidden {
		return hiddenToTrayResult(entry, HiddenWindow{Handle: managed.Handle, ProcessID: managed.ProcessID})
	}
	return Result{AppName: entry.Name, Managed: true, Action: "close", Code: code, Message: message}
}

func startedResult(entry config.ManagedAppEntry, opts startOptions) Result {
	if opts.hideProcessWindow {
		return Result{AppName: entry.Name, Managed: true, Code: ResultStartedHidden, Message: "started hidden"}
	}
	return Result{AppName: entry.Name, Managed: true, Code: ResultStartedOnly, Message: "started only"}
}

func (s *Service) hasExistingManagedProcess(expectedPath, expectedName string) bool {
	return hasRunningProcessByIdentity(expectedPath, expectedName)
}

// hasExistingManagedWindow decides whether the program is already up, so it
// only trusts strong evidence: the window's owning process must match by
// executable path or process name. The loose title/class identity fallback is
// deliberately not used here — an unrelated window whose title merely contains
// the program name (common for short names) would otherwise suppress the launch.
func (s *Service) hasExistingManagedWindow(expectedPath, expectedName string) bool {
	for _, w := range s.enumerator.EnumerateTopLevelWindows() {
		if isUnmanageableWindow(w) {
			continue
		}
		if !matchesExecutable(w, expectedPath, expectedName) {
			continue
		}
		return true
	}
	return false
}

func (s *Service) HideExisting(ctx context.Context, entry config.ManagedAppEntry, retrySeconds int) (result Result) {
	expectedName := stringutil.TrimExt(filepath.Base(entry.ExePath))
	if expectedName == "" {
		return Result{AppName: entry.Name, Managed: false, Code: ResultInvalidProcessName, Message: "invalid process name"}
	}
	expectedPath := normalizePath(entry.ExePath)
	if consoleExecutableCheck(entry.ExePath) {
		if hidden, ok := s.adoptRunningConsole(ctx, entry, expectedPath, expectedName); ok {
			return hiddenToTrayResult(entry, hidden)
		}
		if !s.hasExistingManagedWindow(expectedPath, expectedName) {
			// Not running: let the caller launch it instead of waiting for a
			// window that will never appear.
			return Result{AppName: entry.Name, Managed: false, Code: ResultNoExistingWindowManaged, Message: "no existing window managed"}
		}
	}
	var err error
	s, err = s.withStartupVisibility(entry.ExePath)
	if err != nil {
		return Result{AppName: entry.Name, Code: ResultNoExistingWindowManaged, Message: err.Error()}
	}
	defer s.finishStartupVisibility(&result)
	if !s.waitQuietPeriod(ctx, entry, nil, expectedPath, expectedName) {
		return Result{AppName: entry.Name, Managed: false, Code: ResultNoExistingWindowManaged, Message: "no existing window managed"}
	}
	managed, ok := s.manageFirstMatchingWindow(ctx, func(w ManagedWindowInfo) bool {
		return matchesExecutableWithIdentityFallback(w, expectedPath, expectedName)
	}, expectedPath, expectedName, nil, nil, retrySeconds, "close", closeDelay(entry))
	if !ok {
		return Result{AppName: entry.Name, Managed: false, Code: ResultNoExistingWindowManaged, Message: "no existing window managed"}
	}
	return managedResult(entry, managed, ResultManagedExisting, "managed existing")
}

// manageFirstMatchingWindow acts on the best matching window. Windows of a
// process that has been running for less than minProcessAge are skipped:
// they are inside the program's close delay.
func (s *Service) manageFirstMatchingWindow(ctx context.Context, predicate func(ManagedWindowInfo) bool, expectedPath, expectedName string, launchedPID *uint32, baseline map[uintptr]struct{}, retrySeconds int, actionType string, minProcessAge time.Duration) (managedWindow, bool) {
	const delay = 500 * time.Millisecond
	var last managedWindow
	managedAny := false
	handled := make(map[uintptr]bool)
	processStarts := map[uint32]time.Time{}
	insideDelayLogged := map[uint32]struct{}{}
	singleRound := retrySeconds <= 0
	timeout := 2 * time.Second
	if actionType == "close" {
		timeout = 4 * time.Second
	}
	if retrySeconds > 0 {
		timeout = time.Duration(retrySeconds) * time.Second
	}
	actionCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	for round := 1; ; round++ {
		select {
		case <-actionCtx.Done():
			return last, false
		default:
		}

		windows := s.enumerator.EnumerateTopLevelWindows()
		bestByRoot := map[uintptr]MatchCandidate{}
		now := time.Now()
		for _, w := range windows {
			if handled[w.Handle] {
				continue
			}
			if !predicate(w) || !hasTrustedWindowIdentity(w, expectedPath, launchedPID) {
				continue
			}
			if isUnmanageableWindow(w) {
				continue
			}
			if actionType == "close" && w.IsToolWindow {
				continue
			}
			// A window of a process still inside its close delay is left alone: it
			// is likely a login or splash window whose close would end the program
			// (a program that started itself while this loop was already running).
			if minProcessAge > 0 {
				if age, known := processAge(w.ProcessID, processStarts, now); known && age < minProcessAge {
					if _, logged := insideDelayLogged[w.ProcessID]; !logged {
						insideDelayLogged[w.ProcessID] = struct{}{}
						s.logger.Info(fmt.Sprintf("skip window inside close delay: age=%s delay=%s %s", age.Round(time.Millisecond), minProcessAge, describeWindow(w)))
					}
					continue
				}
			}
			score := computeCandidateScore(w, expectedPath, expectedName, launchedPID, baseline)
			root := resolveActionTargetHandle(w)
			if prev, ok := bestByRoot[root]; !ok || score > prev.Score {
				bestByRoot[root] = MatchCandidate{Window: w, Score: score}
			}
		}
		candidates := make([]MatchCandidate, 0, len(bestByRoot))
		for _, c := range bestByRoot {
			candidates = append(candidates, c)
		}
		sort.Slice(candidates, func(i, j int) bool { return candidates[i].Score > candidates[j].Score })
		if len(candidates) > 0 {
			s.logger.Info(fmt.Sprintf("match round %d candidates=%d top=%s", round, len(candidates), summarizeCandidates(candidates, 3)))
		}

		managedThisRound := false
		failedThisRound := false
		for _, c := range candidates {
			if managed, ok := s.tryManageAndVerify(actionCtx, c.Window, c.Score, actionType); ok {
				last = managed
				if actionType != "hide" && s.visibility == nil {
					return last, true
				}
				managedAny = true
				if actionType == "close" {
					handled[c.Window.Handle] = true
				}
				managedThisRound = true
				continue
			}
			failedThisRound = true
		}

		if actionType == "hide" || s.visibility != nil {
			if managedThisRound {
				if singleRound {
					return last, actionType == "hide" || !failedThisRound
				}
				if !waitWithContext(actionCtx, 150*time.Millisecond) {
					return last, actionType == "hide" && managedAny
				}
				continue
			}
			if managedAny && len(candidates) == 0 {
				return last, true
			}
		}

		if singleRound {
			return last, managedAny
		}
		if !waitWithContext(actionCtx, delay) {
			return last, false
		}
	}
}

func (s *Service) tryManageAndVerify(ctx context.Context, window ManagedWindowInfo, score int, actionType string) (managed managedWindow, applied bool) {
	if ctx.Err() != nil {
		return managedWindow{}, false
	}
	if score < closeAllowedScoreThreshold {
		s.logger.Warn(fmt.Sprintf("skip low confidence candidate score=%d threshold=%d %s", score, closeAllowedScoreThreshold, describeWindow(window)))
		return managedWindow{}, false
	}
	target := resolveActionTargetHandle(window)
	// Hold the original process through dismissal. A destroyed HWND alone is
	// not success: WM_CLOSE can terminate the program and remove its tray icon.
	// An already-gone window is still rejected by the native manager below.
	if isWindow(target) {
		identity := windowIdentity(target)
		if identity.ProcessID != window.ProcessID {
			return managedWindow{}, false
		}
		process, err := windows.OpenProcess(windows.SYNCHRONIZE, false, window.ProcessID)
		if err != nil {
			s.logger.Warn(fmt.Sprintf("cannot observe window process pid=%d: %v", window.ProcessID, err))
			return managedWindow{}, false
		}
		defer windows.CloseHandle(process)
		defer func() {
			state, err := windows.WaitForSingleObject(process, 0)
			if applied && (ctx.Err() != nil || err != nil || state != uint32(windows.WAIT_TIMEOUT)) {
				s.logger.Warn(fmt.Sprintf("window dismissal did not preserve the process: pid=%d hwnd=0x%X", window.ProcessID, target))
				managed, applied = managedWindow{}, false
			}
		}()
		if !identity.valid() {
			return managedWindow{}, false
		}
	}
	closed := managedWindow{Handle: target, ProcessID: window.ProcessID}
	hidden := managedWindow{Handle: target, ProcessID: window.ProcessID, Hidden: true}

	// Console host windows (conhost / Windows Terminal) are never closed:
	// closing them terminates the hosted program, while the user asked for the
	// program to keep running out of sight. Hide the host window instead.
	if isConsoleHostWindow(window) || window.ApplicationID != "" || shellapp.IsPath(window.ProcessPath) {
		return hidden, s.applyAndVerify(ctx, window, score, "hide", s.manager.HideWindow)
	}

	// Esc precedes native close. The manager scopes input to this window and
	// refuses native close when the program has disabled/removed that command.
	if s.applyAndVerify(ctx, window, score, "escape", func(hwnd uintptr) (bool, error) {
		return s.manager.SendEscape(ctx, hwnd)
	}) {
		return closed, true
	}

	// "hide" tries the program's Esc action and WM_CLOSE first, then falls back
	// to SW_HIDE for callers that explicitly request a hide action. "close"
	// uses the same graceful requests without hiding the window itself.
	// A close succeeds when the window is destroyed or becomes invisible, which
	// covers applications that intercept close and move themselves to the tray.
	if actionType == "hide" {
		// Prefer app-native close-to-tray behavior first. Many apps (Tauri/Electron)
		// intercept close and move to tray, preserving tray-click restore semantics.
		if s.applyAndVerify(ctx, window, score, "hide", s.manager.CloseWindow) {
			return closed, true
		}
		return hidden, s.applyAndVerify(ctx, window, score, "hide", s.manager.HideWindow)
	}
	if s.applyAndVerify(ctx, window, score, "close", s.manager.CloseWindow) {
		return closed, true
	}
	return managedWindow{}, false
}

func (s *Service) applyAndVerify(ctx context.Context, window ManagedWindowInfo, score int, action string, fn func(uintptr) (bool, error)) bool {
	if ctx.Err() != nil {
		return false
	}
	targetHwnd := resolveActionTargetHandle(window)
	if targetHwnd != window.Handle {
		s.logger.Info(fmt.Sprintf("retarget action action=%s score=%d from=0x%X to=0x%X", action, score, window.Handle, targetHwnd))
	}

	ok, err := fn(targetHwnd)
	if !ok {
		if err != nil {
			s.logger.Warn(fmt.Sprintf("action request failed action=%s score=%d hwnd=0x%X %s err=%v", action, score, targetHwnd, describeWindow(window), err))
		} else {
			s.logger.Warn(fmt.Sprintf("action request failed action=%s score=%d hwnd=0x%X %s", action, score, targetHwnd, describeWindow(window)))
		}
		return false
	}

	s.logger.Info(fmt.Sprintf("action requested action=%s score=%d hwnd=0x%X %s", action, score, targetHwnd, describeWindow(window)))
	if s.verifyActionApplied(ctx, targetHwnd, score, action) {
		s.logger.Info(fmt.Sprintf("action applied action=%s score=%d hwnd=0x%X", action, score, targetHwnd))
		return true
	}

	s.logger.Warn(fmt.Sprintf("action not applied action=%s score=%d hwnd=0x%X", action, score, targetHwnd))
	return false
}

func (s *Service) captureBaseline(predicate func(ManagedWindowInfo) bool) map[uintptr]struct{} {
	m := map[uintptr]struct{}{}
	for _, w := range s.enumerator.EnumerateTopLevelWindows() {
		if predicate(w) {
			m[w.Handle] = struct{}{}
		}
	}
	return m
}

func (s *Service) verifyActionApplied(ctx context.Context, hwnd uintptr, score int, action string) bool {
	// Keep verification responsive for hide (avoids long per-candidate stalls)
	// while still allowing async framework event loops enough time.
	attempts := 10
	delay := 400 * time.Millisecond
	if action == "escape" {
		// Esc is tried first. Leave enough time for a UI event loop to
		// process the posted key pair before considering native close.
		attempts = 4
		delay = 250 * time.Millisecond
	} else if action == "hide" {
		attempts = 4
		delay = 300 * time.Millisecond
	}

	for i := 0; i < attempts; i++ {
		select {
		case <-ctx.Done():
			return false
		default:
		}

		// For "hide": the window handle stays valid (tray apps keep the HWND alive
		// but invisible). Accept IsWindowVisible==0 as success — do NOT require the
		// handle to disappear from EnumWindows.
		// For "close": both destruction and close-to-tray hiding are successful.
		if action == "hide" {
			if !isWindowVisible(hwnd) {
				return true
			}
		} else {
			if !isWindow(hwnd) || !isWindowVisible(hwnd) {
				return true
			}
		}

		if i < attempts-1 {
			if !waitWithContext(ctx, delay) {
				return false
			}
		}
	}

	if score >= closeAllowedScoreThreshold {
		s.logger.Warn(fmt.Sprintf("verify timeout action=%s score=%d hwnd=0x%X", action, score, hwnd))
	}
	return false
}

func summarizeCandidates(candidates []MatchCandidate, top int) string {
	if len(candidates) == 0 {
		return "none"
	}
	if top <= 0 {
		top = 1
	}
	if len(candidates) < top {
		top = len(candidates)
	}
	parts := make([]string, 0, top)
	for i := 0; i < top; i++ {
		c := candidates[i]
		parts = append(parts, fmt.Sprintf("score=%d %s", c.Score, describeWindow(c.Window)))
	}
	return strings.Join(parts, "; ")
}

func describeWindow(window ManagedWindowInfo) string {
	title := window.Title
	if title == "" {
		title = "<empty>"
	}
	className := window.ClassName
	if className == "" {
		className = "<empty>"
	}
	process := window.ProcessName
	if process == "" {
		process = "<empty>"
	}
	return fmt.Sprintf("hwnd=0x%X pid=%d process=%s title=%q class=%q min=%t fg=%t owner=0x%X tool=%t", window.Handle, window.ProcessID, process, title, className, window.IsMinimized, window.IsForeground, window.OwnerHandle, window.IsToolWindow)
}

// processAge reports how long the process has been running. Unknown creation
// times report false so they never block an action; cache keeps one lookup
// per process for a whole matching loop.
func processAge(pid uint32, cache map[uint32]time.Time, now time.Time) (time.Duration, bool) {
	started, ok := cache[pid]
	if !ok {
		var known bool
		if started, known = processStartLookup(pid); !known {
			return 0, false
		}
		cache[pid] = started
	}
	return now.Sub(started), true
}

func waitWithContext(ctx context.Context, delay time.Duration) bool {
	if delay <= 0 {
		return true
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
