package ui

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
)

// TestRenderNarrowPages writes the main pages at the window's breakpoints, so
// the responsive layout can be inspected by eye at 720, 1000 and 1280 wide.
// It asserts nothing about pixels and runs only when RENDER_UI=1.
func TestRenderNarrowPages(t *testing.T) {
	if os.Getenv("RENDER_UI") == "" {
		t.Skip("set RENDER_UI=1 to render page screenshots")
	}
	state, tt := newTester(t)
	// The desktop window hides its title bar, so the controls take room on the
	// right (140 DIPs for three buttons on Windows).
	tt.SetTitleBar(gui.TitleBar{Height: 40, Left: 0, Right: 140})
	seedDemoData(t, state)

	out := filepath.Join("..", "build", "ui")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatalf("create output: %v", err)
	}

	pages := map[string]string{
		"/":          "dashboard",
		"/logs":      "logs",
		"/usage":     "usage",
		"/providers": "providers",
		"/models":    "models",
		"/keys":      "keys",
		"/settings":  "settings",
	}
	for _, size := range []struct{ w, h int }{{720, 640}, {1000, 700}} {
		tt.SetSize(size.w, size.h)
		for path, name := range pages {
			state.page = path
			state.logSel = -1
			if err := state.refresh(); err != nil {
				t.Fatalf("%s: refresh: %v", path, err)
			}
			tt.Frame()
			file, err := os.Create(filepath.Join(out,
				fmt.Sprintf("%s-%d.png", name, size.w)))
			if err != nil {
				t.Fatalf("%s: create: %v", name, err)
			}
			if err := png.Encode(file, tt.Image()); err != nil {
				_ = file.Close()
				t.Fatalf("%s: encode: %v", name, err)
			}
			_ = file.Close()
		}
	}

	// The request detail drawer at the narrow breakpoint: an overlay above
	// the compact table rather than a panel below it.
	tt.SetSize(720, 640)
	state.page = "/logs"
	state.logSel = -1
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh logs detail: %v", err)
	}
	state.logSel = 0
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	file, err := os.Create(filepath.Join(out, "logs-detail-720.png"))
	if err != nil {
		t.Fatalf("create logs detail: %v", err)
	}
	if err := png.Encode(file, tt.Image()); err != nil {
		_ = file.Close()
		t.Fatalf("encode logs detail: %v", err)
	}
	_ = file.Close()

	// The provider detail drawer at the narrow breakpoint, the same overlay
	// above the list.
	state.page = "/providers"
	state.providerSel = -1
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh providers detail: %v", err)
	}
	state.providerSel = 0
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	file, err = os.Create(filepath.Join(out, "providers-detail-720.png"))
	if err != nil {
		t.Fatalf("create providers detail: %v", err)
	}
	if err := png.Encode(file, tt.Image()); err != nil {
		_ = file.Close()
		t.Fatalf("encode providers detail: %v", err)
	}
	_ = file.Close()

	t.Logf("rendered the breakpoint set to %s", out)
}
