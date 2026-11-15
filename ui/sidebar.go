package ui

import (
	"strconv"

	gui "github.com/egoist/mygo/ui"
)

func (s *uiState) sidebar(c *gui.Context) {
	t := c.Theme()
	previous := s.page

	// Two shapes, one tree: the rail keeps every page reachable by its icon,
	// the full bar adds the group titles and labels. Width is the only thing
	// the rest of the window sees. The design's portrait variant folds the
	// rail by itself below the wide breakpoint — the user's preference still
	// wins on a wide window.
	folded := s.sidebarCollapsed
	if w, _ := c.Size(); w < 1000 {
		folded = true
	}
	width := float32(216)
	if folded {
		width = 56
	}
	gui.Column(c).Width(width).FillHeight().Background(railColor(t)).Children(func() {
		if !folded {
			s.sidebarSignal(c)
			gui.Divider(c)
		}
		gui.Column(c).Padding(spS, 10, spS, 10).Gap(1).Grow(1).Children(func() {
			for _, group := range navGroups {
				if folded {
					// The rail drops the titles but keeps the group rhythm.
					gui.Box(c).Height(spS)
				} else {
					gui.Text(c, group.Title).FontSize(fsLabel).TextColor(t.TextMuted).Padding(10, 8, spXS, 10)
				}
				for _, item := range group.Items {
					s.navRow(c, item, folded)
				}
			}
		}).Grow(1)

		gui.Divider(c)
		s.sidebarFooter(c, folded)
		if w, _ := c.Size(); w >= 1000 {
			// The toggle only matters where the user's choice can hold; below
			// the breakpoint the rail folds by itself.
			s.sidebarToggle(c)
		}
	})

	if s.page != previous {
		s.onPageChange()
	}
}

// sidebarSignal is the rail's instrument: what the gateway moved today, read
// off the same hourly buckets the dashboard charts. Signal first — the nav
// sits under it, not above it.
func (s *uiState) sidebarSignal(c *gui.Context) {
	t := c.Theme()
	gui.Column(c).Padding(spM, 10, spS, 10).Gap(6).Children(func() {
		gui.Row(c).Gap(6).AlignItems(gui.Center).Children(func() {
			gui.Text(c, "网关活动").FontSize(fsLabel).TextColor(t.TextMuted).LetterSpacing(0.4)
			gui.Spacer(c)
			pill(c, "LIVE", t.Success, t.Success.Alpha(0.12))
		})
		gui.Row(c).Gap(3).AlignItems(gui.Baseline).Children(func() {
			gui.Text(c, fmtInt(s.overview.Today.Requests)).FontSize(15).Bold().Font(monoFamily)
			gui.Text(c, "今日请求").FontSize(fsLabel).TextColor(t.TextMuted)
		})
		s.sidebarSpark(c)
	})
}

// sidebarSpark draws the 24 hour bars at rail scale: same shape as the
// dashboard chart, no axes, no hover — a shape, not a reading.
func (s *uiState) sidebarSpark(c *gui.Context) {
	t := c.Theme()
	points := s.overview.Last24h.Points
	if len(points) == 0 {
		return
	}
	peak := s.overview.Last24h.Peak
	if peak <= 0 {
		peak = 1
	}
	gui.Row(c).FillWidth().Height(22).Gap(1).AlignItems(gui.End).Children(func() {
		for _, point := range points {
			height := float32(point.Requests) / float32(peak) * 20
			if height < 1.5 {
				height = 1.5
			}
			gui.Box(c).Grow(1).Height(height).Radius(1).
				Background(t.Accent.Alpha(0.55))
		}
	})
}

// navRow is one sidebar item: a surface pill with an accent bar when chosen.
// Enter or Space activates the focused row, so the sidebar works without a
// pointer. Folded, the icon alone carries the page — named for the reader and
// screen readers, with the label as a tooltip.
func (s *uiState) navRow(c *gui.Context, item navItem, folded bool) {
	t := c.Theme()
	selected := s.page == item.Path

	row := gui.Row(c.Key(item.Path)).Padding(0, 10).Height(30).Radius(8).
		Gap(spS).AlignItems(gui.Center).Focusable().Cursor(gui.CursorPointer)
	if folded {
		row = row.Padding(0, 0).Justify(gui.Center)
	}
	if selected {
		row.Background(t.Surface).Border(1, t.Border)
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}

	labelColor := t.Text
	if selected {
		labelColor = t.Accent
	}

	row.Children(func() {
		bar := gui.Box(c).Size(3, 14).Radius(2)
		if selected {
			bar.Background(t.Accent)
		}
		if item.Icon != nil {
			icon := gui.Icon(c, item.Icon()).FontSize(14).TextColor(labelColor)
			if folded {
				icon.Label(item.Label).Tooltip(item.Label)
			}
		}
		if !folded {
			gui.Text(c, item.Label).FontSize(12).TextColor(labelColor).SingleLine()
		}
	})

	if row.Clicked() || row.Shortcut(0, gui.KeyEnter) || row.Shortcut(0, gui.KeySpace) {
		s.page = item.Path
	}
}

