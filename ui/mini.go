package ui

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	gui "github.com/egoist/mygo/ui"
	"github.com/learningdog1/ada_prune/internal/admin"
	"github.com/learningdog1/ada_prune/internal/gateway"
	"github.com/learningdog1/ada_prune/internal/store"
	components "github.com/oneo-me/onevra/source/components"
)

// The desktop mini window (P26): a frameless, transparent, always-on-top
// card that floats over the desktop showing the model being called right
// now and today's per-model call volume. It is opt-in (default off), mouse
// passthrough by default so it never steals a click from the app under it,
// and every control that can change it lives outside it — the main window's
// title bar, the tray menu and the settings page — because a passthrough
// window cannot be clicked at all. Turning passthrough off makes its header
// a drag handle and reveals lock/close buttons in its corner.

// Mini window geometry: fixed size, so the card never jumps as data lands.
const (
	miniWidth  = 320
	miniHeight = 294
	// miniMargin is the gap kept from the work area's top-right corner for
	// the default position.
	miniMargin = 16
	// miniPollInterval is the refresh cadence while the window is visible.
	miniPollInterval = time.Second
	// miniTopModels is how many of today's models the card lists.
	miniTopModels = 5
)

// Settings-store keys for the mini window, beside gui.theme and
// gui.sidebarCollapsed.
const (
	settingMiniEnabled     = "gui.mini.enabled"
	settingMiniOpacity     = "gui.mini.opacity"
	settingMiniPassthrough = "gui.mini.passthrough"
	settingMiniX           = "gui.mini.x"
	settingMiniY           = "gui.mini.y"
)

// miniPrefs is the persisted mini-window preference set.
type miniPrefs struct {
	Enabled     bool
	Opacity     float64 // 0.30–1.00
	Passthrough bool
	// X, Y is the dragged position; HasPos is false until the user drags
	// the window, so the default corner follows the primary display.
	X, Y   int
	HasPos bool
}

// defaultMiniPrefs is the opt-in starting point: off, mostly opaque, mouse
// passthrough on, default corner.
func defaultMiniPrefs() miniPrefs {
	return miniPrefs{Opacity: 0.88, Passthrough: true}
}

// clampMiniOpacity keeps the window readable: below 30% the card is a ghost
// the operator cannot find to turn off.
func clampMiniOpacity(v float64) float64 {
	if v < 0.30 {
		return 0.30
	}
	if v > 1 {
		return 1
	}
	return v
}

// parseMiniPrefs reads the preference set through get (the settings store's
// GetSetting). Anything missing or unreadable falls back to the default for
// that field, so a hand-edited or half-written store cannot wedge the window
// invisible or off-screen.
func parseMiniPrefs(get func(key string) (string, error)) miniPrefs {
	p := defaultMiniPrefs()
	if v, err := get(settingMiniEnabled); err == nil && v == "1" {
		p.Enabled = true
	}
	if v, err := get(settingMiniOpacity); err == nil && v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			p.Opacity = clampMiniOpacity(f)
		}
	}
	if v, err := get(settingMiniPassthrough); err == nil && v == "0" {
		p.Passthrough = false
	}
	xv, xerr := get(settingMiniX)
	yv, yerr := get(settingMiniY)
	if xerr == nil && yerr == nil && xv != "" && yv != "" {
		x, errX := strconv.Atoi(xv)
		y, errY := strconv.Atoi(yv)
		if errX == nil && errY == nil {
			p.X, p.Y, p.HasPos = x, y, true
		}
	}
	return p
}

// miniDefaultPosition is the top-right corner of the primary work area,
// inset by miniMargin.
func miniDefaultPosition(primary mygo.Rectangle) (int, int) {
	x := primary.X + primary.Width - miniWidth - miniMargin
	if x < primary.X {
		x = primary.X
	}
	return x, primary.Y + miniMargin
}

