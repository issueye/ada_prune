package ui

import (
	"time"

	gui "github.com/egoist/mygo/ui"
)

// drawerOptions is the content and chrome of a right-edge detail drawer.
// Header adds page-specific actions before the close button; Footer is the
// whole bottom bar, kept fixed while Body scrolls. A zero Width uses 360 DIPs.
type drawerOptions struct {
	Title   string
	Caption string
	Width   float32
	Header  func()
	Body    func()
	Footer  func()
	OnClose func()
}

// logDetailOpen reports whether the request detail drawer is on screen. The
// index must still address a fetched row: a stale selection whose row is gone
// is not a drawer, and must not keep the window shortcuts blocked.
func (s *uiState) logDetailOpen() bool {
	return s.page == "/logs" && s.logSel >= 0 && s.logSel < len(s.logs.Rows)
}

// providerDetailOpen is the provider drawer's equivalent.
func (s *uiState) providerDetailOpen() bool {
	return s.page == "/providers" && s.providerSel >= 0 && s.providerSel < len(s.providers)
}

// modalDrawer shows a right-edge detail drawer over a dimmed, modal backdrop.
// Call it every frame from the page that owns the drawer. With open false it
// only keeps the overlay layer alive, so an exit transition finishes and the
// next opening animates in, the same contract components.Dialog follows.
//
// MyGo v0.10.0 has no drawer widget; this is its documented own-overlay
// recipe (docs/ui/overlays.md): Overlay, Modal and OverlayShortcut, with the
// panel claiming its own clicks. The header's close button, Escape and a
// press on the backdrop all run OnClose.
func modalDrawer(c *gui.Context, open bool, options drawerOptions) {
	if !open {
		gui.Overlay(c, func() {})
		return
	}
	t := c.Theme()
	width := options.Width
	if width <= 0 {
		width = 360
	}
	if w, _ := c.Size(); w-2*spS < width {
		width = w - 2*spS
	}
	gui.Overlay(c, func() {
		// The backdrop dims the whole window, but the panel starts below
		// the title bar: flush with the top edge its header — and the
		// close button at its right end — would sit under the window's
		// own minimise/maximise/close controls.
		back := gui.Row(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).
			Justify(gui.End).Padding(titleBarHeight(c)+spS, spS, spS, spS).
			Background(gui.RGBA(0, 0, 0, 0.18)).Modal().Transition(drawerFade)
		clicked := back.Clicked()
		escape := back.OverlayShortcut(0, gui.KeyEscape)
		if clicked || escape {
			if options.OnClose != nil {
				options.OnClose()
			}
		}
		back.Children(func() {
			panel := gui.Column(c).Width(width).FillHeight().Radius(cardRadius).
				Background(t.Surface).Border(1, t.Border).Clip().
				Shadow(0, t.Space(2), t.Space(6), 0, gui.RGBA(0, 0, 0, 0.12)).
				Transition(drawerSlide)
			panel.Role(gui.RoleDialog).Label(options.Title)
			// The panel is its own hit target: only the dimmed area behind it
			// counts as a backdrop click (components.Dialog does the same).
			panel.Clicked()
			panel.Children(func() {
				panelHeader(c, options.Title, options.Caption, func() {
					if options.Header != nil {
						options.Header()
					}
					if glyphButton(c, iconClose(), "关闭"+options.Title, "关闭").Clicked() {
						if options.OnClose != nil {
							options.OnClose()
						}
					}
				})
				gui.Scroll(c).FillWidth().Grow(1).Children(func() {
					if options.Body != nil {
						panelBody(c, options.Body)
					}
				})
				if options.Footer != nil {
					options.Footer()
				}
			})
		})
	})
}

// drawerFade and drawerSlide match the app's dialogs (180ms): the backdrop
// fades and the panel slides in from the window edge. Both honor the desktop's
// reduced-motion preference.
var (
	drawerFade = gui.ElementTransition{Duration: 180 * time.Millisecond, Colors: true,
		Enter: &gui.Motion{Opacity: 0}, Exit: &gui.Motion{Opacity: 0}}
	drawerSlide = gui.ElementTransition{Duration: 180 * time.Millisecond, Colors: true,
		Enter: &gui.Motion{X: 24, Opacity: 0}, Exit: &gui.Motion{X: 24, Opacity: 0}}
)
