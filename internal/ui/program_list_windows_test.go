//go:build windows

package ui

import (
	"fmt"
	"strconv"
	"testing"

	native "github.com/egoist/mygo/ui"
	"wintray/internal/i18n"
)

func TestNativeOrderSelectKeepsNormalSizeAndDropdownBehavior(t *testing.T) {
	value := "1"
	options := make([]string, 100)
	for i := range options {
		options[i] = strconv.Itoa(i + 1)
	}
	changed := 0
	tt := native.NewTester(func(c *native.Context) {
		native.Column(c).Padding(20).Width(108).Children(func() {
			if nativeOrderSelect(c, &value, options, "order").Changed() {
				changed++
			}
		})
	}, 240, 400)
	box, ok := tt.Find("order")
	if !ok || box.W < 68 || box.H < 30 {
		t.Fatalf("order select was compressed: %+v", box)
	}
	if err := tt.Click("order"); err != nil {
		t.Fatal(err)
	}
	if len(tt.Menu()) != 0 || !tt.HasText("100") {
		t.Fatal("order select was replaced with a system menu button")
	}
	tt.Key(0, native.KeyEnd)
	last, ok := tt.Find("100")
	if !ok || last.Y < box.Y+box.H || last.Y+last.H > 400 {
		t.Fatalf("keyboard selection did not scroll the last option into view: %+v", last)
	}
	tt.Key(0, native.KeyEnter)
	if value != "100" || changed != 1 {
		t.Fatalf("selecting the last order = %q, changed=%d", value, changed)
	}
	if err := tt.Click("order"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, native.KeyHome)
	tt.Key(0, native.KeyEscape)
	if value != "100" || changed != 1 {
		t.Fatal("dismissing the dropdown changed the order")
	}
}

// A full default-sized page is the visual check; a cropped control is not
// enough to judge whether row spacing, headers and the editor still agree.
func TestNativeProgramListDefaultLayout(t *testing.T) {
	for _, language := range []string{"zh-CN", "en-US"} {
		t.Run(language, func(t *testing.T) {
			w := nativeProgramsFixture(13)
			w.settings.Language = language
			w.settings.ManagedApps[0].Schedule.Enabled = true
			w.settings.ManagedApps[0].Schedule.FrequencyEnabled = true
			w.settings.ManagedApps[0].TrayBehavior.CloseDelaySeconds = 15
			for i := range w.settings.ManagedApps {
				if language == "zh-CN" {
					w.settings.ManagedApps[i].Name = fmt.Sprintf("示例程序 %02d", i+1)
				}
			}
			tt := native.NewTester(w.nativeView, 1200, 850)
			if err := tt.Click(w.settings.ManagedApps[0].Name); err != nil {
				t.Fatal(err)
			}
			tt.Move(-1, -1)
			m := i18n.For(language)
			if _, hasTitle := tt.Find(m.WindowTitle); hasTitle || !tt.HasText(m.SettingsTab) || !tt.HasText(m.ManagedFrequency) {
				t.Fatal("default page retained the removed title or lost its main actions or program settings")
			}
			captureNativeTest(t, tt, "rebuilt-main-"+language)
		})
	}
}

// The complete scrollbar hit lane must sit outside every row control, even
// after the list is narrowed. Clicking an order arrow must open its select,
// while dragging the adjacent scrollbar must only scroll the list.
func TestProgramScrollbarNeverCoversRowControls(t *testing.T) {
	for _, width := range []int{860, 1200} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/dark=%t", width, dark), func(t *testing.T) {
				w := nativeProgramsFixture(100)
				m := i18n.For(w.settings.Language)
				var list native.Rect
				tt := native.NewTester(func(c *native.Context) { w.nativeView(c); list = w.desktop.list.Bounds(c) }, width, 850)
				tt.SetDark(dark)
				if width >= 908 {
					divider, _ := tt.Find(m.ResizePanels)
					tt.Press(divider.X+divider.W/2, divider.Y+40)
					tt.Move(0, divider.Y+40)
					tt.Release(0, divider.Y+40)
				}
				order, _ := tt.Find(m.ManagedColumnOrder + " Program 000")
				// MyGo's default thumb is 6 DIPs and its pointer lane is 12.
				lane := list.X + list.W - 12
				if order.X+order.W > lane-4 {
					t.Fatalf("order overlaps scrollbar lane: order=%+v list=%+v", order, list)
				}
				header, _ := tt.Find(m.ManagedColumnOrder)
				if absFloat(header.X+header.W/2-order.X-order.W/2) > 1 {
					t.Fatal("order column lost alignment")
				}
				tt.Move(lane+5, order.Y+order.H/2)
				tt.ClickAt(order.X+order.W-4, order.Y+order.H/2)
				if option, ok := tt.Find("100"); !ok || !tt.HasText("100") || option.X < 0 {
					t.Fatal("order arrow did not open select")
				}
				tt.Key(0, native.KeyEscape)
				// The scrollbar remains usable; it does not reorder or select.
				tt.Press(lane+5, list.Y+10)
				tt.Move(lane+5, list.Y+list.H-12)
				tt.Release(lane+5, list.Y+list.H-12)
				if first, _ := w.desktop.list.Visible(); first == 0 {
					t.Fatal("scrollbar did not scroll")
				}
				if w.settings.ManagedApps[0].ID != "0" || w.desktop.selected != -1 {
					t.Fatal("scrollbar changed programs or selection")
				}
				captureNativeTest(t, tt, fmt.Sprintf("scrollbar-%d-%t", width, dark))
			})
		}
	}
}
