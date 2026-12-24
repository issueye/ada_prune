package ui

import (
	_ "embed"

	gui "github.com/egoist/mygo/ui"
)

// brandLogoPNG is the AdaPrune mark ("汇流成滴": streams converging
// into a leaf funnel over one terracotta drop), rendered by
// tools/genicon from the same geometry as the app and tray icons.
// The warm-paper tile keeps it visible on the dark rail too.
//
//go:embed logo.png
var brandLogoPNG []byte

// brandLogo is the decoded sidebar bitmap; nil only if the embedded
// PNG somehow fails to decode, in which case the brand falls back
// to the monogram plate.
var brandLogo, _ = gui.DecodeBitmap(brandLogoPNG)
