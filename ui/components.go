package ui

import (
	"fmt"
	gui "github.com/egoist/mygo/ui"
	"github.com/learningdog1/ada_prune/internal/gateway"
	"strings"
	"sync"
)

// Spacing scale, in DIPs. The last step covers the page gutters.
const (
	spXS  float32 = 4
	spS   float32 = 8
	spM   float32 = 12
	spL   float32 = 16
	spXL  float32 = 24
	spXXL float32 = 32
)

// card is the base surface: a rounded panel with a hairline border.
func card(c *gui.Context, fn func()) {
	t := c.Theme()
	gui.Column(c).FillWidth().Padding(spL).Gap(spM).Radius(12).
		Background(t.Surface).Border(1, t.Border).Children(fn)
}

// panel is a card with a title and a divider.
func panel(c *gui.Context, title string, fn func()) {
	card(c, func() {
		gui.Text(c, title).FontSize(fsCard).Bold()
		gui.Divider(c)
		fn()
	})
}

// pill is a small status chip. It returns the chip so a caller can attach a
// tooltip or an accessible label to it.
func pill(c *gui.Context, text string, fg, bg gui.Color) gui.Element {
	return gui.Row(c).Padding(3, 7).Radius(5).Background(bg).AlignItems(gui.Center).Children(func() {
		gui.Text(c, text).FontSize(fsLabel).TextColor(fg).SingleLine()
	})
}

