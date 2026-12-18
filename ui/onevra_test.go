package ui

import (
	"testing"

	onetheme "github.com/oneo-me/onevra/source/theme"
)

// TestAppThemeComesFromOnevra pins the design contract of the 2026-12 UI
// pass: the console's palette is Onevra's warm paper / charcoal palette, with
// the console's denser type and spacing kept as the only local overrides.
func TestAppThemeComesFromOnevra(t *testing.T) {
	for _, dark := range []bool{false, true} {
		got := appTheme(dark)
		want := onetheme.Palette(dark)
		if got.Dark != dark || got.Background != want.Background || got.Surface != want.Surface ||
			got.Border != want.Border || got.Text != want.Text || got.TextMuted != want.TextMuted ||
			got.Accent != want.Accent || got.AccentText != want.AccentText ||
			got.Success != want.Success || got.Warning != want.Warning || got.Danger != want.Danger {
			t.Fatalf("appTheme(%v) diverges from Onevra's palette: got %+v, want %+v", dark, got, want)
		}
		if got.Radius != want.Radius || got.Spacing != 4 || got.FontSize != fsBody {
			t.Fatalf("appTheme(%v) metrics = radius %v spacing %v font %v; want %v / 4 / %v",
				dark, got.Radius, got.Spacing, got.FontSize, want.Radius, fsBody)
		}
	}
	// The derived helpers follow the palette in both modes: the accent ink is
	// readable on its ground and the selected rail face is a translucent text
	// wash rather than a hard-coded blue.
	for _, dark := range []bool{false, true} {
		th := appTheme(dark)
		if accentInk(th) != th.Accent || accentWash(th) != th.Background.Mix(th.Accent, 0.12) {
			t.Fatalf("derived accent helpers no longer follow the Onevra palette (dark=%v)", dark)
		}
		if railActive(th) != th.Text.Alpha(0.10) {
			t.Fatalf("railActive no longer follows the Onevra neutral selection wash (dark=%v)", dark)
		}
	}
}
