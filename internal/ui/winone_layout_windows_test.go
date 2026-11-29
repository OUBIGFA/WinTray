//go:build windows

package ui

import (
	"testing"

	native "github.com/egoist/mygo/ui"
	"wintray/internal/i18n"
)

// The reused WinOne inspector scrolls independently when timing is expanded;
// the list, page tabs and bottom actions must remain in place.
func TestWinOneInspectorScrollIsIndependent(t *testing.T) {
	w := nativeProgramsFixture(20)
	w.settings.ManagedApps[0].Schedule.Enabled = true
	w.settings.ManagedApps[0].Schedule.FrequencyEnabled = true
	tt := native.NewTester(w.nativeView, 1200, 720)
	m := i18n.For(w.settings.Language)
	if err := tt.Click("Program 000"); err != nil {
		t.Fatal(err)
	}
	before := map[string]native.Rect{}
	for _, label := range []string{m.SettingsTab, m.ExitApp, "Program 005"} {
		before[label], _ = tt.Find(label)
	}
	first, _ := tt.Find(m.ManagedLaunchNow)
	tt.Scroll(1000, 600, 0, 1200)
	if after, ok := tt.Find(m.ManagedLaunchNow); ok && after == first {
		t.Fatal("expanded inspector did not scroll")
	}
	last, ok := tt.Find(m.FrequencyRunsLabel)
	if !ok || last.W <= 0 || last.H <= 0 || last.Y+last.H > before[m.ExitApp].Y {
		t.Fatalf("last schedule field is unreachable: %+v", last)
	}
	for label, want := range before {
		if got, ok := tt.Find(label); !ok || got != want {
			t.Errorf("inspector moved %s: %+v -> %+v", label, want, got)
		}
	}
}