// infoIcon is the circled "i" that carries a field's description as a tooltip.
// It is parsed once: the SVG is part of the program, not input.
var infoIcon = sync.OnceValue(func() *gui.SVG {
	return gui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><circle cx="8" cy="8" r="6.5" fill="none" stroke="currentColor" stroke-width="1.3"/><path d="M8 7.2v3.8" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/><circle cx="8" cy="4.7" r="1" fill="currentColor"/></svg>`))
})

// hintIcon marks a description: the icon stays inline with the label, the text
// shows as a tooltip on hover or focus. The label names it for readers and tests.
func hintIcon(c *gui.Context, name, hint string) {
	gui.Icon(c, infoIcon()).FontSize(11).TextColor(c.Theme().TextMuted).
		Label(name + "说明").Tooltip(hint)
}

// statusPill colors a boolean state. On a selected table row the chip turns
// white so it stays readable on the accent fill.
func statusPill(c *gui.Context, enabled bool, onText, offText string, selected bool) {
	t := c.Theme()
	tone, text := t.TextMuted, offText
	if enabled {
		tone, text = t.Success, onText
	}
	fg, bg := pillTone(c, selected, tone)
	pill(c, text, fg, bg)
}

// routableReasonLabel translates the service's English routability reasons into
// the interface language. The mapping stays in the view layer: the service and
// the API contract keep the stable English strings clients match on.
func routableReasonLabel(reason string) string {
	switch reason {
	case "provider is disabled":
		return "供应商已停用"
	case "provider has no active credential":
		return "供应商无可用凭据"
	case "model is disabled":
		return "模型已停用"
	case "provider is missing":
		return "供应商已被删除"
	}
	return reason
}

// routablePill shows whether a model or provider can serve right now. A reason
// travels with the pill as a tooltip, because the pill truncates long text.
func routablePill(c *gui.Context, routable bool, reason string, selected bool) {
	t := c.Theme()
	tone, text := t.Warning, "不可路由"
	if routable {
		tone, text = t.Success, "可路由"
	} else if reason != "" {
		reason = routableReasonLabel(reason)
		text += " · " + reason
	}
	fg, bg := pillTone(c, selected, tone)
	chip := pill(c, text, fg, bg)
	if !routable && reason != "" {
		chip.Tooltip(text)
	}
}

// accessModePill shows the provider's access classification: reverse proxies
// get the accent tone, plain APIs a neutral one.
func accessModePill(c *gui.Context, mode gateway.AccessMode, selected bool) {
	t := c.Theme()
	tone := t.TextMuted
	if mode == gateway.AccessReverseProxy {
		tone = t.Accent
	}
	fg, bg := pillTone(c, selected, tone)
	pill(c, accessModeLabel(mode), fg, bg)
}

// pillTone colors a status chip: its semantic tone on normal surfaces, white
// on the accent-filled selected row.
func pillTone(c *gui.Context, selected bool, tone gui.Color) (fg, bg gui.Color) {
	t := c.Theme()
	if selected {
		return t.AccentText, t.AccentText.Alpha(0.18)
	}
	return tone, tone.Alpha(0.14)
}

// rowColors returns the primary and secondary text colors of a table row. The
// selected row is filled with the accent color, so both turn to AccentText to
// stay readable; explicit Text/TextMuted overrides would not.
func rowColors(c *gui.Context, selected bool) (primary, secondary gui.Color) {
	t := c.Theme()
	if selected {
		return t.AccentText, t.AccentText
	}
	return t.Text, t.TextMuted
}

// rowActions is the compact dropdown trigger of a table's action column. The
// menu is drawn as a window overlay, so it never changes the row's height.
func rowActions(c *gui.Context, build func(m *gui.Menu)) {
	gui.PopoverMenuButton(c, "更多", build).FontSize(fsBody).Padding(2, 8)
}

// buttonIcon sizes the leading glyph of a button: one step above its label.
// The icon inherits the button's text color, so it follows hover and primary.
func buttonIcon(c *gui.Context, svg *gui.SVG) {
	gui.Icon(c, svg).FontSize(13)
}

// iconButton is a button whose label leads with an icon. The empty label plus
// children keeps the theme's button look and adds the glyph; Clicked works as
// on any button.
func iconButton(c *gui.Context, svg *gui.SVG, label string) gui.Element {
	return gui.Button(c, "").Children(func() {
		buttonIcon(c, svg)
		gui.Text(c, label).SingleLine()
	})
}

// primaryIconButton is the accent-colored counterpart of iconButton.
func primaryIconButton(c *gui.Context, svg *gui.SVG, label string) gui.Element {
	return gui.PrimaryButton(c, "").Children(func() {
		buttonIcon(c, svg)
		gui.Text(c, label).SingleLine()
	})
}

// dangerIconButton is the destructive counterpart of iconButton: a danger-tinted
// button for the one action that names what it removes.
func dangerIconButton(c *gui.Context, svg *gui.SVG, label string) gui.Element {
	t := c.Theme()
	b := gui.Button(c, "").TextColor(t.Danger).Children(func() {
		buttonIcon(c, svg)
		gui.Text(c, label).SingleLine()
	})
	return b
}

// legendDot labels one series of a chart: a tone swatch plus its name.
func legendDot(c *gui.Context, tone gui.Color, label string) {
	t := c.Theme()
	gui.Row(c).Gap(spXS).AlignItems(gui.Center).Children(func() {
		gui.Box(c).Size(8, 8).Radius(2).Background(tone.Alpha(0.7))
		gui.Text(c, label).FontSize(fsLabel).TextColor(t.TextMuted)
	})
}

// kpiCell is one reading of the dashboard's instrument strip. Unit renders one
// step smaller after the numeral (M, %, $); Delta is the compare line under the
// value, colored good (success), bad (danger) or neutral when there is no
// verdict to give; Hint carries the口径.
type kpiCell struct {
	Label        string
	Value        string
	Unit         string
	Delta        string
	DeltaGood    bool
	DeltaNeutral bool
	Hint         string
}

// kpiStrip is the single-band replacement for a row of equal stat cards: one
// surface, five readings, hairline separators. The numbers carry the weight
// (monospaced so digits align); the labels and units stay small and quiet.
// Wide windows lay the readings side by side; narrow ones wrap them, three
// then two, so a 768 window reads the same instrument without a scrollbar.
func kpiStrip(c *gui.Context, cells []kpiCell) {
	t := c.Theme()
	wide := true
	if w, _ := c.Size(); w < 1000 {
		wide = false
	}
	if wide {
		row := gui.Row(c).FillWidth().Radius(12).Border(1, t.Border).
			Background(t.Surface).AlignItems(gui.Stretch)
		row.Children(func() {
			for i, cell := range cells {
				if i > 0 {
					gui.Box(c).Width(1).Height(76).Background(t.Border)
				}
				kpiCellView(c, cell)
			}
		})
		return
	}
	// Narrow: the same five readings wrapped on a grid, hairlines only inside
	// each reading (the grid gaps carry the separation).
	gui.Column(c).FillWidth().Radius(12).Border(1, t.Border).
		Background(t.Surface).Children(func() {
		for start := 0; start < len(cells); start += 3 {
			end := start + 3
			if end > len(cells) {
				end = len(cells)
			}
			if start > 0 {
				gui.Divider(c)
			}
			gui.Row(c).FillWidth().AlignItems(gui.Stretch).Children(func() {
				for i := start; i < end; i++ {
					if i > start {
						gui.Box(c).Width(1).Background(t.Border)
					}
					kpiCellView(c, cells[i])
				}
			})
		}
	})
}

// kpiCellView draws one reading: quiet label, the number, then its compare line.
func kpiCellView(c *gui.Context, cell kpiCell) {
	t := c.Theme()
	gui.Column(c).Grow(1).Padding(spL).Gap(2).Children(func() {
		gui.Text(c, cell.Label).FontSize(fsLabel).TextColor(t.TextMuted).LetterSpacing(0.4).SingleLine()
		gui.Row(c).Gap(3).AlignItems(gui.Baseline).Children(func() {
			gui.Text(c, cell.Value).FontSize(fsKPI).Bold().Font(monoFamily).SingleLine()
			if cell.Unit != "" {
				gui.Text(c, cell.Unit).FontSize(fsBody).TextColor(t.TextMuted)
			}
		})
		if cell.Delta != "" {
			// A compare line is a verdict: good reads success, bad reads
			// danger, no-verdict reads muted — matching the design's ↗/↓
			// language without coloring absence as failure.
			tone := t.Danger
			if cell.DeltaNeutral {
				tone = t.TextMuted
			} else if cell.DeltaGood {
				tone = t.Success
			}
			gui.Row(c).Gap(3).AlignItems(gui.Center).Children(func() {
				gui.Text(c, cell.Delta).FontSize(fsLabel).TextColor(tone)
				if cell.Hint != "" {
					gui.Text(c, cell.Hint).FontSize(fsLabel).TextColor(t.TextMuted).SingleLine()
				}
			})
			return
		}
		if cell.Hint != "" {
			gui.Text(c, cell.Hint).FontSize(fsLabel).TextColor(t.TextMuted).SingleLine()
		}
	})
}

// meter is a hairline water-level bar: one reading of how much of a pool is in
// use (凭据 2/2, 额度 12.4M/25M). A full or overfull bar turns warning; an
// unknown capacity (total <= 0) draws nothing. width is the track's DIPs.
func meter(c *gui.Context, used, total, width float64) {
	if total <= 0 || width <= 0 {
		return
	}
	t := c.Theme()
	ratio := used / total
	fill := t.Accent
	if ratio >= 1 {
		fill = t.Warning
	}
	gui.Box(c).Width(float32(width)).Height(4).Radius(2).Background(t.Border).Children(func() {
		w := ratio
		if w > 1 {
			w = 1
		}
		if w <= 0 {
			return
		}
		gui.Box(c).Width(float32(w * width)).Height(4).Radius(2).Background(fill)
	})
}

// meterRow is a labelled meter cell used in list rows: caption + bar.
func meterRow(c *gui.Context, caption string, used, total int64) {
	gui.Column(c).Width(96).Gap(3).Children(func() {
		gui.Text(c, caption).FontSize(fsLabel).TextColor(c.Theme().TextMuted).SingleLine()
		meter(c, float64(used), float64(total), 96)
	})
}

// avatarBadge is the provider's initials chip: a two-letter mark derived from
// the kind, so Command Code reads CC and OpenAI reads OA at a glance.
func avatarBadge(c *gui.Context, kind string) {
	t := c.Theme()
	gui.Box(c).Size(28, 28).Radius(7).Center().
		Background(t.Accent.Alpha(0.12)).Children(func() {
		gui.Text(c, kindInitials(kind)).FontSize(fsLabel).Bold().TextColor(t.Accent)
	})
}

// kindInitials derives the two-letter mark of an adapter kind: the first
// letter of the first two segments (openai_compatible → OA), falling back to
// the first two runes upper-cased.
func kindInitials(kind string) string {
	parts := strings.FieldsFunc(kind, func(r rune) bool {
		return r == '_' || r == '-' || r == '.' || r == ' '
	})
	var b strings.Builder
	for _, p := range parts {
		if p == "" {
			continue
		}
		b.WriteString(strings.ToUpper(p[:1]))
		if b.Len() >= 2 {
			break
		}
	}
	if b.Len() < 2 {
		for _, r := range strings.ToUpper(kind) {
			if r >= 'A' && r <= 'Z' {
				b.WriteRune(r)
				if b.Len() >= 2 {
					break
				}
			}
		}
	}
	return b.String()
}

// capChip is one adapter capability as a two-state chip: check icon on the
// supported tone, x icon muted when the adapter does not have it.
func capChip(c *gui.Context, on bool, label string) {
	t := c.Theme()
	tone := t.TextMuted
	if on {
		tone = t.Success
	}
	gui.Row(c).Padding(4, 8).Radius(5).Gap(5).AlignItems(gui.Center).
		Background(tone.Alpha(0.10)).Children(func() {
		if on {
			gui.Icon(c, iconCheck()).FontSize(11).TextColor(tone)
		} else {
			gui.Icon(c, iconClose()).FontSize(11).TextColor(t.TextMuted)
		}
		gui.Text(c, label).FontSize(fsLabel).TextColor(tone)
	})
}

// infoChip is an informational chip in the info tone (流式, SSE).
func infoChip(c *gui.Context, label string) {
	t := c.Theme()
	tone := infoTone(t)
	pill(c, label, tone, tone.Alpha(0.12))
}

// facetChip is one selectable facet of a filter row (模型页的能力、用量页的
// 维度): the active one tints accent, the rest stay quiet. Reports whether it
// was chosen this frame.
func facetChip(c *gui.Context, label string, active bool) bool {
	t := c.Theme()
	chip := gui.Row(c).Padding(3, 9).Radius(5).AlignItems(gui.Center).
		Cursor(gui.CursorPointer)
	if active {
		chip.Background(t.Accent.Alpha(0.12))
	} else {
		chip.Background(t.TextMuted.Alpha(0.06))
	}
	tone := t.TextMuted
	if active {
		tone = t.Accent
	}
	chip.Children(func() {
		gui.Text(c, label).FontSize(fsLabel).TextColor(tone)
	})
	return chip.Clicked()
}

// statTile is one headline number.
func statTile(c *gui.Context, label, value, hint string, tone gui.Color) {
	t := c.Theme()
	card(c, func() {
		gui.Row(c).Gap(spS).AlignItems(gui.Center).Children(func() {
			gui.Box(c).Size(8, 8).Radius(4).Background(tone)
			gui.Text(c, label).FontSize(fsBody).TextColor(t.TextMuted).SingleLine()
		})
		gui.Text(c, value).FontSize(22).Bold().SingleLine()
		if hint != "" {
			gui.Text(c, hint).FontSize(fsLabel).TextColor(t.TextMuted).SingleLine()
		}
	})
}

// errorLine renders the page's load error, if any.
func (s *uiState) errorLine(c *gui.Context) {
	if s.pageErr == "" {
		return
	}
	t := c.Theme()
	gui.Row(c).FillWidth().Padding(8, 12).Radius(8).Gap(spS).AlignItems(gui.Center).
		Background(t.Danger.Alpha(0.1)).Children(func() {
		gui.Text(c, "加载失败: "+s.pageErr).FontSize(fsBody).TextColor(t.Danger)
	})
}

// toastViewport drains the state's pending toasts into the window's toast
// stack, then builds the stack: pinned to the top-right corner under the title
// bar, where the design's 反馈浮层 reads. Feedback lives here instead of the
// page header, so no page ever reserves room for it.
func (s *uiState) toastViewport(c *gui.Context) {
	for _, toast := range s.toastQueue {
		c.AddToast(toast)
	}
	s.toastQueue = s.toastQueue[:0]

	gui.ToastViewportBase(c, func(viewport gui.Element, toasts []gui.Toast) {
		t := c.Theme()
		// The overlay column holds its children at the bottom by default;
		// the design pins the stack to the top-right, clear of the title bar.
		viewport.Justify(gui.Start).AlignItems(gui.End).Padding(52, 16).Gap(spS)
		for _, toast := range toasts {
			parts := gui.ToastBase(c, toast)
			tone, kind := t.Success, "成功"
			if toast.Type == "error" {
				tone, kind = t.Danger, "失败"
			}
			parts.Root.Row().Gap(spS).AlignItems(gui.Center).Padding(10, spM).
				Radius(10).Background(t.Surface).Border(1, tone)
			parts.Root.Children(func() {
				kindIcon := iconCheck()
				if toast.Type == "error" {
					kindIcon = iconWarning()
				}
				gui.Icon(c, kindIcon).FontSize(13).TextColor(tone).Label(kind)
				gui.Column(c).Gap(1).Children(func() {
					gui.Text(c, toast.Title).FontSize(fsBody).TextColor(t.Text)
					if toast.Description != "" {
						gui.Text(c, toast.Description).FontSize(fsLabel).
							TextColor(t.TextMuted)
					}
				})
				close := parts.CloseButton()
				close.Label("关闭提示").Children(func() {
					gui.Icon(c, iconClose()).FontSize(13).TextColor(t.TextMuted)
				})
			})
		}
	})
}

// emptyState tells the user what to do next, not just that there is nothing.
func emptyState(c *gui.Context, message, hint string) {
	t := c.Theme()
	gui.Column(c).Padding(spL, 0).Gap(spXS).Children(func() {
		gui.Text(c, message).FontSize(12).TextColor(t.TextMuted)
		if hint != "" {
			gui.Text(c, hint).FontSize(fsBody).TextColor(t.TextMuted)
		}
	})
}

// emptyStateAction is an empty state whose next step is a real button, so the
// direction the text gives is one click away instead of across the window.
func emptyStateAction(c *gui.Context, message, hint string, actions func()) {
	emptyState(c, message, hint)
	if actions != nil {
		gui.Row(c).Gap(spS).Padding(spXS, 0).Children(actions)
	}
}

// dashedAction is the trailing "add one more" tile: a dashed hairline box whose
// whole face is the action. The text is the accessible name; the plus glyph
// stays unlabeled beside it.
func dashedAction(c *gui.Context, label, sub string, fn func()) {
	t := c.Theme()
	tile := gui.Column(c).FillWidth().Height(96).Center().Gap(3).
		Radius(12).Border(1, t.Border).Cursor(gui.CursorPointer)
	tile.Children(func() {
		gui.Icon(c, iconPlus()).FontSize(15).TextColor(t.Accent)
		gui.Text(c, label).FontSize(fsBody).TextColor(t.Accent)
		if sub != "" {
			gui.Text(c, sub).FontSize(fsLabel).TextColor(t.TextMuted)
		}
	})
	if tile.Clicked() {
		fn()
	}
}

// pager is a pagination strip: first and prev, the page indicator, next and
// last. The buttons disable at the bounds; onMove receives the 1-based target
// page. Trailing (optional) builds what sits on the right — a per-page chooser,
// a total — after the spacer.
func pager(c *gui.Context, page, pages int, hint string, trailing func(), onMove func(int)) {
	t := c.Theme()
	move := func(label string, target int, disabled bool) {
		b := gui.Button(c, label).FontSize(fsBody).Padding(2, 10)
		if disabled {
			b.Disabled(true)
		}
		if b.Clicked() {
			onMove(target)
		}
	}
	gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
		move("首页", 1, page <= 1)
		move("上一页", page-1, page <= 1)
		gui.Text(c, fmt.Sprintf("第 %d / %d 页", page, pages)).
			FontSize(fsBody).TextColor(t.TextMuted).Font(monoFamily).SingleLine()
		move("下一页", page+1, page >= pages)
		move("末页", pages, page >= pages)
		gui.Spacer(c)
		if trailing != nil {
			trailing()
		}
		if hint != "" {
			gui.Text(c, hint).FontSize(fsLabel).TextColor(t.TextMuted).SingleLine()
		}
	})
}

// sectionTitle labels a group inside a page.
func sectionTitle(c *gui.Context, title string) {
	gui.Text(c, title).FontSize(fsCard).Bold()
}

// fmtInt renders an integer with thousands separators.

// fmtMoney renders a cost with enough precision for small amounts.

// fmtDuration renders a millisecond duration compactly.

// fmtTokens renders a token count compactly.

// statusColor maps an HTTP status onto a theme color.
func statusColor(c *gui.Context, status int64) gui.Color {
	t := c.Theme()
	switch {
	case status >= 500:
		return t.Danger
	case status >= 400:
		return t.Warning
	case status >= 200 && status < 300:
		return t.Success
	default:
		return t.TextMuted
	}
}

// statusPillCode renders an HTTP status as its colored chip, the way the log
// table and the dashboard's recent rows read at a glance.
func statusPillCode(c *gui.Context, status int64, selected bool) {
	tone := statusColor(c, status)
	fg, bg := pillTone(c, selected, tone)
	pill(c, fmt.Sprintf("%d", status), fg, bg)
}

// mask renders a secret the way the store does, for display only.