// resolveMiniPosition decides where the window opens: the dragged position
// while its centre still lands on some display's work area, else the
// default corner — a monitor unplugged since the last run must not strand
// the card where nobody can see or reach it.
func resolveMiniPosition(p miniPrefs, workAreas []mygo.Rectangle, primary mygo.Rectangle) (int, int) {
	if p.HasPos {
		cx, cy := p.X+miniWidth/2, p.Y+miniHeight/2
		for _, wa := range workAreas {
			if cx >= wa.X && cx < wa.X+wa.Width && cy >= wa.Y && cy < wa.Y+wa.Height {
				return p.X, p.Y
			}
		}
	}
	return miniDefaultPosition(primary)
}

// topModelsByRequests orders today's per-model rows by call volume for the
// card: requests descending, tokens as the tiebreak, name last so the order
// is stable between polls. Rows without calls or a name are dropped.
func topModelsByRequests(rows []store.UsageRow, n int) []store.UsageRow {
	out := make([]store.UsageRow, 0, len(rows))
	for _, row := range rows {
		if row.Model == "" || row.Requests <= 0 {
			continue
		}
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Requests != out[j].Requests {
			return out[i].Requests > out[j].Requests
		}
		ti := out[i].InputTokens + out[i].OutputTokens
		tj := out[j].InputTokens + out[j].OutputTokens
		if ti != tj {
			return ti > tj
		}
		return out[i].Model < out[j].Model
	})
	if n >= 0 && len(out) > n {
		out = out[:n]
	}
	return out
}

// miniData is one frame of the card. It lives apart from the main window's
// state so the 1s poll never contends with the dashboard's reloads; the poll
// replaces it whole on the mini window's own Update.
type miniData struct {
	Live []gateway.LiveCall
	// Today is the overview's today summary; Top is today's per-model rows
	// already ordered and cut to miniTopModels.
	Today store.UsageSummary
	Top   []store.UsageRow
	// RecentModel names the newest finished call, shown while idle so the
	// card still answers "what ran last". Empty when nothing ever ran.
	RecentModel string
	// Loaded reports whether a fetch has landed at least once; before that
	// the card says it is loading instead of claiming an empty day.
	Loaded bool
}

// miniState is the mini window's runtime: preferences, the window handle
// (nil until first shown, and always nil in headless view tests) and the
// poll's stop channel.
type miniState struct {
	prefs miniPrefs
	data  miniData
	win   *mygo.Window
	// stopPoll closes to end the current poll goroutine; nil when hidden.
	stopPoll chan struct{}
	// lastX/lastY is the position the poll last saw, so a drag is persisted
	// once it settles instead of on every frame of the move.
	lastX, lastY int
	hasLast      bool
	// quitting lets the quit path close the window for real instead of the
	// close handler treating it as "hide and disable".
	quitting bool
}

// persistMini writes the whole preference set to the settings store.
func (s *uiState) persistMini() {
	p := s.mini.prefs
	values := []struct{ key, value string }{
		{settingMiniEnabled, boolSetting(p.Enabled)},
		{settingMiniOpacity, strconv.FormatFloat(p.Opacity, 'f', 2, 64)},
		{settingMiniPassthrough, boolSetting(p.Passthrough)},
	}
	if p.HasPos {
		values = append(values,
			struct{ key, value string }{settingMiniX, strconv.Itoa(p.X)},
			struct{ key, value string }{settingMiniY, strconv.Itoa(p.Y)})
	}
	for _, kv := range values {
		if err := s.app.Store.SetSetting(kv.key, kv.value); err != nil {
			s.flash("无法保存小窗设置: "+err.Error(), true)
			return
		}
	}
}

