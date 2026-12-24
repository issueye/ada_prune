package ui

import (
	gui "github.com/egoist/mygo/ui"
	"github.com/learningdog1/ada_prune/internal/version"
	components "github.com/oneo-me/onevra/source/components"
)

// The rail's two widths: the full bar with its group titles and labels, and the
// icon rail the user folds it to. The 56px rail is a column of glyphs, so it
// keeps the app usable in a narrow window without a second navigation.
const (
	railWidth    float32 = 200
	railFoldedW  float32 = 56
	railBreakPnt float32 = 1000
)

// sidebar is the navigation rail: the brand at its head, the pages in their
// groups, and the reference strip at its foot. It stands on the window ground
// rather than on paper: the workspace card beside it is the sheet, and the rail
// is the desk it lies on. Two shapes, one tree — the folded rail keeps every
// page reachable by its icon.
func (s *uiState) sidebar(c *gui.Context, folded bool) {
	t := c.Theme()
	previous := s.page

	gui.Column(c).FillHeight().Padding(0, 10, 0, 10).Children(func() {
		// The brand: a navy plate with the monogram, the name, the build. It
		// is the rail's masthead, level with the page title across the card.
		s.brand(c, folded)

		gui.Column(c).Gap(1).Grow(1).Children(func() {
			for i, group := range navGroups {
				if i > 0 {
					// A hairline between groups, inset from the rail's edges so
					// it reads as a rule rather than a broken border.
					gui.Box(c).Height(1).FillWidth().Background(t.Border).
						Margin(spS, 0, spS, 0)
				}
				if folded {
					// The rail drops the titles but keeps the group rhythm.
					gui.Box(c).Height(spXS)
				} else {
					gui.Text(c, group.Title).FontSize(fsMicro).TextColor(t.TextMuted).
						LetterSpacing(0.6).Padding(spXS, 8, 3, 8)
				}
				for _, item := range group.Items {
					s.navRow(c, item, folded)
				}
			}
		}).Grow(1)

		gui.Divider(c)
		s.sidebarFooter(c, folded)
		s.sidebarToggle(c, folded)
	})

	if s.page != previous {
		s.onPageChange()
	}
}

// brand is the rail's head: the monogram plate, the product name and its build.
// Folded, the plate alone carries it, named for assistive technology.
func (s *uiState) brand(c *gui.Context, folded bool) {
	t := c.Theme()
	row := gui.Row(c).Height(44).Gap(spS).AlignItems(gui.Center).Padding(0, 8)
	if folded {
		row = row.Padding(0, 0).Justify(gui.Center)
	}
	row.Children(func() {
		// The logo tile carries its own warm-paper ground, so it reads
		// on the light and dark rail alike; the monogram plate is only
		// a fallback if the embedded bitmap ever fails to decode.
		var plate gui.Element
		if brandLogo != nil {
			plate = gui.Image(c, brandLogo).Size(24, 24).Radius(6)
		} else {
			plate = gui.Box(c).Size(24, 24).Radius(6).Center().Background(t.Accent)
			plate.Children(func() {
				gui.Text(c, "A").FontSize(fsLabel).Bold().TextColor(t.AccentText)
			})
		}
		if folded {
			plate.Label("AdaPrune")
			return
		}
		gui.Text(c, "AdaPrune").FontSize(fsCard).Bold().SingleLine()
		gui.Spacer(c)
		tag(c, "v"+version.Version, t.TextMuted, t.SurfaceHover)
	})
}

// navCount is the quiet number a navigation row carries on the right: how much
// the page holds. Only the pages whose size is a fact worth a glance get one,
// so the rail never reads as a second table.
func (s *uiState) navCount(path string) string {
	var n int64
	switch path {
	case "/logs":
		n = s.overview.Today.Requests
	case "/providers":
		n = s.overview.Providers.Total
	case "/models":
		n = s.overview.Models.Total
	case "/route-models":
		n = int64(len(s.routeModels))
	default:
		return ""
	}
	if n <= 0 {
		return ""
	}
	return fmtCompact(n)
}

