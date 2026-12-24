package ui

import (
	"fmt"
	"strconv"

	gui "github.com/egoist/mygo/ui"
	"github.com/learningdog1/ada_prune/internal/version"
	components "github.com/oneo-me/onevra/source/components"
)

// view builds the window: the title bar the app draws itself, then the two
// columns the design is made of — the navigation rail standing on the window
// ground, and the workspace card floating on it with the page header, the page
// body and the status strip inside.
func (s *uiState) view(c *gui.Context) {
	c.SetTheme(appTheme(s.dark))
	t := c.Theme()
	s.registerShortcuts(c)
	gui.Column(c).Fill().Background(t.Background).Children(func() {
		s.titleBar(c)
		gui.Row(c).Grow(1).AlignItems(gui.Stretch).Children(func() {
			s.railColumn(c)
			s.workspace(c)
		})

		// The toast stack overlays the window's top-right corner: success
		// feedback and failures alike, so no page reserves room for either.
		s.toastViewport(c)

		// The provider form is a modal so it can be opened from anywhere and
		// cannot be confused with the page behind it. Escape or a click outside
		// closes it (mygo clears the flag).
		components.Dialog(c, &s.formOpen, components.DialogOptions{Label: "供应商表单"}, func(panel gui.Element) {
			panel.Width(680)
			s.providerDialog(c)
		})
		components.Dialog(c, &s.modelFormOpen, components.DialogOptions{Label: "模型表单"}, func(panel gui.Element) {
			panel.Width(640)
			s.modelDialog(c)
		})
		components.Dialog(c, &s.discoverOpen, components.DialogOptions{Label: "从上游拉取模型"}, func(panel gui.Element) {
			panel.Width(600)
			s.discoverDialog(c)
		})
		components.Dialog(c, &s.routeFormOpen, components.DialogOptions{Label: "路由模型表单"}, func(panel gui.Element) {
			panel.Width(680)
			s.routeDialog(c)
		})
		components.Dialog(c, &s.keyFormOpen, components.DialogOptions{Label: "客户端密钥表单"}, func(panel gui.Element) {
			panel.Width(460)
			s.keyDialog(c)
		})
		components.Dialog(c, &s.paletteOpen, components.DialogOptions{Label: "命令面板"}, func(panel gui.Element) {
			panel.Width(560)
			s.paletteDialog(c)
		})

		// The destructive-action confirmation sits above everything, including
		// the forms it may be opened from. Escape or 取消 drops the action.
		switch components.AlertDialog(c, &s.confirmOpen, components.AlertDialogOptions{
			Title: s.confirmTitle, Message: s.confirmMessage,
			ConfirmLabel: s.confirmLabel, CancelLabel: "取消",
		}) {
		case components.DialogConfirmed:
			action := s.confirmAction
			s.confirmAction = nil
			if action != nil {
				action()
			}
		case components.DialogCancelled:
			// 取消, Escape or a backdrop click: nothing destructive may run later.
			s.confirmAction = nil
		}

		// A confirmed client-key copy reveals here, with this frame's
		// context: the clipboard write needs a live one, and the menu click
		// that asked for confirmation belonged to an earlier frame.
		if s.pendingKeyCopyID != 0 {
			id := s.pendingKeyCopyID
			s.pendingKeyCopyID = 0
			s.revealAndCopy(c, id)
		}
	})
}

// workspace is the paper card: the page header, the page body and the status
// strip all live inside it. The card is inset from the window's top, right and
// bottom edges so the rail reads as the desk and the card as the sheet laid on
// it.
func (s *uiState) workspace(c *gui.Context) {
	t := c.Theme()
	gui.Column(c).Grow(1).FillHeight().Padding(0, spS, spS, 0).Children(func() {
		gui.Column(c).Grow(1).FillHeight().Radius(cardRadius).
			Background(t.Surface).Border(1, t.Border).Clip().Children(func() {
			s.header(c)
			gui.Divider(c)
			s.pageBody(c)
			gui.Divider(c)
			s.footer(c)
		})
	})
}