// boolSetting renders a preference boolean the way the store keeps them.
func boolSetting(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

// setMiniEnabled shows or hides the mini window and remembers the choice.
// It is the one entry point the title bar, the tray, the settings switch
// and the card's own close button all share.
func (s *uiState) setMiniEnabled(on bool) {
	s.mini.prefs.Enabled = on
	s.persistMini()
	s.applyMiniVisibility()
	if s.onMiniEnabledChanged != nil {
		s.onMiniEnabledChanged()
	}
	if s.win != nil {
		// Refresh the title-bar toggle and the settings switch, whichever
		// surface did not make the change.
		s.win.Update(func() {})
	}
}

// toggleMini flips the mini window, for the title bar and the tray.
func (s *uiState) toggleMini() { s.setMiniEnabled(!s.mini.prefs.Enabled) }

// applyMiniVisibility brings the native window in line with the enabled
// preference. The work is posted through the main window's Update so it
// runs after the current frame: creating a window from inside the title
// bar's build pass is not a thing to rely on. Without a main window
// (headless tests) there is no desktop to float over, so it is a no-op.
func (s *uiState) applyMiniVisibility() {
	if s.win == nil {
		return
	}
	s.win.Update(func() {
		if s.mini.prefs.Enabled {
			s.showMini()
		} else {
			s.hideMini()
		}
	})
}

// showMini creates the window on first use and shows it without stealing
// focus from the app the operator is working in.
func (s *uiState) showMini() {
	if s.mini.win == nil || s.mini.win.IsDestroyed() {
		s.mini.win = s.newMiniWindow()
	}
	w := s.mini.win
	w.SetOpacity(s.mini.prefs.Opacity)
	w.SetIgnoreMouseEvents(s.mini.prefs.Passthrough)
	w.ShowInactive()
	s.startMiniPoll()
}

// newMiniWindow builds the frameless transparent card window at the
// resolved position.
func (s *uiState) newMiniWindow() *mygo.Window {
	displays := mygo.Screen.Displays()
	workAreas := make([]mygo.Rectangle, 0, len(displays))
	for _, d := range displays {
		workAreas = append(workAreas, d.WorkArea)
	}
	x, y := resolveMiniPosition(s.mini.prefs, workAreas, mygo.Screen.PrimaryDisplay().WorkArea)
	s.mini.lastX, s.mini.lastY, s.mini.hasLast = x, y, true

	w := mygo.NewWindow(mygo.WindowOptions{
		Title:             "AdaPrune 小窗",
		Width:             miniWidth,
		Height:            miniHeight,
		MinWidth:          miniWidth,
		MinHeight:         miniHeight,
		MaxWidth:          miniWidth,
		MaxHeight:         miniHeight,
		X:                 x,
		Y:                 y,
		Hidden:            true,
		Frameless:         true,
		Transparent:       true,
		AlwaysOnTop:       true,
		SkipTaskbar:       true,
		DisableResize:     true,
		DisableMinimize:   true,
		DisableMaximize:   true,
		DisableFullScreen: true,
		DisableShadow:     true,
		CornerRadius:      14,
		Opacity:           s.mini.prefs.Opacity,
		IgnoreMouseEvents: s.mini.prefs.Passthrough,
		Content:           gui.View(s.miniView),
	})
	w.OnClose(func(e *mygo.CloseEvent) {
		// Alt+F4 on the focused card means "put it away", the same as its
		// close button; only the app's quit path closes it for real.
		if s.mini.quitting {
			return
		}
		e.PreventDefault()
		s.setMiniEnabled(false)
	})
	return w
}

// hideMini stops the poll, remembers where the card sits and hides it. The
// window itself is kept for the next show.
func (s *uiState) hideMini() {
	s.stopMiniPoll()
	if s.mini.win == nil || s.mini.win.IsDestroyed() {
		return
	}
	s.rememberMiniPosition()
	s.mini.win.Hide()
}

// closeMini is the quit path: stop polling, persist the position and close
// the window so nothing outlives the process.
func (s *uiState) closeMini() {
	s.mini.quitting = true
	s.stopMiniPoll()
	if s.mini.win == nil || s.mini.win.IsDestroyed() {
		return
	}
	s.rememberMiniPosition()
	s.mini.win.Close()
}

// rememberMiniPosition persists the window's current position when it moved
// since the poll last saw it. Main thread only.
func (s *uiState) rememberMiniPosition() {
	if s.mini.win == nil || s.mini.win.IsDestroyed() {
		return
	}
	x, y := s.mini.win.Position()
	if s.mini.hasLast && x == s.mini.lastX && y == s.mini.lastY {
		return
	}
	s.mini.lastX, s.mini.lastY, s.mini.hasLast = x, y, true
	s.mini.prefs.X, s.mini.prefs.Y, s.mini.prefs.HasPos = x, y, true
	s.persistMini()
}

// setMiniOpacity applies and persists a new window opacity, live.
func (s *uiState) setMiniOpacity(v float64) {
	s.mini.prefs.Opacity = clampMiniOpacity(v)
	s.persistMini()
	if s.mini.win != nil && !s.mini.win.IsDestroyed() {
		w := s.mini.win
		opacity := s.mini.prefs.Opacity
		w.Update(func() { w.SetOpacity(opacity) })
	}
}

// setMiniPassthrough applies and persists the mouse-passthrough choice,
// live. Turning it off is what makes the card draggable and its corner
// buttons clickable; turning it back on hands the mouse to the app below.
func (s *uiState) setMiniPassthrough(on bool) {
	s.mini.prefs.Passthrough = on
	s.persistMini()
	if s.mini.win != nil && !s.mini.win.IsDestroyed() {
		w := s.mini.win
		w.Update(func() { w.SetIgnoreMouseEvents(on) })
	}
}

// resetMiniPosition returns the card to the primary display's top-right
// corner and forgets the dragged position.
func (s *uiState) resetMiniPosition() {
	s.mini.prefs.HasPos = false
	s.persistMini()
	if s.mini.win == nil || s.mini.win.IsDestroyed() {
		return
	}
	x, y := miniDefaultPosition(mygo.Screen.PrimaryDisplay().WorkArea)
	s.mini.lastX, s.mini.lastY, s.mini.hasLast = x, y, true
	w := s.mini.win
	w.Update(func() { w.SetPosition(x, y) })
}

// startMiniPoll begins the 1s refresh. It runs only while the card is
// visible — including while the main window is hidden in the tray, which is
// the state the card exists for.
func (s *uiState) startMiniPoll() {
	s.stopMiniPoll()
	stop := make(chan struct{})
	s.mini.stopPoll = stop
	go func() {
		s.pollMiniOnce()
		ticker := time.NewTicker(miniPollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				s.pollMiniOnce()
			}
		}
	}()
}

