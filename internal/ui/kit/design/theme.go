// Package design defines WinTray's theme values, adapted from WinOne.
package design

import "github.com/egoist/mygo/ui"

// Shared corner radius scale in DIPs, 8 to 40 by size and layer. Nested
// surfaces step concentrically (outer radius = inner radius + padding) so
// corners align cleanly.
const (
	// RadiusMark rounds only a check box glyph: at 16 DIPs a larger radius
	// would turn it into a radio dot.
	RadiusMark float32 = 4
	RadiusXS   float32 = 6   // micro badges, compact tags, placeholders
	RadiusSM   float32 = 6   // items inside panels/popovers, segmented tabs, compact icon buttons
	RadiusMD   float32 = 8   // standard controls: buttons, inputs, selects, nav items, tabs
	RadiusLG   float32 = 12  // panels, disclosures, popovers, notices, result regions
	RadiusXL   float32 = 16  // dialogs and other large modal panels
	RadiusFull float32 = 999 // pills, circular buttons, switch tracks, radio dots
)

// Palette holds the colors of the theme that ui.Theme has no slot for.
type Palette struct {
	// Panel is the face of grouped settings, one step from the canvas.
	Panel ui.Color
	// Sidebar is the navigation layer beside the content.
	Sidebar ui.Color
	// Selected fills the chosen navigation item and list row.
	Selected ui.Color
	// Hairline separates rows within a group and regions of the shell.
	Hairline ui.Color
	// DangerSoft and DangerLine tint an error notice; InfoSoft and AccentSoft
	// tint neutral and accent badges.
	DangerSoft, DangerLine, InfoSoft, AccentSoft ui.Color
	// SuccessSoft and WarningSoft tint status badges.
	SuccessSoft, WarningSoft ui.Color
	// Skeleton fills placeholders while content loads.
	Skeleton ui.Color
}

var (
	lightTheme = ui.Theme{
		// Quiet neutral canvas with a subtle step up to white grouped panels.
		Background:     ui.Hex("#f7f7f8"),
		Surface:        ui.Hex("#efeff1"),
		SurfaceHover:   ui.Hex("#e6e6ea"),
		SurfacePressed: ui.Hex("#dcdce1"),
		Border:         ui.Hex("#d4d4d9"),
		Text:           ui.Hex("#171717"),
		TextMuted:      ui.Hex("#5c5c62"),
		Accent:         ui.Hex("#181818"),
		AccentHover:    ui.Hex("#2e2e32"),
		AccentPressed:  ui.Hex("#0a0a0c"),
		AccentText:     ui.Hex("#ffffff"),
		Danger:         ui.Hex("#dc2626"),
		Warning:        ui.Hex("#b45309"),
		Success:        ui.Hex("#16a34a"),
		Selection:      ui.RGBA(23, 23, 23, 0.14),
		Focus:          ui.RGBA(23, 23, 23, 0.55),
		Inverse:        ui.Hex("#171717"),
		InverseText:    ui.Hex("#fafafa"),
		Scrollbar:      ui.RGBA(0, 0, 0, 0.26),
		Radius:         RadiusMD,
		Spacing:        4,
		FontSize:       14,
		Font:           SystemFont,
	}
	lightPalette = Palette{
		Panel:       ui.Hex("#ffffff"),
		Sidebar:     ui.Hex("#efeff1"),
		Selected:    ui.Hex("#e8e8ec"),
		Hairline:    ui.RGBA(23, 23, 23, 0.08),
		DangerSoft:  ui.RGBA(220, 38, 38, 0.08),
		DangerLine:  ui.RGBA(220, 38, 38, 0.28),
		InfoSoft:    ui.Hex("#ededf0"),
		AccentSoft:  ui.RGBA(24, 24, 24, 0.08),
		SuccessSoft: ui.RGBA(22, 163, 74, 0.10),
		WarningSoft: ui.RGBA(180, 83, 9, 0.10),
		Skeleton:    ui.Hex("#e8e8ec"),
	}
	darkTheme = ui.Theme{
		Dark:           true,
		Background:     ui.Hex("#16161d"),
		Surface:        ui.Hex("#252530"),
		SurfaceHover:   ui.Hex("#2e2e3b"),
		SurfacePressed: ui.Hex("#383847"),
		Border:         ui.Hex("#343442"),
		Text:           ui.Hex("#ededed"),
		TextMuted:      ui.Hex("#9d9da8"),
		Accent:         ui.Hex("#ededed"),
		AccentHover:    ui.Hex("#ffffff"),
		AccentPressed:  ui.Hex("#d4d4dc"),
		AccentText:     ui.Hex("#16161d"),
		Danger:         ui.Hex("#e5484d"),
		Warning:        ui.Hex("#f5b841"),
		Success:        ui.Hex("#4cc38a"),
		Selection:      ui.RGBA(237, 237, 237, 0.20),
		Focus:          ui.RGBA(237, 237, 237, 0.60),
		Inverse:        ui.Hex("#ededed"),
		InverseText:    ui.Hex("#16161d"),
		Scrollbar:      ui.RGBA(255, 255, 255, 0.26),
		Radius:         RadiusMD,
		Spacing:        4,
		FontSize:       14,
		Font:           SystemFont,
	}
	darkPalette = Palette{
		Panel:       ui.Hex("#1e1e27"),
		Sidebar:     ui.Hex("#111117"),
		Selected:    ui.Hex("#2b2b38"),
		Hairline:    ui.RGBA(237, 237, 237, 0.08),
		DangerSoft:  ui.RGBA(229, 72, 77, 0.12),
		DangerLine:  ui.RGBA(229, 72, 77, 0.35),
		InfoSoft:    ui.Hex("#252530"),
		AccentSoft:  ui.RGBA(237, 237, 237, 0.12),
		SuccessSoft: ui.RGBA(76, 195, 138, 0.14),
		WarningSoft: ui.RGBA(245, 184, 65, 0.14),
		Skeleton:    ui.Hex("#292935"),
	}
)

// Use a UI face with Chinese coverage as the primary family. The remaining
// installed Windows families cover fallback glyphs without a font download.
const SystemFont = "Microsoft YaHei UI, Segoe UI Variable Text, Segoe UI"

// MonoFont is the face of code, paths and identifiers that are compared
// character by character.
const MonoFont = "Cascadia Mono, Consolas, Microsoft YaHei UI"

// Base returns a value, so a window can apply accessibility preferences
// without mutating another window's theme.
func Base(dark bool) ui.Theme {
	if dark {
		return darkTheme
	}
	return lightTheme
}

// Colors returns the surface roles for the requested theme.
func Colors(dark bool) Palette {
	if dark {
		return darkPalette
	}
	return lightPalette
}
