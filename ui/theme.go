package ui

import gui "github.com/egoist/mygo/ui"

// appTheme returns the console's design tokens, the "白纸 · 发丝线" system: a
// near-white window ground, a white workspace card floating on it, hairline
// rules instead of shadows, and one quiet navy ink. The night palette is the
// same structure one step darker, never a different layout.
//
// The depth model is two surfaces and one rule: Background is the window ground
// the navigation rail sits on, Surface is the workspace card and every control
// face, and Border is the 1px line that separates them. Nothing here draws a
// shadow — the only elevation in the app is the modal overlay.
//
// Accent is the fill, not the ink. A table's chosen row is painted with
// Accent and its cells are tinted AccentText (ui.Table's own look), so Accent
// must stay dark enough for white text; text that merely reads as "accent"
// takes accentInk instead, which is the readable sibling of the fill.
func appTheme(dark bool) *gui.Theme {
	if dark {
		return &gui.Theme{
			Dark: true,
			// Charcoal ground, a card a step above it, controls a step above
			// that: deep surfaces, text that stops short of white.
			Background:     gui.Hex("#131518"),
			Surface:        gui.Hex("#1A1C20"),
			SurfaceHover:   gui.Hex("#262A30"),
			SurfacePressed: gui.Hex("#2C3037"),
			Border:         gui.Hex("#363C45"),
			Text:           gui.Hex("#CBD0D8"),
			TextMuted:      gui.Hex("#969EAA"),
			Accent:         gui.Hex("#3D5F8A"),
			AccentHover:    gui.Hex("#486C98"),
			AccentPressed:  gui.Hex("#31527A"),
			AccentText:     gui.Hex("#E4EBF4"),
			Danger:         gui.Hex("#D5A0A8"),
			Warning:        gui.Hex("#CFB58D"),
			Success:        gui.Hex("#99BFAC"),
			Selection:      gui.RGBA(145, 175, 212, 0.22),
			Focus:          gui.RGBA(121, 155, 196, 0.70),
			Inverse:        gui.Hex("#2E333B"),
			InverseText:    gui.Hex("#E6EAF0"),
			Scrollbar:      gui.RGBA(203, 208, 216, 0.30),
			ScrollbarWidth: 8,
			Radius:         6,
			Spacing:        4,
			FontSize:       13,
		}
	}
	return &gui.Theme{
		// White paper: separation comes from hairlines, never from fills.
		Background:     gui.Hex("#F7F8FA"),
		Surface:        gui.Hex("#FFFFFF"),
		SurfaceHover:   gui.Hex("#F4F5FA"),
		SurfacePressed: gui.Hex("#EAECF2"),
		Border:         gui.Hex("#E5E7F0"),
		Text:           gui.Hex("#1A2A3D"),
		TextMuted:      gui.Hex("#6B788C"),
		Accent:         gui.Hex("#1D4D87"),
		AccentHover:    gui.Hex("#16345C"),
		AccentPressed:  gui.Hex("#0F2544"),
		AccentText:     gui.Hex("#FFFFFF"),
		Danger:         gui.Hex("#A52C43"),
		Warning:        gui.Hex("#8A6013"),
		Success:        gui.Hex("#14724F"),
		Selection:      gui.RGBA(29, 77, 135, 0.14),
		Focus:          gui.RGBA(29, 77, 135, 0.42),
		Inverse:        gui.Hex("#1A1C20"),
		InverseText:    gui.Hex("#F4F5FA"),
		Scrollbar:      gui.RGBA(26, 42, 61, 0.22),
		ScrollbarWidth: 8,
		Radius:         6,
		Spacing:        4,
		FontSize:       13,
	}
}

// railColor is the navigation rail's fill. The rail is the window ground
// itself, so the workspace card beside it reads as paper laid on the desk; the
// two tones differ by a hair, which is exactly the intended quietness.
func railColor(t *gui.Theme) gui.Color {
	return t.Background
}

// railActive is the pill behind the navigation row of the current page: one
// neutral step below the rail, never a brand tint. The label carries the
// weight change instead, as a native source list does.
func railActive(t *gui.Theme) gui.Color {
	if t.Dark {
		return gui.Hex("#24272D")
	}
	return gui.Hex("#EEF0F4")
}

// accentInk is the readable accent: links, an icon that has to look chosen,
// the label of a primary action that is drawn as text. Accent itself is a fill
// and is too heavy for small type on paper.
func accentInk(t *gui.Theme) gui.Color {
	if t.Dark {
		return gui.Hex("#91AFD4")
	}
	return gui.Hex("#1D4D87")
}

// accentWash is the selected-chip tint: the surface of a chosen facet, of an
// accent-tinted badge, of the empty-state glyph plate.
func accentWash(t *gui.Theme) gui.Color {
	if t.Dark {
		return gui.Hex("#273343")
	}
	return gui.Hex("#E8F1FB")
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

// infoTone is the informational blue: distinct from both the navy accent and
// the semantic states, used for chips that describe a mechanism (流式, SSE).
// The theme struct has no slot for it, so it derives from Dark like railColor.
func infoTone(t *gui.Theme) gui.Color {
	if t.Dark {
		return gui.Hex("#8FB8F0")
	}
	return gui.Hex("#2A78D6")
}

// textSecondary is text-2: the second line of a table row, a subtitle, a value
// that reads under its label. Denser than the muted label tone, lighter than
// the body.
func textSecondary(t *gui.Theme) gui.Color {
	if t.Dark {
		return gui.Hex("#ADB5C0")
	}
	return gui.Hex("#45566D")
}

// textFaint is text-4: the disabled and placeholder tone. Never used for text
// that has to be read.
func textFaint(t *gui.Theme) gui.Color {
	if t.Dark {
		return gui.Hex("#6B7891")
	}
	return gui.Hex("#A9B2C0")
}

// hairline is the divider color: the border tone at full strength on paper,
// which is the only depth cue the console spends.
func hairline(t *gui.Theme) gui.Color {
	return t.Border
}