// stopMiniPoll ends the poll goroutine, if any.
func (s *uiState) stopMiniPoll() {
	if s.mini.stopPoll != nil {
		close(s.mini.stopPoll)
		s.mini.stopPoll = nil
	}
}

// pollMiniOnce fetches one frame off the UI thread and applies it through
// the mini window's Update. The position check rides the same tick: a drag
// is persisted within a second of settling, no move event needed.
func (s *uiState) pollMiniOnce() {
	w := s.mini.win
	if w == nil || w.IsDestroyed() {
		return
	}
	data := s.fetchMiniData(s.mini.data)
	w.Update(func() {
		if w.IsDestroyed() {
			return
		}
		s.mini.data = data
		s.rememberMiniPosition()
	})
}

// fetchMiniData assembles one frame. A failed read keeps the previous
// frame's numbers for that part — the card must never blank or crash
// because one aggregation hiccuped — while the in-flight list, a pure
// memory read, always refreshes.
func (s *uiState) fetchMiniData(prev miniData) miniData {
	ctx := context.Background()
	out := prev
	if s.app.Relay != nil {
		out.Live = s.app.Relay.LiveCalls()
	}
	if overview, err := s.app.Admin.Overview(ctx); err == nil {
		out.Today = overview.Today
		out.Loaded = true
	}
	today := time.Now().Format("2006-01-02")
	if usage, err := s.app.Admin.Usage(ctx, admin.UsageQuery{
		From: today, To: today, GroupBy: store.GroupByModel,
	}); err == nil {
		out.Top = topModelsByRequests(usage.Rows, miniTopModels)
		out.Loaded = true
	}
	if len(out.Live) == 0 {
		if recent, err := s.app.Admin.RecentRequests(ctx, 1); err == nil {
			out.RecentModel = ""
			if len(recent) > 0 {
				out.RecentModel = recent[0].Model
			}
		}
	}
	return out
}

