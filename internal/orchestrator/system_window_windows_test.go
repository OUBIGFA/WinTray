//go:build windows

package orchestrator

import (
	"context"
	"testing"
)

// Windows creates these input indicators inside the target process. They must
// neither receive dismissal requests nor count as an application's own window.
func TestSystemInputIndicatorsAreNotManagedWindows(t *testing.T) {
	const path = `C:\WinTray-test-only\app.exe`
	for _, class := range []string{"UAC Input Indicator", "UAC_InputIndicatorOverlayWnd", "IME", "MSCTFIME UI"} {
		t.Run(class, func(t *testing.T) {
			sysWin := ManagedWindowInfo{Handle: 0x101, ProcessID: 1234, ProcessPath: path, Title: "Default IME", ClassName: class, IsVisible: true}
			enum := &testEnumerator{windows: []ManagedWindowInfo{sysWin}}
			manager := &testManager{}
			svc := NewService(enum, manager, &testLogger{})
			if svc.hasExistingManagedWindow(path, "app") {
				t.Error("system input indicator counted as an application window")
			}
			if got := selectProgramWindow([]ManagedWindowInfo{sysWin}, map[uint32]bool{1234: true}); got.Handle != 0 {
				t.Fatalf("selectProgramWindow selected system auxiliary window %q: %+v", class, got)
			}
			// An ordinary untitled window remains manageable; title or owner
			// heuristics would incorrectly discard legitimate program windows.
			enum.windows = append(enum.windows, ManagedWindowInfo{Handle: 0x102, ProcessID: 1234, ProcessPath: path, ClassName: "ProgramWindow", IsVisible: true})
			_, ok := svc.manageFirstMatchingWindow(context.Background(), func(ManagedWindowInfo) bool { return true }, path, "app", nil, nil, 0, "hide", 0)
			if !ok || len(manager.closeCalls) != 1 || manager.closeCalls[0] != 0x102 || len(manager.escapeCalls) != 1 || manager.escapeCalls[0] != 0x102 {
				t.Fatalf("dismissal touched a system window: ok=%t close=%v escape=%v", ok, manager.closeCalls, manager.escapeCalls)
			}
		})
	}
}
