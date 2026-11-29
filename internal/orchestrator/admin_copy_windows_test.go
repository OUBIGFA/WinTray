//go:build windows

package orchestrator

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"wintray/internal/config"
)

// A renamed administrator UI is a copy, not the separate service executable.
func TestAdministratorCopyWindowIdentity(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "installed", "Example.exe")
	actual := filepath.Join(dir, "runtime", "Example-admin.exe")
	for _, p := range []string{source, actual} {
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("same application image"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	record, _ := json.Marshal(map[string]string{"image": filepath.Base(actual), "source": source})
	recordPath := filepath.Join(filepath.Dir(actual), "grant.json")
	if err := os.WriteFile(recordPath, record, 0600); err != nil {
		t.Fatal(err)
	}
	window := ManagedWindowInfo{ProcessID: 42, ProcessPath: actual, ProcessName: "Example-admin"}
	if !hasTrustedWindowIdentity(window, source, nil) {
		t.Fatal("recorded identical administrator copy was not recognized")
	}
	if err := os.WriteFile(actual, []byte("different application"), 0600); err != nil {
		t.Fatal(err)
	}
	if hasTrustedWindowIdentity(window, source, nil) {
		t.Fatal("modified administrator copy was trusted")
	}
	if err := os.WriteFile(actual, []byte("same application image"), 0600); err != nil {
		t.Fatal(err)
	}
	record, _ = json.Marshal(map[string]string{"image": "Example-service.exe", "source": source})
	if err := os.WriteFile(recordPath, record, 0600); err != nil {
		t.Fatal(err)
	}
	if hasTrustedWindowIdentity(window, source, nil) {
		t.Fatal("record for another executable authorized the window")
	}
}

func TestAdministratorCopyRunningState(t *testing.T) {
	entry := startupTestEntry(t)
	data, err := os.ReadFile(entry.ExePath)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	actual := filepath.Join(dir, "renamed-ui.exe")
	if err := os.WriteFile(actual, data, 0600); err != nil {
		t.Fatal(err)
	}
	record, _ := json.Marshal(map[string]string{"image": filepath.Base(actual), "source": entry.ExePath})
	if err := os.WriteFile(filepath.Join(dir, "launch.json"), record, 0600); err != nil {
		t.Fatal(err)
	}
	child, err := startProcess(actual, entry.Args, launchNoWindow)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { child.Process.Kill(); child.Wait() })
	pid := uint32(child.Process.Pid)
	if !processIdentityMatches(pid, filepath.Base(actual), entry.ExePath, "qq") {
		t.Fatal("name prefilter discarded a verified renamed process")
	}
	service := NewService(&testEnumerator{}, &testManager{}, &testLogger{})
	if !service.IsProgramRunning(config.ManagedAppEntry{ExePath: entry.ExePath}) {
		t.Fatal("background administrator copy reported as stopped")
	}
	created, ok := processStartTime(pid)
	if !ok {
		t.Fatal("copy start time unavailable")
	}
	// Another selected program may have the copy's filename. That must not
	// suppress the source mapping or transfer its running state to that app.
	other := filepath.Join(t.TempDir(), filepath.Base(actual))
	starts := runningProcessStartsByPath([]string{entry.ExePath, other})
	if !starts[strings.ToLower(entry.ExePath)].Equal(created) || len(starts) != 1 {
		t.Fatalf("copy running times not attributed to source: %v", starts)
	}
}