// miniView draws the card. The palette is always the dark one, whatever the
// main window uses: a dark translucent card stays readable over both light
// and dark desktops, and the root background is cleared so the transparent
// window shows the desktop around the card's rounded corners instead of a
// theme-coloured rectangle.
func (s *uiState) miniView(c *gui.Context) {
	t := appTheme(true)
	c.SetTheme(t)
	c.Root().Background(gui.Transparent)

	gui.Column(c).Fill().Radius(14).Clip().
		Background(t.Surface.Alpha(0.94)).Border(1, t.Text.Alpha(0.14)).
		Padding(12, 14).Gap(6).Children(func() {
		s.miniHeader(c, t)
		s.miniLiveBlock(c, t)
		miniDivider(c, t)
		s.miniTodayBlock(c, t)
		miniDivider(c, t)
		s.miniTopBlock(c, t)
		gui.Spacer(c)
		s.miniFooter(c, t)
	})
}

// miniDivider is the card's hairline between blocks.
func miniDivider(c *gui.Context, t *gui.Theme) {
	gui.Box(c).FillWidth().Height(1).Background(t.Text.Alpha(0.10))
}

// miniHeader is the card's title strip and its drag handle. While mouse
// passthrough is on it only reports that state; with passthrough off it
// carries the lock (restore passthrough) and close buttons, the card's only
// clickable controls.
func (s *uiState) miniHeader(c *gui.Context, t *gui.Theme) {
	header := gui.Row(c).Height(24).FillWidth().Gap(6).AlignItems(gui.Center)
	if !s.mini.prefs.Passthrough {
		header = header.DragWindow().Cursor(gui.CursorPointer)
	}
	header.Children(func() {
		dot := t.Success
		if len(s.mini.data.Live) > 0 {
			dot = t.Accent
		}
		gui.Box(c).Size(7, 7).Radius(4).Background(dot)
		gui.Text(c, "AdaPrune").FontSize(fsBody).Bold().TextColor(t.Text)
		gui.Text(c, "小窗").FontSize(fsLabel).TextColor(t.TextMuted)
		gui.Spacer(c)
		if s.mini.prefs.Passthrough {
			gui.Text(c, "鼠标穿透").FontSize(fsMicro).TextColor(t.TextMuted).
				Tooltip("点击会穿过小窗落到下面的窗口；从主窗标题栏、托盘或设置里控制小窗")
			return
		}
		gui.Text(c, "可拖动").FontSize(fsMicro).TextColor(t.TextMuted)
		lock := components.IconButton(c, iconLock(), "恢复鼠标穿透", components.IconButtonCompact)
		if lock.Clicked() {
			s.setMiniPassthrough(true)
		}
		closeBtn := components.IconButton(c, iconClose(), "关闭小窗", components.IconButtonCompact)
		if closeBtn.Clicked() {
			s.setMiniEnabled(false)
		}
	})
}

// miniLiveBlock is the "正在调用" section: up to two in-flight calls with
// their elapsed time, a count of the rest, or the idle state with the most
// recent finished model. Its height is fixed so the card never shifts.
func (s *uiState) miniLiveBlock(c *gui.Context, t *gui.Theme) {
	data := s.mini.data
	gui.Column(c).FillWidth().Gap(4).Children(func() {
		gui.Row(c).FillWidth().Gap(6).AlignItems(gui.Center).Children(func() {
			gui.Text(c, "正在调用").FontSize(fsLabel).Bold().TextColor(t.Text)
			if len(data.Live) > 0 {
				gui.Text(c, fmt.Sprintf("%d 个", len(data.Live))).FontSize(fsMicro).
					Font(monoFamily).TextColor(t.Accent)
			}
		})
		gui.Column(c).FillWidth().Height(44).Gap(4).Children(func() {
			if len(data.Live) == 0 {
				gui.Row(c).FillWidth().Height(20).Gap(6).AlignItems(gui.Center).Children(func() {
					gui.Text(c, "空闲").FontSize(fsBody).TextColor(t.TextMuted)
					if data.RecentModel != "" {
						gui.Text(c, "最近 "+data.RecentModel).FontSize(fsLabel).
							TextColor(t.TextMuted).SingleLine().Grow(1).
							Tooltip(data.RecentModel)
					} else if data.Loaded {
						gui.Text(c, "尚无调用记录").FontSize(fsLabel).TextColor(t.TextMuted)
					}
				})
				return
			}
			shown := data.Live
			if len(shown) > 2 {
				shown = shown[:2]
			}
			for _, call := range shown {
				s.miniLiveRow(c, t, call)
			}
			if rest := len(data.Live) - len(shown); rest > 0 {
				gui.Text(c, fmt.Sprintf("还有 %d 个调用中", rest)).FontSize(fsMicro).
					TextColor(t.TextMuted)
			}
		})
	})
}

