package ui

import (
	"bytes"
	"image/png"
	"testing"
)

// The brand and tray bitmaps come from tools/genicon's one geometry;
// these sizes are what the sidebar and tray are built around.
func TestLogoAssetsDecode(t *testing.T) {
	if brandLogo == nil {
		t.Fatal("brand logo bitmap failed to decode")
	}
	for name, data := range map[string][]byte{
		"logo.png":    brandLogoPNG,
		"tray.png":    trayIconPNG,
		"tray@2x.png": trayIcon2xPNG,
	} {
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if cfg.Width != cfg.Height {
			t.Errorf("%s is %dx%d, want square", name, cfg.Width, cfg.Height)
		}
	}
}
