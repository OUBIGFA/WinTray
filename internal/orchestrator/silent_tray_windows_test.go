//go:build windows

package orchestrator

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/lxn/win"
	"wintray/internal/config"
)

func TestSilentTrayHostProcess(t *testing.T) {
	if len(os.Args) != 5 || os.Args[2] != "--" || os.Args[4] != "tray-only" {
		return
	}
	runtime.LockOSThread()
	class := syscall.StringToUTF16Ptr("tray_icon_app")
	wc := win.WNDCLASSEX{
		LpfnWndProc: syscall.NewCallback(func(hwnd win.HWND, msg uint32, w, l uintptr) uintptr {
			return win.DefWindowProc(hwnd, msg, w, l)
		}),
		HInstance:     win.GetModuleHandle(nil),
		LpszClassName: class,
	}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	if win.RegisterClassEx(&wc) == 0 {
		os.Exit(2)
	}
	hwnd := win.CreateWindowEx(win.WS_EX_TOOLWINDOW, class, nil, win.WS_POPUP, 0, 0, 0, 0, 0, 0, wc.HInstance, nil)
	if hwnd == 0 {
		os.Exit(3)
	}
	if err := os.WriteFile(os.Args[3], []byte("ready"), 0600); err != nil {
		os.Exit(4)
	}
	var msg win.MSG
	var pin runtime.Pinner
	pin.Pin(&msg)
	for win.GetMessage(&msg, 0, 0, 0) > 0 {
		win.TranslateMessage(&msg)
		win.DispatchMessage(&msg)
	}
	os.Exit(0)
}

func silentTrayFixtureEntry(t *testing.T) (config.ManagedAppEntry, string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	image, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	pe := int(binary.LittleEndian.Uint32(image[0x3c:]))
	binary.LittleEndian.PutUint16(image[pe+24+68:], 2)
	dir := t.TempDir()
	exe := filepath.Join(dir, "freedrive-fixture.exe")
	if err := os.WriteFile(exe, image, 0700); err != nil {
		t.Fatal(err)
	}
	readyFile := filepath.Join(dir, "ready.txt")
	entry := config.ManagedAppEntry{
		Name:         "FreeDrive",
		ExePath:      exe,
		Args:         "-test.run=^TestSilentTrayHostProcess$ -- " + syscall.EscapeArg(readyFile) + " tray-only",
		RunOnStartup: true,
		TrayBehavior: config.TrayBehavior{AutoMinimizeAndHideOnLaunch: true, CloseDelaySeconds: 0},
	}
	t.Cleanup(func() {
		for _, pid := range runningProgramPIDs(normalizePath(exe), "freedrive-fixture") {
			if proc, err := os.FindProcess(int(pid)); err == nil && proc != nil {
				_ = proc.Kill()
				_, _ = proc.Wait()
			}
		}
	})
	return entry, readyFile
}

func TestDirectAndRunningTrayOnlyStartupAreNotWindowTimeouts(t *testing.T) {
	entry, readyFile := silentTrayFixtureEntry(t)
	svc := NewService(NewWin32WindowEnumerator(), NewWin32WindowManager(), &testLogger{})
	svc.externalStartupLookup = func(string) (string, error) { return "", nil }

	got := svc.StartAndManage(context.Background(), entry, 1)
	if !got.Managed || got.Code != ResultStartedHidden || got.Hidden != nil {
		t.Fatalf("direct silent tray launch reported failure: %+v", got)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(readyFile); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if !svc.IsProgramRunning(entry) {
		t.Fatal("expected tray-only process to report running")
	}
	if _, err := svc.SetProgramWindowVisible(context.Background(), entry, true); !errors.Is(err, ErrProgramNoWindow) {
		t.Fatalf("SetProgramWindowVisible = %v, want ErrProgramNoWindow (system IME must not be selected)", err)
	}

	got = svc.StartAndManage(context.Background(), entry, 1)
	if !got.Managed || got.Code != ResultAlreadyRunningSkipped || got.Hidden != nil {
		t.Fatalf("running silent tray app reported failure: %+v", got)
	}
}

func TestCollectedTrayIconNeverConcealsVisibleUnclosedWindow(t *testing.T) {
	entry, file := startupFixtureEntry(t, "partial")
	entry.TrayBehavior.CloseDelaySeconds = 0
	cmd, err := startProcess(entry.ExePath, entry.Args, launchVisible)
	if err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Release()
	state := awaitStartupFixture(t, file)

	svc := NewService(NewWin32WindowEnumerator(), NewWin32WindowManager(), &testLogger{})
	svc.SetCollectedTrayIconCheck(func(string) bool { return true })

	got := svc.StartAndManage(context.Background(), entry, 2)
	if got.Managed || got.Code != ResultNoWindowManaged {
		t.Fatalf("collected tray icon concealed a still-visible window: %+v", got)
	}
	if !isWindowVisible(state.Forms[1]) {
		t.Fatal("refusing secondary window should remain visible")
	}
}

func TestTaskStartedLateWindowReportsUnfinishedDismissal(t *testing.T) {
	entry, file := startupFixtureEntry(t, "late-2500")
	entry.TrayBehavior.CloseDelaySeconds = 0
	cmd, err := startProcess(entry.ExePath, entry.Args, launchVisible)
	if err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Release()
	svc := NewService(NewWin32WindowEnumerator(), NewWin32WindowManager(), &testLogger{})
	got := svc.StartAndManage(context.Background(), entry, 1)
	if got.Managed || got.Code != ResultNoWindowManaged {
		t.Fatalf("window not ready within configured wait was reported as successful: %+v", got)
	}
	state := awaitStartupFixture(t, file)
	for _, hwnd := range state.Forms {
		if !isWindowVisible(hwnd) {
			t.Fatal("late window should remain usable after the first request ended")
		}
	}
	got = svc.StartAndManage(context.Background(), entry, 5)
	if !got.Managed || got.Code != ResultAlreadyRunningManaged || got.Hidden != nil {
		t.Fatalf("retry did not dismiss the existing native windows: %+v", got)
	}
	for _, hwnd := range state.Forms {
		if isWindowVisible(hwnd) || visibilityOwner(hwnd) != 0 {
			t.Fatal("retry left a visible or shielded window")
		}
	}
}

func TestAlreadyHiddenNativeWindowIsNotADismissalFailure(t *testing.T) {
	entry, file := startupFixtureEntry(t, "silent")
	entry.TrayBehavior.CloseDelaySeconds = 0
	cmd, err := startProcess(entry.ExePath, entry.Args, launchVisible)
	if err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Release()
	state := awaitStartupFixture(t, file)
	svc := NewService(NewWin32WindowEnumerator(), NewWin32WindowManager(), &testLogger{})
	got := svc.StartAndManage(context.Background(), entry, 0)
	if !got.Managed || got.Code != ResultAlreadyRunningSkipped {
		t.Fatalf("already-native-hidden UI reported as a failed dismissal: %+v", got)
	}
	for _, hwnd := range state.Forms {
		if isWindowVisible(hwnd) || visibilityOwner(hwnd) != 0 {
			t.Fatal("already-hidden UI was shown or left shielded")
		}
	}
}