// registerShortcuts wires the window-level keys: refresh, page jumps by number
// and the command palette. They yield while a dialog covers the window, so a
// stray chord never acts on the page underneath.
func (s *uiState) registerShortcuts(c *gui.Context) {
	c.OnShortcut(gui.Cmd, gui.KeyR, func() {
		if s.dialogOpen() {
			return
		}
		s.pageErr = ""
		s.reload()
	})
	c.OnShortcut(gui.Cmd, gui.KeyK, func() {
		if s.dialogOpen() {
			return
		}
		s.paletteQuery = ""
		s.paletteOpen = true
	})
	// The sidebar toggle lives on Cmd+\ : Cmd+B collides with the text editor's
	// emacs bindings (B is caret-left), which would swallow it while typing.
	c.OnShortcut(gui.Cmd, gui.KeyBackslash, func() {
		if s.dialogOpen() {
			return
		}
		s.toggleSidebar()
	})
	for i, item := range navItems() {
		if i >= 9 {
			break
		}
		key := gui.Key1 + gui.Key(i)
		target := item.Path
		c.OnShortcut(gui.Cmd, key, func() {
			if s.dialogOpen() {
				return
			}
			s.navigate(target)
		})
	}
}

// pageBody switches on the current page; each page lives in its own file.
// Until the page's first load lands it shows the loading panel instead, so
// "not loaded yet" and "loaded and empty" never look alike — an empty-state
// CTA must not invite creating what may already exist.
func (s *uiState) pageBody(c *gui.Context) {
	if !s.pageLoaded {
		s.pageStatePanel(c)
		return
	}
	switch s.page {
	case "/logs":
		s.logsPage(c)
	case "/usage":
		s.usagePage(c)
	case "/providers":
		s.providersPage(c)
	case "/models":
		s.modelsPage(c)
	case "/route-models":
		s.routeModelsPage(c)
	case "/chat":
		s.chatPage(c)
	case "/credentials":
		s.credentialsPage(c)
	case "/keys":
		s.keysPage(c)
	case "/endpoints":
		s.endpointsPage(c)
	case "/settings":
		s.settingsPage(c)
	case "/about":
		s.aboutPage(c)
	default:
		s.dashboardPage(c)
	}
}

// pageStatePanel is the body before the current page's first load lands:
// a loading note while the fetch is in flight, or the failure with a retry
// when it already came back with an error. Either way the page's own empty
// states stay out of it.
func (s *uiState) pageStatePanel(c *gui.Context) {
	s.pageScroll(c, func() {
		surface(c, func() {
			panelBody(c, func() {
				if s.pageErr != "" {
					emptyPanel(c, iconWarning(), "加载失败",
						s.pageErr+"。数据尚未载入，这不代表页面为空。", func() {
							if primaryButton(c, "重试").Clicked() {
								s.pageErr = ""
								s.reload()
							}
						})
					return
				}
				gui.Row(c).FillWidth().Padding(28, cardPadding).Gap(spS).
					AlignItems(gui.Center).Justify(gui.Center).Children(func() {
					components.Spinner(c, components.SpinnerRing).Label("加载中")
					gui.Text(c, "正在加载…").FontSize(fsBody).
						TextColor(c.Theme().TextMuted)
				})
			})
		})
	})
}

// fmtUptime renders seconds as a compact uptime.
func fmtUptime(seconds int64) string {
	switch {
	case seconds < 60:
		return fmt.Sprintf("%ds", seconds)
	case seconds < 3600:
		return fmt.Sprintf("%dm", seconds/60)
	case seconds < 86400:
		return fmt.Sprintf("%dh%02dm", seconds/3600, (seconds%3600)/60)
	default:
		return fmt.Sprintf("%dd%02dh", seconds/86400, (seconds%86400)/3600)
	}
}

// titleBar is the window's own drag strip: the palette's doorway on the left,
// the theme switch on the right, and nothing that reports — run state and
// counts belong to the status strip at the foot of the workspace card. The
// window's own controls float above it, so its padding comes from the room they
// take.
// titleBarHeight is the height the self-drawn title bar occupies, floored
// so the strip never collapses on platforms that report no inset. Overlays
// that reach the window's top edge (the detail drawer) start below it, clear
// of the window controls floating in the strip.
func titleBarHeight(c *gui.Context) float32 {
	if height := c.TitleBar().Height; height >= 36 {
		return height
	}
	return 36
}

