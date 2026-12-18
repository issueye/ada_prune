package ui

import (
	gui "github.com/egoist/mygo/ui"
	onetheme "github.com/oneo-me/onevra/source/theme"
)

// appTheme returns the console's design tokens. The palette comes from
// Onevra (warm paper, warm charcoal, one terracotta accent): it is the design
// system the rest of the Onevra components in this package read, so controls
// and hand-built chrome share one set of colors instead of two competing ones.
//
// The depth model is two surfaces and one rule: Background is the window
// ground the navigation rail sits on, Surface is the workspace card and every
// control face, and Border is the 1px line that separates them. Nothing here
// draws a shadow — the only elevation in the app is the modal overlay.
//
// Accent is the fill, not the ink. A table's chosen row is painted with
// Accent and its cells are tinted AccentText (ui.Table's own look), so Accent
// must stay dark enough for its text; text that merely reads as "accent"
// takes accentInk instead, the readable sibling of the fill.
func appTheme(dark bool) *gui.Theme {
	t := onetheme.Palette(dark)
	// The console keeps its denser type scale (13 instead of the OS default)
	// and its slightly wider scrollbar; everything else is Onevra's palette.
	t.FontSize = 13
	t.Spacing = 4
	t.ScrollbarWidth = 8
	return t
}

// railColor is the navigation rail's fill. The rail is the window ground
// itself, so the workspace card beside it reads as paper laid on the desk; the
// two tones differ by a hair, which is exactly the intended quietness.
func railColor(t *gui.Theme) gui.Color {
	return t.Background
}

// railActive is the pill behind the navigation row of the current page: one
// neutral step below the rail, never a brand tint. Onevra's own sidebar marks
// selection with the text tone at 10%, which works in both palettes.
func railActive(t *gui.Theme) gui.Color {
	return t.Text.Alpha(0.10)
}

// accentInk is the readable accent: links, an icon that has to look chosen,
// the label of a primary action that is drawn as text. Onevra lifts the accent
// in the dark palette so the same token reads on both grounds.
func accentInk(t *gui.Theme) gui.Color {
	return t.Accent
}

// accentWash is the selected-chip tint: the surface of a chosen facet, of an
// accent-tinted badge, of the empty-state glyph plate. Onevra's Badge builds
// the same wash as Background mixed 12% toward the tone.
func accentWash(t *gui.Theme) gui.Color {
	return t.Background.Mix(t.Accent, 0.12)
}

// washTone is the background behind a status badge of the given tone: the
// "success-wash" / "danger-wash" family, a tint deep enough to separate the
// badge from paper and light enough to read the tone as text on it.
func washTone(tone gui.Color) gui.Color {
	return tone.Alpha(0.12)
}

// The type scale, one step per role. The floor is 11px and it is reserved for
// badges and kickers, where all-caps letterforms stay legible; everything the
// operator has to read is 12 or more, which is what keeps a dense table quiet
// rather than small.
const (
	fsMicro   float32 = 11 // badges, kickers, table captions
	fsLabel   float32 = 12 // labels, meta, table secondary, 500
	fsBody    float32 = 13 // body and table primary, 400–600
	fsCard    float32 = 13 // card title, 600
	fsSection float32 = 14 // group title above a panel family, 600
	fsPage    float32 = 20 // page title, 600
	fsKPI     float32 = 22 // instrument numerals, 600, tabular
)

// monoFamily is the family name every platform resolves to its monospace
// face; KPI numerals, ids, keys and durations use it so digits align.
const monoFamily = "monospace"

// infoTone is the informational tone: a mechanism (流式, SSE) rather than a
// verdict. Onevra's palette has four semantic hues and no separate info slot;
// borrowing the accent keeps the warm palette coherent and stays legible in
// both modes.
func infoTone(t *gui.Theme) gui.Color {
	return t.Accent
}

// textSecondary is text-2: the second line of a table row, a subtitle, a value
// that reads under its label. Denser than the muted label tone, lighter than
// the body.
func textSecondary(t *gui.Theme) gui.Color {
	return t.Text.Mix(t.TextMuted, 0.45)
}

// textFaint is text-4: the disabled and placeholder tone. Never used for text
// that has to be read.
func textFaint(t *gui.Theme) gui.Color {
	return t.TextMuted.Alpha(0.70)
}

// hairline is the divider color: the border tone at full strength on paper,
// which is the only depth cue the console spends.
func hairline(t *gui.Theme) gui.Color {
	return t.Border
}
