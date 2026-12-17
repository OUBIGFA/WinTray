//go:build windows

package traybox

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/lxn/win"
)

func TestHasCollectedIconAndRecoveryDirtyShortCircuit(t *testing.T) {
	f, l := selectedListener(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	box := &Box{}
	box.active.Store(l)
	if box.HasCollectedIcon(self) {
		t.Fatal("HasCollectedIcon reported true before any registration")
	}
	add := trayRequest{message: nimAdd, hwnd: uint32(f.program), uid: 41, flags: nifTip, tip: "silent"}
	if send(l, add) == 0 {
		t.Fatal("expected icon registration to succeed")
	}
	if !box.HasCollectedIcon(self) {
		t.Fatal("HasCollectedIcon did not detect collected icon")
	}
	del := trayRequest{message: nimDelete, hwnd: uint32(f.program), uid: 41}
	send(l, del)
	if box.HasCollectedIcon(self) {
		t.Fatal("HasCollectedIcon remained true after icon deletion")
	}
}

func BenchmarkExpandSelectionPaths(b *testing.B) {
	self, err := os.Executable()
	if err != nil {
		b.Fatal(err)
	}
	paths := make([]string, 0, 12)
	paths = append(paths, canonicalIconPath(self))
	for i := 1; i < 12; i++ {
		paths = append(paths, fmt.Sprintf(`c:\wintray-bench-only\app-%02d\app-%02d.exe`, i, i))
	}
	_ = expandSelectionPaths(paths)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got := expandSelectionPaths(paths)
		if len(got) < len(paths) {
			b.Fatalf("got %d paths, want at least %d", len(got), len(paths))
		}
	}
}

func BenchmarkSyncRecoveryUnchanged(b *testing.B) {
	shellWindow, _, _ := procGetShellWindow.Call()
	targetOwner := uint32(win.GetDesktopWindow())
	if shellWindow != 0 {
		targetOwner = uint32(shellWindow)
	}
	if targetOwner == 0 {
		b.Skip("no desktop owner window available")
	}
	l := &listener{
		paths:         map[string]bool{`c:\apps\demo.exe`: true},
		icons:         map[iconID]*trackedIcon{},
		recovery:      &recoveryClient{done: make(chan struct{})},
		recoveryDirty: true,
	}
	for i := uint32(1); i <= 12; i++ {
		raw := (trayRequest{message: nimAdd, hwnd: targetOwner, uid: i, flags: nifIcon | nifTip, tip: "Collected"}).bytes()
		id := iconID{hwnd: targetOwner, uid: i}
		req := stateRequest(raw, false)
		put(req, offHWnd, targetOwner)
		put(req, offUID, i)
		var pid uint32
		win.GetWindowThreadProcessId(win.HWND(uintptr(targetOwner)), &pid)
		created, _ := processCreation(pid)
		if created == 0 {
			created = 1
		}
		l.icons[id] = &trackedIcon{
			Icon:            Icon{ExePath: `c:\apps\demo.exe`, owner: targetOwner, uid: i},
			template:        raw,
			seq:             uint64(i),
			revision:        uint64(i),
			recoveryPID:     pid,
			recoveryCreated: created,
		}
		l.recovery.last = append(l.recovery.last, recoveryIcon{Request: req, PID: pid, Created: created})
	}
	slices.SortFunc(l.recovery.last, func(a, b recoveryIcon) int { return bytes.Compare(a.Request, b.Request) })
	_ = l.syncRecovery()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := l.syncRecovery(); err != nil {
			b.Fatal(err)
		}
	}
}
