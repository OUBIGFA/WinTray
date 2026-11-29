//go:build windows

package traybox

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/lxn/win"
)

func TestAdministratorCopyProcess(t *testing.T) {
	if os.Getenv("WINTRAY_COPY_HELPER") == "1" {
		time.Sleep(30 * time.Second)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "Example.exe")
	actual := filepath.Join(dir, "runtime", "Example-admin.exe")
	if err := os.Mkdir(filepath.Dir(actual), 0700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{source, actual} {
		if err := os.WriteFile(p, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	record, _ := json.Marshal(map[string]string{"image": filepath.Base(actual), "source": source})
	if err := os.WriteFile(filepath.Join(filepath.Dir(actual), "grant.json"), record, 0600); err != nil {
		t.Fatal(err)
	}
	source = canonicalIconPath(source)
	actual = canonicalIconPath(actual)
	fixture := newBridgeFixture()
	var routed []string
	if err := fixture.manager.apply([]string{source}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	fixture.manager.lease.selectPaths = func(paths []string) error { routed = append([]string(nil), paths...); return nil }
	cmd := exec.Command(actual, "-test.run=^TestAdministratorCopyProcess$")
	cmd.Env = append(os.Environ(), "WINTRAY_COPY_HELPER=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	pid := uint32(cmd.Process.Pid)
	if got := processesByPath(map[string]bool{source: true}); got[pid] != source {
		t.Fatalf("copy pid %s missing: %v", strconv.Itoa(cmd.Process.Pid), got)
	}
	if !processMatchesPath(pid, source) {
		t.Fatal("copied owner cannot be activated")
	}
	if err := fixture.manager.poll(false); err != nil {
		t.Fatal(err)
	}
	if !Contains(routed, actual) {
		t.Fatalf("copy started after selection is not routed to broker: %v", routed)
	}
	if fixture.refreshed != 1 {
		t.Fatalf("new copy was not asked to recreate its tray icon: %d", fixture.refreshed)
	}
	if err := fixture.manager.apply(nil, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
}

// Exercise both the receiver's actual-path filter and the broker's source
// mapping across a native process boundary, including cancellation.
func TestShellBridgeCollectsRecordedCopy(t *testing.T) {
	if os.Getenv("WINTRAY_SHELL_BRIDGE_TEST") != "1" {
		t.Skip("requires native test fixtures and a private desktop")
	}
	for _, arch := range []string{"x64", "x86"} {
		t.Run(arch, func(t *testing.T) {
			source := nativeClientPath(t, arch)
			data, err := os.ReadFile(source)
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			actual := filepath.Join(dir, "renamed-admin.exe")
			if err := os.WriteFile(actual, data, 0600); err != nil {
				t.Fatal(err)
			}
			record, _ := json.Marshal(map[string]string{"image": filepath.Base(actual), "source": source})
			if err := os.WriteFile(filepath.Join(dir, "grant.json"), record, 0600); err != nil {
				t.Fatal(err)
			}
			shell := startNativeClient(t, source, "--shell")
			client := startNativeClient(t, actual, "--target", strconv.FormatUint(uint64(shell.hwnd), 10))
			l, err := startListener(listenerConfig{className: brokerWindowClass, target: func(win.HWND) win.HWND { return shell.hwnd }, native: true}, "", nil, quietLogger{})
			if err != nil {
				t.Fatal(err)
			}
			defer l.stop()
			created, err := processCreation(shell.pid)
			if err != nil {
				t.Fatal(err)
			}
			hostCreated, err := processCreation(uint32(os.Getpid()))
			if err != nil {
				t.Fatal(err)
			}
			native := &nativeBridge{broker: l.hwnd, host: bridgeTarget{pid: uint32(os.Getpid()), created: hostCreated}, dir: filepath.Dir(filepath.Dir(source)), cached: map[string]string{}}
			lease, err := native.attach(shellEndpoint{bridgeTarget{shell.pid, created, shell.path}, shell.hwnd})
			if err != nil {
				t.Fatal(err)
			}
			defer lease.cancel()
			paths := []string{canonicalIconPath(source)}
			if err := lease.selectPaths(expandSelectionPaths(paths)); err != nil {
				t.Fatal(err)
			}
			if err := l.updatePaths(paths); err != nil {
				t.Fatal(err)
			}
			if err := lease.activate(); err != nil {
				t.Fatal(err)
			}
			if result := client.request(t, win.WM_APP+110, 31, 0); result != 73 {
				t.Fatalf("native result changed: %d", result)
			}
			icons := l.snapshot()
			if len(icons) != 1 || icons[0].ExePath != paths[0] || icons[0].owner != uint32(client.hwnd) {
				t.Fatalf("renamed copy not collected under source: %+v", icons)
			}
			if err := l.updatePaths(nil); err != nil {
				t.Fatal(err)
			}
			if err := lease.selectPaths(nil); err != nil {
				t.Fatal(err)
			}
			if result := client.request(t, win.WM_APP+110, 32, 0); result != 73 || len(l.snapshot()) != 0 {
				t.Fatal("cancelled copy still intercepted")
			}
		})
	}
}