// navRow is one sidebar item: a neutral pill when chosen, with the label taking
// the heavier weight rather than a brand tint — the way a native source list
// marks the current place. Enter or Space activates the focused row, so the
// sidebar works without a pointer. Folded, the icon alone carries the page.
func (s *uiState) navRow(c *gui.Context, item navItem, folded bool) {
	t := c.Theme()
	selected := s.page == item.Path

	if !folded {
		// Onevra's sidebar item owns the selected face, the accessible
		// selected state and Enter/Space activation. The leading icon keeps
		// the console's quieter unselected tone; the trailing count stays
		// right-aligned through the slot helper.
		row := components.SidebarItemWithSlots(c, item.Label, selected,
			func(cc *gui.Context, size float32) {
				if item.Icon == nil {
					return
				}
				tone := cc.Theme().TextMuted
				if selected {
					tone = accentInk(cc.Theme())
				}
				components.Icon(cc, item.Icon()).Size(size, size).TextColor(tone)
			},
			func(cc *gui.Context, size float32) {
				if count := s.navCount(item.Path); count != "" {
					components.Text(cc, count).FontSize(fsMicro).Font(monoFamily).
						TextColor(cc.Theme().TextMuted).SingleLine()
				}
			})
		if row.Clicked() {
			s.page = item.Path
		}
		return
	}

	row := gui.Row(c.Key(item.Path)).Padding(0, 8).Height(30).Radius(5).
		Gap(spS).AlignItems(gui.Center).Focusable().Cursor(gui.CursorPointer)
	row = row.Padding(0, 0).Justify(gui.Center)
	if selected {
		row.Background(railActive(t))
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}

	row.Children(func() {
		if item.Icon != nil {
			tone := t.TextMuted
			if selected {
				tone = accentInk(t)
			}
			icon := gui.Icon(c, item.Icon()).FontSize(15).TextColor(tone)
			icon.Label(item.Label).Tooltip(item.Label)
		}
	})

	if row.Clicked() || row.Shortcut(0, gui.KeyEnter) || row.Shortcut(0, gui.KeySpace) {
		s.page = item.Path
	}
}

// sidebarFooter is the rail's bottom strip: the address a client points at
// (click to copy), then where the data lives and how long the gateway has been
// up. The rail's quietest lines, deliberately: this is reference, not a reading.
func (s *uiState) sidebarFooter(c *gui.Context, folded bool) {
	t := c.Theme()
	if folded {
		// The rail keeps the one glanceable bit: the storage dot.
		dot := t.Success
		if s.overview.Degraded {
			dot = t.Warning
		}
		gui.Row(c).Justify(gui.Center).Padding(spS, 0).Children(func() {
			gui.Box(c).Size(6, 6).Radius(3).Background(dot).
				Tooltip(storageLabel(s.overview.Degraded))
		})
		return
	}
	gui.Column(c).Padding(spS, 10, spXS, 10).Gap(4).Children(func() {
		chip := gui.Row(c).FillWidth().Height(28).Padding(0, 8).Radius(5).Gap(6).
			AlignItems(gui.Center).Background(t.Surface).Border(1, t.Border).
			Cursor(gui.CursorPointer)
		chip.Children(func() {
			gui.Text(c, s.endpointHostPort()).FontSize(fsMicro).Font(monoFamily).
				TextColor(textSecondary(t)).SingleLine().Grow(1)
			gui.Icon(c, iconCopy()).FontSize(fsMicro).TextColor(t.TextMuted).
				Label("复制服务地址")
		})
		if chip.Hovered() {
			chip.BorderColor(t.Border.Mix(t.Text, 0.2))
		}
		if chip.Clicked() {
			c.WriteClipboard(s.endpoint())
			s.flash("已复制到剪贴板", false)
		}

		gui.Row(c).Gap(spS).AlignItems(gui.Center).Children(func() {
			gui.Text(c, storageLabel(s.overview.Degraded)).
				FontSize(fsMicro).TextColor(t.TextMuted).SingleLine()
			gui.Spacer(c)
			gui.Text(c, fmtUptime(s.overview.UptimeSec)).FontSize(fsMicro).
				Font(monoFamily).TextColor(t.TextMuted).SingleLine()
		})
	})
}

// sidebarToggle folds or unfolds the rail; the choice persists (see
// toggleSidebar). It is `sidebarToggle`'s one job, and it stays at the rail's
// foot so it never moves under the pointer as pages change.
func (s *uiState) sidebarToggle(c *gui.Context, folded bool) {
	t := c.Theme()
	row := gui.Row(c.Key("sidebar-toggle")).Height(30).Radius(5).Gap(spS).
		AlignItems(gui.Center).Focusable().Cursor(gui.CursorPointer)
	if folded {
		row = row.Padding(0, 0).Justify(gui.Center)
	} else {
		row = row.Padding(0, 8).Margin(0, 10, 0, 10)
	}
	if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		if folded {
			gui.Icon(c, iconSidebarOpen()).FontSize(15).TextColor(t.TextMuted).
				Label("展开侧栏").Tooltip("展开侧栏 (Ctrl+\\)")
			return
		}
		gui.Icon(c, iconSidebarClose()).FontSize(15).TextColor(t.TextMuted)
		gui.Text(c, "收起侧栏").FontSize(fsLabel).TextColor(t.TextMuted).SingleLine()
	})
	if row.Clicked() || row.Shortcut(0, gui.KeyEnter) || row.Shortcut(0, gui.KeySpace) {
		s.toggleSidebar()
	}
}