// miniLiveRow is one in-flight call: model, provider, stream flag and how
// long it has been running.
func (s *uiState) miniLiveRow(c *gui.Context, t *gui.Theme, call gateway.LiveCall) {
	elapsed := fmtUptime(int64(time.Since(call.StartedAt).Seconds()))
	if call.Stream {
		elapsed = "流式 " + elapsed
	}
	gui.Row(c).FillWidth().Height(20).Gap(6).AlignItems(gui.Center).Children(func() {
		gui.Box(c).Size(6, 6).Radius(3).Background(t.Accent)
		gui.Text(c, call.Model).FontSize(fsBody).TextColor(t.Text).
			SingleLine().Grow(1).Tooltip(call.Model)
		gui.Text(c, call.Provider).FontSize(fsMicro).TextColor(t.TextMuted).
			SingleLine().Width(78).TextAlign(gui.End).Tooltip(call.Provider)
		gui.Text(c, elapsed).FontSize(fsMicro).Font(monoFamily).
			TextColor(t.TextMuted).Width(54).TextAlign(gui.End)
	})
}

// miniTodayBlock is today's headline numbers in four columns.
func (s *uiState) miniTodayBlock(c *gui.Context, t *gui.Theme) {
	today := s.mini.data.Today
	stats := []struct{ label, value string }{
		{"今日请求", fmtInt(today.Requests)},
		{"成功率", percent(today.SuccessRate)},
		{"Token", fmtTokens(today.InputTokens + today.OutputTokens)},
		{"费用", "$" + fmtMoney(today.Cost)},
	}
	gui.Row(c).FillWidth().Gap(8).Children(func() {
		for _, stat := range stats {
			gui.Column(c).Grow(1).Gap(2).Children(func() {
				gui.Text(c, stat.label).FontSize(fsMicro).TextColor(t.TextMuted).SingleLine()
				gui.Text(c, stat.value).FontSize(15).Bold().Font(monoFamily).
					TextColor(t.Text).SingleLine()
			})
		}
	})
}

// miniTopBlock lists today's most-called models with their call counts and
// token volume, or the empty state before the day's first call.
func (s *uiState) miniTopBlock(c *gui.Context, t *gui.Theme) {
	data := s.mini.data
	gui.Column(c).FillWidth().Gap(4).Children(func() {
		gui.Text(c, "今日模型调用量").FontSize(fsLabel).Bold().TextColor(t.Text)
		if len(data.Top) == 0 {
			text := "今日暂无调用"
			if !data.Loaded {
				text = "正在加载…"
			}
			gui.Text(c, text).FontSize(fsLabel).TextColor(t.TextMuted)
			return
		}
		for i, row := range data.Top {
			gui.Row(c).FillWidth().Height(18).Gap(6).AlignItems(gui.Center).Children(func() {
				gui.Text(c, strconv.Itoa(i+1)).FontSize(fsMicro).Font(monoFamily).
					TextColor(t.TextMuted).Width(14)
				gui.Text(c, row.Model).FontSize(fsLabel).TextColor(t.Text).
					SingleLine().Grow(1).Tooltip(row.Model)
				gui.Text(c, fmtTokens(row.InputTokens+row.OutputTokens)).
					FontSize(fsMicro).Font(monoFamily).TextColor(t.TextMuted).
					Width(54).TextAlign(gui.End)
				gui.Text(c, fmtInt(row.Requests)+" 次").FontSize(fsLabel).
					Font(monoFamily).TextColor(t.Text).Width(56).TextAlign(gui.End)
			})
		}
	})
}