func (s *uiState) titleBar(c *gui.Context) {
	t := c.Theme()
	bar := c.TitleBar()
	height := titleBarHeight(c)

	gui.Row(c).Height(height).FillWidth().Padding(0, bar.Right+spS, 0, bar.Left+10).
		DragWindow().Background(t.Background).AlignItems(gui.Center).Children(func() {
		// The palette's doorway sits in the chrome so it is reachable from
		// every page without hunting for a shortcut.
		search := components.Button(c, "", components.ButtonOutline).
			Label("搜索页面、上游或模型").Width(272).Height(30).Padding(0, 10).
			Justify(gui.Start).Gap(6)
		search.Children(func() {
			components.Icon(c, iconSearch()).Size(fsLabel, fsLabel).TextColor(t.TextMuted)
			gui.Text(c, "搜索页面、上游或模型").FontSize(fsLabel).TextColor(t.TextMuted).
				SingleLine()
			gui.Spacer(c)
			gui.Text(c, "Ctrl K").FontSize(fsMicro).Font(monoFamily).TextColor(textFaint(t))
		})
		if search.Clicked() {
			s.paletteQuery = ""
			s.paletteOpen = true
		}

		gui.Spacer(c)

		// The mini window's switch lives in the chrome because the card
		// itself is mouse-passthrough by default and cannot be clicked.
		miniLabel := "显示桌面小窗"
		if s.mini.prefs.Enabled {
			miniLabel = "隐藏桌面小窗"
		}
		miniBtn := components.IconButton(c, iconMini(), miniLabel, components.IconButtonPlain)
		if s.mini.prefs.Enabled {
			miniBtn.TextColor(accentInk(t))
		}
		if miniBtn.Clicked() {
			s.toggleMini()
		}

		label := "切换到深色"
		if s.dark {
			label = "切换到浅色"
		}
		b := components.IconButton(c, iconTheme(s.dark), label, components.IconButtonPlain)
		if b.Clicked() {
			s.toggleTheme()
		}
	})
}

// railColumn measures the rail and builds it. The width is the only thing the
// rest of the window sees; the folding decision itself belongs to sidebar.
func (s *uiState) railColumn(c *gui.Context) {
	// The design's portrait variant folds the rail by itself below the wide
	// breakpoint — the user's preference still wins on a wide window.
	folded := s.sidebarCollapsed
	width := railWidth
	if w, _ := c.Size(); w < railBreakPnt {
		folded = true
	}
	if folded {
		width = railFoldedW
	}
	gui.Column(c).Width(width).FillHeight().Children(func() {
		s.sidebar(c, folded)
	})
}

// header is the page's masthead: the title, its one-line subtitle, then the
// actions the current page owns — the create buttons, filters and toggles live
// here so every page's primary move sits in the same place. It is compact on
// purpose: the card's own hairlines carry the structure, and a masthead tall
// enough to be a hero would push the data off a 640px window.
func (s *uiState) header(c *gui.Context) {
	t := c.Theme()
	meta, ok := pageTitles[s.page]
	if !ok {
		meta = pageTitle{"", "总览", ""}
	}
	gui.Row(c).FillWidth().Padding(9, spXL, 9, spXL).Gap(spL).
		AlignItems(gui.Center).Children(func() {
		gui.Row(c).Gap(spS).AlignItems(gui.Baseline).Grow(1).Children(func() {
			gui.Text(c, meta.Title).FontSize(fsSection).Bold().SingleLine()
			gui.Text(c, meta.Subtitle).FontSize(fsLabel).TextColor(t.TextMuted).
				SingleLine()
		})
		gui.Row(c).Gap(spS).AlignItems(gui.Center).Children(func() {
			s.pageActions(c)
			if s.loading {
				components.Spinner(c, components.SpinnerRing).Label("加载中")
			}
			b := components.IconButton(c, iconRefresh(), "刷新", components.IconButtonPlain)
			if b.Clicked() {
				s.pageErr = ""
				s.reload()
			}
		})
	})
}