// sidebarToggle folds or unfolds the rail; the choice persists (see
// toggleSidebar). Folded, the chevron alone fills the row.
func (s *uiState) sidebarToggle(c *gui.Context) {
	t := c.Theme()
	folded := s.sidebarCollapsed

	row := gui.Row(c.Key("sidebar-toggle")).Height(30).Radius(7).Gap(spS).
		AlignItems(gui.Center).Focusable().Cursor(gui.CursorPointer)
	if folded {
		row = row.Padding(0, 0).Justify(gui.Center)
	}
	if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		if folded {
			gui.Icon(c, iconChevronRight()).FontSize(14).TextColor(t.TextMuted).
				Label("展开侧栏").Tooltip("展开侧栏")
			return
		}
		gui.Icon(c, iconChevronLeft()).FontSize(14).TextColor(t.TextMuted)
		gui.Text(c, "收起侧栏").FontSize(fsBody).TextColor(t.TextMuted).SingleLine()
	})
	if row.Clicked() || row.Shortcut(0, gui.KeyEnter) || row.Shortcut(0, gui.KeySpace) {
		s.toggleSidebar()
	}
}

// sidebarFooter is the rail's bottom strip: how long the gateway has been up,
// the address a client points at (click to copy), and where the data lives.
func (s *uiState) sidebarFooter(c *gui.Context, folded bool) {
	t := c.Theme()
	if folded {
		// The rail keeps the one glanceable bit: the storage dot.
		dot := t.Success
		if s.overview.Degraded {
			dot = t.Warning
		}
		gui.Row(c).Justify(gui.Center).Padding(spS, 0).Children(func() {
			gui.Box(c).Size(6, 6).Radius(3).Background(dot).Tooltip(storageLabel(s.overview.Degraded))
		})
		return
	}
	gui.Column(c).Padding(spL, spM, spL, spM).Gap(5).Children(func() {
		gui.Row(c).Gap(6).AlignItems(gui.Center).Children(func() {
			dot := t.Success
			if s.overview.Degraded {
				dot = t.Warning
			}
			gui.Box(c).Size(6, 6).Radius(3).Background(dot)
			gui.Text(c, "网关运行中").FontSize(fsLabel).TextColor(t.TextMuted)
			gui.Spacer(c)
			gui.Text(c, fmtUptime(s.overview.UptimeSec)).FontSize(fsLabel).Font(monoFamily).
				TextColor(t.TextMuted)
		})

		chip := gui.Row(c).FillWidth().Height(26).Padding(0, 8).Radius(6).Gap(6).
			AlignItems(gui.Center).Background(t.Surface).Border(1, t.Border).
			Cursor(gui.CursorPointer)
		chip.Children(func() {
			gui.Text(c, s.endpointHostPort()).FontSize(fsLabel).Font(monoFamily).SingleLine().Grow(1)
			gui.Icon(c, iconCopy()).FontSize(11).TextColor(t.TextMuted).Label("复制服务地址")
		})
		if chip.Clicked() {
			c.WriteClipboard(s.endpoint())
			s.flash("已复制到剪贴板", false)
		}

		gui.Text(c, storageLabel(s.overview.Degraded)+" · 在途 "+fmtInt(s.overview.Inflight)).
			FontSize(fsLabel).TextColor(t.TextMuted).SingleLine()
	})
}

// endpointHostPort is the bound address without the scheme, the way a client
// types it into a base URL field.
func (s *uiState) endpointHostPort() string {
	host := s.boundHost
	if host == "" {
		host = s.overview.Host
	}
	if host == "" {
		host = "127.0.0.1"
	}
	port := s.boundPort
	if port == 0 {
		port = s.overview.Port
	}
	return host + ":" + strconv.Itoa(port)
}