// miniFooter anchors the card's bottom edge with the gateway address, so a
// short model list does not leave the card looking half-empty and the
// operator can read the endpoint off the desktop.
func (s *uiState) miniFooter(c *gui.Context, t *gui.Theme) {
	gui.Row(c).FillWidth().Gap(6).AlignItems(gui.Center).Children(func() {
		gui.Box(c).Size(6, 6).Radius(3).Background(t.Success)
		gui.Text(c, "网关运行中").FontSize(fsMicro).TextColor(t.TextMuted)
		if s.boundPort != 0 || s.overview.Port != 0 {
			gui.Text(c, s.endpointHostPort()).FontSize(fsMicro).Font(monoFamily).
				TextColor(t.TextMuted).SingleLine()
		}
		gui.Spacer(c)
		gui.Text(c, "每秒刷新").FontSize(fsMicro).TextColor(t.TextMuted)
	})
}

// miniSettingsFields is the settings page's 小窗 section. Every control
// applies immediately — the card is right there on the desktop to judge —
// so none of it joins the page's save/dirty flow.
func (s *uiState) miniSettingsFields(c *gui.Context) {
	gui.Grid(c).FillWidth().Columns(2).Gap(spM).Children(func() {
		enabled := s.mini.prefs.Enabled
		gui.Column(c).FillWidth().Gap(spXS).Children(func() {
			fieldLabel(c, "启用小窗", "在桌面悬浮展示正在调用的模型与今日调用量")
			components.Switch(c, &enabled, "启用桌面小窗")
			if enabled != s.mini.prefs.Enabled {
				s.setMiniEnabled(enabled)
			}
			gui.Text(c, "默认关闭；开启后重启自动恢复，主窗隐藏到托盘时小窗照常工作").
				FontSize(fsMicro).TextColor(c.Theme().TextMuted).LineHeight(1.4)
		})

		passthrough := s.mini.prefs.Passthrough
		gui.Column(c).FillWidth().Gap(spXS).Children(func() {
			fieldLabel(c, "鼠标穿透", "开启后点击穿过小窗落到下面的窗口，小窗自身不可交互")
			components.Switch(c, &passthrough, "鼠标穿透")
			if passthrough != s.mini.prefs.Passthrough {
				s.setMiniPassthrough(passthrough)
			}
			gui.Text(c, "关闭后可拖动小窗标题栏移动位置，右上角出现锁定与关闭按钮").
				FontSize(fsMicro).TextColor(c.Theme().TextMuted).LineHeight(1.4)
		})

		pct := s.mini.prefs.Opacity * 100
		gui.Column(c).FillWidth().Gap(spXS).Children(func() {
			fieldLabel(c, "透明度", "整窗不透明度，30%–100%")
			gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
				slider := components.Slider(c, &pct, 30, 100, components.SliderOptions{Step: 1})
				slider.Label("小窗透明度").Grow(1)
				if slider.Changed() {
					s.setMiniOpacity(pct / 100)
				}
				gui.Text(c, fmt.Sprintf("%.0f%%", s.mini.prefs.Opacity*100)).
					FontSize(fsLabel).Font(monoFamily).Width(40).TextAlign(gui.End)
			})
			gui.Text(c, "拖动立即生效；默认 88%").FontSize(fsMicro).
				TextColor(c.Theme().TextMuted)
		})

		gui.Column(c).FillWidth().Gap(spXS).Children(func() {
			fieldLabel(c, "位置", "拖动后的位置会被记住，重启恢复")
			if secondaryButton(c, "重置位置").Clicked() {
				s.resetMiniPosition()
			}
			gui.Text(c, "回到主屏右上角；保存的位置落在所有显示器之外时也会自动回退").
				FontSize(fsMicro).TextColor(c.Theme().TextMuted).LineHeight(1.4)
		})
	})
	s.fieldBanner(c, "小窗设置立即生效，无需点保存。")
}