// pageActions renders the current page's own controls in the header: the move
// the page exists for, one click away from anywhere on it.
func (s *uiState) pageActions(c *gui.Context) {
	t := c.Theme()
	switch s.page {
	case "/", "/providers":
		if primaryIconButton(c, iconPlus(), "新建供应商").Clicked() {
			s.openNewProvider()
		}
	case "/logs":
		// The tail follows the 5s poll while on; off means the table only
		// moves when the user refreshes, so a row stays put to read.
		live := s.liveTail
		components.Switch(c, &live, "实时刷新", components.SwitchOptions{Compact: true})
		s.liveTail = live
	case "/models":
		if iconButton(c, iconDownload(), "从上游拉取").Clicked() {
			s.openDiscover()
		}
		if primaryIconButton(c, iconPlus(), "添加模型").Clicked() {
			s.openModelForm()
		}
	case "/route-models":
		if primaryIconButton(c, iconPlus(), "新建路由模型").Clicked() {
			s.openRouteForm()
		}
	case "/keys":
		if primaryIconButton(c, iconPlus(), "新建客户端密钥").Clicked() {
			s.openKeyForm()
		}
	case "/credentials":
		if iconButton(c, iconRefresh(), "刷新额度").Clicked() {
			s.run("刷新额度", func() error {
				_, err := s.app.Admin.RefreshAllUsage(s.ctx())
				return err
			})
		}
	case "/settings":
		if n := s.dirtySettingsCount(); n > 0 {
			pill(c, fmt.Sprintf("未保存 %d 项", n), t.Warning, washTone(t.Warning))
		}
		if secondaryButton(c, "重新载入").Clicked() {
			s.settingsError = ""
			s.reload()
		}
		if primaryButton(c, "保存").Clicked() {
			s.saveSettings()
		}
	}
}

// footer is the workspace card's status strip: the run state and the bound
// address on the left, the changing numbers on the right. It sits inside the
// card, under a hairline, so the page above it is the only thing that scrolls.
func (s *uiState) footer(c *gui.Context) {
	t := c.Theme()
	gui.Row(c).Height(30).FillWidth().Padding(0, spXL).Gap(spM).
		AlignItems(gui.Center).Children(func() {
		dot := t.Success
		if s.overview.Degraded {
			dot = t.Warning
		}
		gui.Row(c).Gap(6).AlignItems(gui.Center).Children(func() {
			gui.Box(c).Size(6, 6).Radius(3).Background(dot)
			gui.Text(c, "网关运行中").FontSize(fsLabel).TextColor(textSecondary(t))
		})
		gui.Text(c, s.endpoint()).FontSize(fsLabel).Font(monoFamily).
			TextColor(t.TextMuted).SingleLine()
		gui.Text(c, "· 在途 "+fmtInt(s.overview.Inflight)).FontSize(fsLabel).
			Font(monoFamily).TextColor(t.TextMuted)
		gui.Text(c, "· 运行 "+fmtUptime(s.overview.UptimeSec)).FontSize(fsLabel).
			Font(monoFamily).TextColor(t.TextMuted)

		gui.Spacer(c)

		gui.Text(c, fmt.Sprintf("适配器 %d · v%s", len(s.adapters), version.Version)).
			FontSize(fsLabel).Font(monoFamily).TextColor(t.TextMuted).SingleLine()
	})
}

// endpoint renders the listener address. The actually bound host/port wins:
// the configured port can drift when the desktop shell scans for a free one,
// and the UI must never advertise an address that does not answer.
func (s *uiState) endpoint() string {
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
	return fmt.Sprintf("http://%s:%d", host, port)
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

// pageScroll is the standard scrollable page body: the page's content in one
// scrollport under the fixed header, with the design's gutter.
func (s *uiState) pageScroll(c *gui.Context, fn func()) {
	// The scroll state is per page: without its own identity, the next page
	// inherits the previous page's offset (e.g. a scrolled settings page opens
	// the key table part-way down, and a 720px window shows a clipped remnant
	// of the models filter on top of the key table).
	gui.Scroll(c).Key(s.page).Grow(1).FillWidth().Children(func() {
		gui.Column(c).FillWidth().Padding(spL, spXL, spXL, spXL).Gap(spM).
			Children(fn)
	})
}
