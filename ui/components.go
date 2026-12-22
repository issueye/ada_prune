package ui

import (
	"fmt"
	"strings"
	"sync"

	gui "github.com/egoist/mygo/ui"
	"github.com/learningdog1/ada_prune/internal/gateway"
	components "github.com/oneo-me/onevra/source/components"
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

// The console's geometry. Every surface in the app draws from these three
// numbers, so a card in the log page and a card in settings share one edge.
const (
	// cardRadius is the corner of a surface: panels, the workspace card, the
	// modal sheet. Controls take the theme's smaller Radius.
	cardRadius float32 = 8
	// cardPadding is the inset of a panel's body.
	cardPadding float32 = spL
	// rowPaddingV is the vertical inset of a full-bleed list row, which is
	// what keeps a dense table and a settings list at the same rhythm.
	rowPaddingV float32 = 9
)

// ---- surfaces ----

// card is a framed surface with its own padding: a white panel on the canvas,
// separated from what is behind it by one hairline rule and an 8px corner. No
// shadow — depth in this console is a rule, not a blur.
func card(c *gui.Context, fn func()) {
	t := c.Theme()
	gui.Column(c).FillWidth().Padding(cardPadding).Gap(spM).Radius(cardRadius).
		Background(t.Surface).Border(1, t.Border).Clip().Children(fn)
}

// surface is card's padding-free sibling, for a panel that draws its own
// full-bleed header, rows and footer: the border and the corner are the
// container's, the rhythm inside is the caller's.
func surface(c *gui.Context, fn func()) {
	t := c.Theme()
	gui.Column(c).FillWidth().Radius(cardRadius).Background(t.Surface).
		Border(1, t.Border).Clip().Children(fn)
}

// surfaceWidth is surface at a fixed width, for a panel that stands beside the
// page's main column rather than filling it (a detail rail).
func surfaceWidth(c *gui.Context, width float32, fn func()) {
	t := c.Theme()
	gui.Column(c).Width(width).FillHeight().Radius(cardRadius).
		Background(t.Surface).Border(1, t.Border).Clip().Children(fn)
}

// surfaceFill is surface stretched to the height its parent gives it, for a
// pane whose size comes from a split rather than from its content (the chat
// picker).
func surfaceFill(c *gui.Context, fn func()) {
	t := c.Theme()
	gui.Column(c).FillWidth().FillHeight().Radius(cardRadius).
		Background(t.Surface).Border(1, t.Border).Clip().Children(fn)
}

// panelBody is the padded region under a full-bleed header.
func panelBody(c *gui.Context, fn func()) {
	gui.Column(c).FillWidth().Padding(cardPadding).Gap(spM).Children(fn)
}

// panelHeader is the band across the top of a surface: the title (and an
// optional caption) on the left, the surface's own actions on the right, and
// a hairline under both so the body starts on a clean edge.
func panelHeader(c *gui.Context, title, caption string, actions func()) {
	t := c.Theme()
	gui.Row(c).FillWidth().Padding(11, cardPadding).Gap(spS).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border).
		AlignItems(gui.Center).Children(func() {
		if title != "" {
			gui.Text(c, title).FontSize(fsCard).Bold().SingleLine()
		}
		if caption != "" {
			gui.Text(c, caption).FontSize(fsLabel).TextColor(t.TextMuted).SingleLine()
		}
		gui.Spacer(c)
		if actions != nil {
			gui.Row(c).Gap(spS).AlignItems(gui.Center).Children(actions)
		}
	})
}

// panelFooter is the band across the bottom of a surface: supporting text on
// the left, the surface's trailing actions on the right.
func panelFooter(c *gui.Context, text string, actions func()) {
	t := c.Theme()
	gui.Row(c).FillWidth().Padding(9, cardPadding).Gap(spS).
		BorderWidth(1, 0, 0, 0).BorderColor(t.Border).
		AlignItems(gui.Center).Children(func() {
		if text != "" {
			gui.Text(c, text).FontSize(fsLabel).TextColor(t.TextMuted).SingleLine()
		}
		gui.Spacer(c)
		if actions != nil {
			gui.Row(c).Gap(spS).AlignItems(gui.Center).Children(actions)
		}
	})
}

// panel is a surface with a titled header: the shape every page section takes.
func panel(c *gui.Context, title string, fn func()) {
	surface(c, func() {
		panelHeader(c, title, "", nil)
		panelBody(c, fn)
	})
}

// panelWith is panel with a header caption and header actions: the shape the
// overview's cards and every list page's main surface use.
func panelWith(c *gui.Context, title, caption string, actions func(), fn func()) {
	surface(c, func() {
		panelHeader(c, title, caption, actions)
		panelBody(c, fn)
	})
}

// dataRow is one full-bleed line of a panel's list: hairline separated, no
// fill or corner of its own, so the enclosing surface supplies the boundary.
// The last row's rule is the caller's to omit (see dataRowLast).
func dataRow(c *gui.Context, fn func()) gui.Element {
	t := c.Theme()
	return gui.Row(c).FillWidth().Padding(rowPaddingV, cardPadding).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border).
		AlignItems(gui.Center).Gap(spM).Children(fn)
}

// dataRowLast is dataRow without the closing rule, for the last line of a list.
func dataRowLast(c *gui.Context, fn func()) gui.Element {
	return gui.Row(c).FillWidth().Padding(rowPaddingV, cardPadding).
		AlignItems(gui.Center).Gap(spM).Children(fn)
}

// sectionKicker labels a group above its surface: small, letterspaced, upper
// case, and quiet enough that it never competes with the content under it.
func sectionKicker(c *gui.Context, text string) {
	gui.Text(c, strings.ToUpper(text)).FontSize(fsMicro).TextColor(c.Theme().TextMuted).
		LetterSpacing(0.8).SingleLine()
}

// sectionTitle labels a group inside a page.
func sectionTitle(c *gui.Context, title string) {
	gui.Text(c, title).FontSize(fsSection).Bold()
}

// fieldLabel is the name above a form control: a caption, not a paragraph.
func fieldLabel(c *gui.Context, label string, hint string) {
	t := c.Theme()
	gui.Row(c).Gap(spXS).AlignItems(gui.Center).Children(func() {
		gui.Text(c, label).FontSize(fsLabel).TextColor(textSecondary(t)).SingleLine()
		if hint != "" {
			hintIcon(c, label, hint)
		}
	})
}

// ---- status ----

// badgeTone maps the console's semantic tone to Onevra's Badge tone. The
// badges used to carry a bespoke wash and dot; Onevra's Badge owns the wash,
// hairline and type size now, so a status looks the same everywhere.
func badgeTone(c *gui.Context, tone gui.Color) components.BadgeTone {
	t := c.Theme()
	switch tone {
	case t.Success:
		return components.BadgeSuccess
	case t.Warning:
		return components.BadgeWarning
	case t.Danger:
		return components.BadgeDanger
	case t.Accent:
		return components.BadgeAccent
	}
	return components.BadgeNeutral
}

// pill is a status chip: Onevra's Badge with the tone derived from the
// semantic color. On an accent-filled table row the caller passes AccentText
// as fg; the badge then turns to a translucent white chip so it stays readable.
// The bg argument is retained at the call sites for the selected-row contract;
// Onevra's Badge derives its own wash from the tone now.
func pill(c *gui.Context, text string, fg, bg gui.Color) gui.Element {
	t := c.Theme()
	if fg == t.AccentText {
		b := components.Badge(c, text, components.BadgeOptions{Tone: components.BadgeNeutral})
		return b.Background(t.AccentText.Alpha(0.18)).TextColor(t.AccentText).
			BorderColor(t.AccentText.Alpha(0.24))
	}
	return components.Badge(c, text, components.BadgeOptions{Tone: badgeTone(c, fg)})
}

// tag is a quiet chip for something that is a label rather than a state: a
// version, a count, a capability badge. No dot, no verdict color; its old
// explicit background argument is superseded by the Badge tone, like pill.
func tag(c *gui.Context, text string, fg, bg gui.Color) gui.Element {
	b := components.Badge(c, text, components.BadgeOptions{Tone: badgeTone(c, fg)})
	if fg == textSecondary(c.Theme()) || fg == c.Theme().TextMuted {
		b.TextColor(fg)
	}
	return b
}

// outlineTag is a tag with a hairline instead of a fill: the quietest chip in
// the system, for a protocol name or a count that must not read as a state.
func outlineTag(c *gui.Context, text string, fg gui.Color) gui.Element {
	return components.Badge(c, text, components.BadgeOptions{Tone: components.BadgeNeutral}).
		Font(monoFamily).TextColor(fg)
}

// statusBadge is the tone + label chip used across detail panels: a wash of
// the tone behind the tone's own text, which is what makes a verdict readable
// without a fill heavy enough to fight the surface.
func statusBadge(c *gui.Context, tone gui.Color, label string) {
	pill(c, label, tone, washTone(tone))
}

// pillTone colors a status chip: its semantic tone on normal surfaces, the
// accent's text color on the accent-filled selected row.
func pillTone(c *gui.Context, selected bool, tone gui.Color) (fg, bg gui.Color) {
	t := c.Theme()
	if selected {
		return t.AccentText, t.AccentText.Alpha(0.18)
	}
	return tone, washTone(tone)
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

// statusDot is a readiness dot with its verdict as a tooltip: a list row keeps
// the state without spending a chip's width.
func statusDot(c *gui.Context, tone gui.Color, label string) {
	gui.Box(c).Size(6, 6).Radius(3).Background(tone).Label(label).Tooltip(label)
}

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
		tone = accentInk(t)
	}
	fg, bg := pillTone(c, selected, tone)
	pill(c, accessModeLabel(mode), fg, bg)
}

// infoChip is an informational chip in the info tone (流式, SSE): a mechanism,
// not a verdict, so it does not borrow a semantic color.
func infoChip(c *gui.Context, label string) {
	t := c.Theme()
	tone := infoTone(t)
	pill(c, label, tone, tone.Alpha(0.10))
}

// capChip is one adapter capability as a two-state chip: a check on the
// supported tone, a dash on the muted one. The label always names it, so the
// glyph only reinforces what the text already says.
func capChip(c *gui.Context, on bool, label string) {
	t := c.Theme()
	tone := textFaint(t)
	if on {
		tone = t.Success
	}
	gui.Row(c).Padding(2, 7).Radius(4).Gap(4).AlignItems(gui.Center).
		Background(t.SurfaceHover).Children(func() {
		if on {
			gui.Icon(c, iconCheck()).FontSize(10).TextColor(tone)
		} else {
			gui.Icon(c, iconClose()).FontSize(10).TextColor(textFaint(t))
		}
		gui.Text(c, label).FontSize(fsMicro).TextColor(tone).SingleLine()
	})
}

// facetChip is one selectable facet of a filter row (模型页的能力、用量页的
// 维度): the active one takes the accent wash and ink, the rest stay quiet.
// Reports whether it was chosen this frame.
func facetChip(c *gui.Context, label string, active bool) bool {
	t := c.Theme()
	chip := gui.Row(c).Padding(2, 8).Radius(5).AlignItems(gui.Center).
		Cursor(gui.CursorPointer)
	if active {
		chip.Background(accentWash(t))
	} else if chip.Hovered() {
		chip.Background(t.SurfaceHover)
	}
	tone := t.TextMuted
	if active {
		tone = accentInk(t)
	}
	chip.Children(func() {
		gui.Text(c, label).FontSize(fsLabel).TextColor(tone).SingleLine()
	})
	return chip.Clicked()
}

// countBadge is the small number beside a title: how much the surface holds.
func countBadge(c *gui.Context, text string) {
	components.Badge(c, text, components.BadgeOptions{Tone: components.BadgeNeutral}).
		Font(monoFamily).TextColor(c.Theme().TextMuted)
}

// ---- rows and text ----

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

// rowActions is the compact menu trigger of a table's action column. The menu
// is drawn as a window overlay, so it never changes the row's height.
func rowActions(c *gui.Context, build func(m *components.Menu)) {
	more := components.IconButton(c, iconMore(), "更多", components.IconButtonPlain)
	components.MenuButton(c, more, build)
}

// infoRow is a label/value line in a detail panel. Long values truncate, so
// the full text rides along as a tooltip.
func (s *uiState) infoRow(c *gui.Context, label, value string) {
	t := c.Theme()
	gui.Row(c).FillWidth().Gap(spM).AlignItems(gui.Center).Children(func() {
		gui.Text(c, label).FontSize(fsLabel).TextColor(t.TextMuted).Width(88).SingleLine()
		gui.Text(c, value).FontSize(fsLabel).TextColor(textSecondary(t)).Grow(1).
			SingleLine().Tooltip(value)
	})
}

// infoRowAction is infoRow whose value can be copied.
func (s *uiState) infoRowAction(c *gui.Context, label, value, action string) {
	t := c.Theme()
	gui.Row(c).FillWidth().Gap(spM).AlignItems(gui.Center).Children(func() {
		gui.Text(c, label).FontSize(fsLabel).TextColor(t.TextMuted).Width(88).SingleLine()
		gui.Text(c, value).FontSize(fsLabel).Font(monoFamily).TextColor(textSecondary(t)).
			Grow(1).SingleLine().Tooltip(value)
		if linkButton(c, action).Clicked() {
			c.WriteClipboard(value)
			s.flash("已复制到剪贴板", false)
		}
	})
}

// detailField is a label above its value: the pairing a detail panel repeats
// for identity, prices and timings.
func detailField(c *gui.Context, label, value string) {
	t := c.Theme()
	gui.Column(c).Grow(1).Gap(2).Children(func() {
		sectionKicker(c, label)
		gui.Text(c, value).FontSize(fsBody).TextColor(textSecondary(t)).SingleLine().
			Tooltip(value)
	})
}

// linkButton is Onevra's quiet inline link: accent ink, underlined on hover.
// The text itself is the accessible name.
func linkButton(c *gui.Context, label string) gui.Element {
	return components.Button(c, label, components.ButtonLink)
}

// ghostButton is a button with no face until hovered: the trailing action of a
// card header, where a filled control would out-shout the content.
func ghostButton(c *gui.Context, label string) gui.Element {
	return components.Button(c, label, components.ButtonGhost).FontSize(fsLabel)
}

// ---- buttons with a glyph ----

// secondaryButton and primaryButton are the two Onevra weights the console
// uses: a bordered quiet action for everything beside the page's main move,
// and the accent-filled action for the move itself. Wrapping the library call
// keeps the variant choice in one place so no page falls back to MyGo's
// pre-Onevra button face by accident.
func secondaryButton(c *gui.Context, label string) gui.Element {
	return components.Button(c, label, components.ButtonSecondary)
}

func primaryButton(c *gui.Context, label string) gui.Element {
	return components.Button(c, label, components.ButtonPrimary)
}

func outlineButton(c *gui.Context, label string) gui.Element {
	return components.Button(c, label, components.ButtonOutline)
}

// textField and textAreaField are Onevra's TextBox: the same focused-border
// treatment whether a form is one line or a block of headers/JSON. Callers
// chain the usual MyGo input properties (Placeholder, Password, Lines) and
// read the bound value after the build pass.
func textField(c *gui.Context, value *string) gui.Element {
	return components.TextBox(c, value, components.TextBoxOptions{})
}

func textAreaField(c *gui.Context, value *string) gui.Element {
	return components.TextBox(c, value, components.TextBoxOptions{Multiline: true})
}

// selectField builds Onevra's drop-down from plain string options: the trigger
// shows the current value, the popup lists every option with the library's
// themed item face. It returns the parts so the caller can size the trigger or
// read Trigger.Changed after the pick.
func selectField(c *gui.Context, label string, selected *string, options []string) *components.SelectParts[string] {
	sel := components.Select(c, selected)
	sel.Trigger.Label(label)
	sel.Trigger.Children(func() {
		components.Text(c, *selected).SingleLine()
	})
	sel.Popup(func(panel gui.Element) {
		for _, option := range options {
			item := sel.Item(option)
			item.Children(func() {
				components.Text(c, option).SingleLine()
			})
		}
	})
	return sel
}

// buttonIcon sizes the leading glyph of a button: one step above its label.
// The icon inherits the button's text color, so it follows hover and primary.
func buttonIcon(c *gui.Context, svg *gui.SVG) {
	gui.Icon(c, svg).FontSize(fsBody)
}

// iconButton is a button whose label leads with an icon. The empty label plus
// children keeps the theme's button look and adds the glyph; Clicked works as
// on any button.
func iconButton(c *gui.Context, svg *gui.SVG, label string) gui.Element {
	b := components.Button(c, "", components.ButtonOutline).Label(label).Gap(c.Theme().Space(1.5))
	b.Children(func() {
		buttonIcon(c, svg)
		gui.Text(c, label).SingleLine()
	})
	return b
}

// primaryIconButton is the accent-colored counterpart of iconButton.
func primaryIconButton(c *gui.Context, svg *gui.SVG, label string) gui.Element {
	b := components.Button(c, "", components.ButtonPrimary).Label(label).Gap(c.Theme().Space(1.5))
	b.Children(func() {
		buttonIcon(c, svg)
		gui.Text(c, label).SingleLine()
	})
	return b
}

// dangerIconButton is the destructive counterpart of iconButton: a danger-tinted
// button for the one action that names what it removes.
func dangerIconButton(c *gui.Context, svg *gui.SVG, label string) gui.Element {
	t := c.Theme()
	b := components.Button(c, "", components.ButtonOutline).Label(label).
		TextColor(t.Danger).BorderColor(t.Danger.Alpha(0.45)).Gap(t.Space(1.5))
	b.Children(func() {
		buttonIcon(c, svg)
		gui.Text(c, label).SingleLine()
	})
	return b
}

// glyphButton is an icon-only control: no label in the layout, named for
// assistive technology and explained on rest.
func glyphButton(c *gui.Context, svg *gui.SVG, name, tip string) gui.Element {
	// Onevra's IconButton names the control for assistive technology and
	// shows that name as its tooltip. A longer tip stays on the element as
	// its description, which the screen reader reads after the name.
	b := components.IconButton(c, svg, name, components.IconButtonPlain)
	if tip != "" && tip != name {
		b.Description(tip)
	}
	return b
}

// ---- instruments ----

// kpiCell is one reading of an instrument band. Unit renders one step smaller
// after the numeral (M, %, $); Delta is the compare line under the value,
// colored good (success), bad (danger) or neutral when there is no verdict to
// give; Hint carries the口径.
type kpiCell struct {
	Label        string
	Value        string
	Unit         string
	Delta        string
	DeltaGood    bool
	DeltaNeutral bool
	Hint         string
}

// kpiStrip is the instrument band: the readings on one surface, hairline
// rules between them. The numbers carry the weight (monospaced so digits
// align); the labels and units stay small and quiet. Wide windows lay the
// readings side by side; narrow ones wrap them into rows of at most three,
// balanced so no row is left holding a single stretched cell — five readings
// read 3+2, four read 2+2, six read 3+3.
func kpiStrip(c *gui.Context, cells []kpiCell) {
	t := c.Theme()
	if len(cells) == 0 {
		return
	}
	w, _ := c.Size()
	// Six readings need the full 1280 band for their hint lines to fit
	// ("平均 1,655 token / 次" was clipped at 1000–1250). The five-cell
	// dashboard band still fits the standard 1000 slot.
	wide := w >= 1000 && (len(cells) < 6 || w >= 1280)
	band := func(batch []kpiCell) {
		// The surface is the rule: a border-colored ground with a 1px gap
		// shows exactly the hairlines between the cells.
		gui.Row(c).FillWidth().AlignItems(gui.Stretch).Gap(1).
			Background(t.Border).Radius(cardRadius).Clip().
			Border(1, t.Border).Children(func() {
			for _, cell := range batch {
				kpiCard(c, cell)
			}
		})
	}
	if wide {
		band(cells)
		return
	}
	// Rows are as even as three cells allow: ceil(n/rows) per row, at most
	// three, so 5 → 3+2 and 4 → 2+2 rather than 3+1.
	rows := (len(cells) + 2) / 3
	perRow := (len(cells) + rows - 1) / rows
	if perRow > 3 {
		perRow = 3
	}
	for start := 0; start < len(cells); start += perRow {
		end := start + perRow
		if end > len(cells) {
			end = len(cells)
		}
		band(cells[start:end])
	}
}

// kpiCard is one reading's own face inside the band.
func kpiCard(c *gui.Context, cell kpiCell) {
	t := c.Theme()
	gui.Column(c).Grow(1).Padding(11, spL).Gap(3).Background(t.Surface).
		MinHeight(78).Children(func() {
		kpiCellView(c, cell)
	})
}

// kpiCellView draws one reading: quiet label, the number, then its compare line.
func kpiCellView(c *gui.Context, cell kpiCell) {
	t := c.Theme()
	gui.Text(c, cell.Label).FontSize(fsLabel).TextColor(t.TextMuted).SingleLine()
	gui.Row(c).Gap(2).AlignItems(gui.Baseline).Children(func() {
		gui.Text(c, cell.Value).FontSize(fsKPI).Bold().Font(monoFamily).SingleLine()
		if cell.Unit != "" {
			gui.Text(c, cell.Unit).FontSize(fsLabel).TextColor(t.TextMuted)
		}
	})
	if cell.Delta != "" {
		// A compare line is a verdict: good reads success, bad reads danger,
		// no-verdict reads muted — matching the ↗/↓ language without coloring
		// absence as failure.
		tone := t.Danger
		if cell.DeltaNeutral {
			tone = t.TextMuted
		} else if cell.DeltaGood {
			tone = t.Success
		}
		gui.Text(c, cell.Delta).FontSize(fsMicro).TextColor(tone).SingleLine()
		return
	}
	if cell.Hint != "" {
		gui.Text(c, cell.Hint).FontSize(fsMicro).TextColor(t.TextMuted).SingleLine()
	}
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
	if ratio > 1 {
		fill = t.Warning
	}
	gui.Box(c).Width(float32(width)).Height(3).Radius(2).Background(t.Border).
		Children(func() {
			w := ratio
			if w > 1 {
				w = 1
			}
			if w <= 0 {
				return
			}
			gui.Box(c).Width(float32(w * width)).Height(3).Radius(2).Background(fill)
		})
}

// meterRow is a labelled meter cell used in list rows: caption + bar.
func meterRow(c *gui.Context, caption string, used, total int64) {
	gui.Column(c).Width(96).Gap(3).Children(func() {
		gui.Text(c, caption).FontSize(fsMicro).TextColor(c.Theme().TextMuted).SingleLine()
		meter(c, float64(used), float64(total), 96)
	})
}

// legendDot labels one series of a chart: a tone swatch plus its name.
func legendDot(c *gui.Context, tone gui.Color, label string) {
	t := c.Theme()
	gui.Row(c).Gap(5).AlignItems(gui.Center).Children(func() {
		gui.Box(c).Size(7, 7).Radius(2).Background(tone)
		gui.Text(c, label).FontSize(fsMicro).TextColor(t.TextMuted).SingleLine()
	})
}

// avatarBadge is the provider's initials chip: a two-letter mark derived from
// the kind, so Command Code reads CC and OpenAI reads OA at a glance.
func avatarBadge(c *gui.Context, kind string) {
	t := c.Theme()
	gui.Box(c).Size(28, 28).Radius(6).Center().Background(t.SurfaceHover).
		Border(1, t.Border).Children(func() {
		gui.Text(c, kindInitials(kind)).FontSize(fsMicro).Bold().
			TextColor(textSecondary(t))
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

// ---- feedback ----

// noticeLine is a tone-tinted inline message: the page's load error, a form's
// field error, a section's caveat. It sits where the condition applies, so a
// failure never has to be reconstructed from a log.
func noticeLine(c *gui.Context, tone gui.Color, text string) {
	gui.Row(c).FillWidth().Padding(8, spM).Radius(6).Gap(spS).
		Background(washTone(tone)).Border(1, tone.Alpha(0.28)).
		AlignItems(gui.Center).Children(func() {
		gui.Text(c, text).FontSize(fsLabel).TextColor(tone).LineHeight(1.4)
	})
}

// warnLine is noticeLine with a leading glyph, for a caveat that must not be
// skimmed past.
func warnLine(c *gui.Context, tone gui.Color, text string) {
	gui.Row(c).FillWidth().Padding(8, spM).Radius(6).Gap(spS).
		Background(washTone(tone)).Border(1, tone.Alpha(0.28)).
		AlignItems(gui.Center).Children(func() {
		gui.Icon(c, iconWarning()).FontSize(fsLabel).TextColor(tone).Label("提示")
		gui.Text(c, text).FontSize(fsLabel).TextColor(tone).LineHeight(1.4)
	})
}

// errorLine renders the page's load error, if any.
func (s *uiState) errorLine(c *gui.Context) {
	if s.pageErr == "" {
		return
	}
	noticeLine(c, c.Theme().Danger, "加载失败: "+s.pageErr)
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
			parts.Root.Row().Gap(spS).AlignItems(gui.Center).Padding(9, spM).
				Radius(cardRadius).Background(t.Surface).Border(1, t.Border).
				Shadow(0, 6, 22, -6, gui.RGBA(16, 24, 40, 0.18))
			parts.Root.Children(func() {
				kindIcon := iconCheck()
				if toast.Type == "error" {
					kindIcon = iconWarning()
				}
				gui.Icon(c, kindIcon).FontSize(fsBody).TextColor(tone).Label(kind)
				gui.Column(c).Gap(1).Children(func() {
					gui.Text(c, toast.Title).FontSize(fsBody).TextColor(t.Text).LineHeight(1.35)
					if toast.Description != "" {
						gui.Text(c, toast.Description).FontSize(fsLabel).
							TextColor(t.TextMuted)
					}
				})
				close := parts.CloseButton()
				close.Label("关闭提示").Children(func() {
					gui.Icon(c, iconClose()).FontSize(fsLabel).TextColor(t.TextMuted)
				})
			})
		}
	})
}

// ---- empty states ----

// emptyState tells the user what to do next, not just that there is nothing.
func emptyState(c *gui.Context, message, hint string) {
	t := c.Theme()
	gui.Column(c).FillWidth().Gap(spXS).Children(func() {
		gui.Text(c, message).FontSize(fsBody).TextColor(textSecondary(t)).LineHeight(1.45)
		if hint != "" {
			gui.Text(c, hint).FontSize(fsLabel).TextColor(t.TextMuted).LineHeight(1.45)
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

// emptyPanel is the empty state of a whole surface: a dashed plate, a quiet
// glyph, the reason, and the action that fills it — centred, because there is
// nothing else in the surface to align with.
func emptyPanel(c *gui.Context, glyph *gui.SVG, message, hint string, actions func()) {
	t := c.Theme()
	gui.Column(c).FillWidth().Padding(28, cardPadding).Gap(spS).
		AlignItems(gui.Center).Justify(gui.Center).Radius(6).
		BorderStyle(gui.BorderDashed).Border(1, t.Border).Children(func() {
		if glyph != nil {
			gui.Box(c).Size(34, 34).Radius(8).Center().
				Background(t.SurfaceHover).Children(func() {
				gui.Icon(c, glyph).FontSize(spL).TextColor(t.TextMuted)
			})
		}
		gui.Text(c, message).FontSize(fsBody).Bold().TextColor(t.Text).SingleLine()
		if hint != "" {
			gui.Text(c, hint).FontSize(fsLabel).TextColor(t.TextMuted).LineHeight(1.45)
		}
		if actions != nil {
			gui.Row(c).Gap(spS).Padding(spXS, 0).Children(actions)
		}
	})
}

// dashedAction is the trailing "add one more" tile: a dashed hairline box whose
// whole face is the action. The text is the accessible name; the plus glyph
// stays unlabeled beside it.
func dashedAction(c *gui.Context, label, sub string, fn func()) {
	t := c.Theme()
	tile := gui.Column(c).FillWidth().Height(92).Center().Gap(2).
		Radius(cardRadius).BorderStyle(gui.BorderDashed).Border(1, t.Border).
		Cursor(gui.CursorPointer)
	tile.Children(func() {
		gui.Icon(c, iconPlus()).FontSize(fsBody).TextColor(accentInk(t))
		gui.Text(c, label).FontSize(fsBody).TextColor(accentInk(t))
		if sub != "" {
			gui.Text(c, sub).FontSize(fsMicro).TextColor(t.TextMuted)
		}
	})
	if tile.Hovered() {
		tile.Background(t.SurfaceHover)
	}
	if tile.Clicked() {
		fn()
	}
}

// ---- navigation chrome ----

// pager is a pagination strip: first and prev, the page indicator, next and
// last. The buttons disable at the bounds; onMove receives the 1-based target
// page. Trailing (optional) builds what sits on the right — a per-page chooser,
// a total — after the spacer.
func pager(c *gui.Context, page, pages int, hint string, trailing func(), onMove func(int)) {
	t := c.Theme()
	move := func(label string, target int, disabled bool) {
		b := components.Button(c, label, components.ButtonSecondary).FontSize(fsLabel)
		if disabled {
			b.Disabled(true)
		}
		if b.Clicked() {
			onMove(target)
		}
	}
	gui.Row(c).FillWidth().Gap(6).AlignItems(gui.Center).Children(func() {
		move("首页", 1, page <= 1)
		move("上一页", page-1, page <= 1)
		gui.Text(c, fmt.Sprintf("第 %d / %d 页", page, pages)).
			FontSize(fsLabel).TextColor(textSecondary(t)).Font(monoFamily).SingleLine()
		move("下一页", page+1, page >= pages)
		move("末页", pages, page >= pages)
		gui.Spacer(c)
		if trailing != nil {
			trailing()
		}
		if hint != "" {
			gui.Text(c, hint).FontSize(fsMicro).TextColor(t.TextMuted).SingleLine()
		}
	})
}

// ---- dialogs ----

// dialogHeader is the standard head of a modal sheet: the title, an optional
// one-line explanation, and the sheet's close affordance.
func dialogHeader(c *gui.Context, title, subtitle string) {
	t := c.Theme()
	gui.Column(c).FillWidth().Gap(3).Children(func() {
		gui.Text(c, title).FontSize(fsSection).Bold().SingleLine()
		if subtitle != "" {
			gui.Text(c, subtitle).FontSize(fsLabel).TextColor(t.TextMuted).
				LineHeight(1.45)
		}
	})
}

// dialogFooter is the action row of a modal sheet: a hairline above it, the
// cancel and the one primary move at the end.
func dialogFooter(c *gui.Context, fn func()) {
	t := c.Theme()
	gui.Row(c).FillWidth().Padding(spM, 0, 0, 0).Gap(spS).
		BorderWidth(1, 0, 0, 0).BorderColor(t.Border).
		Justify(gui.End).AlignItems(gui.Center).Children(fn)
}

// ---- small helpers ----

// hintIcon marks a description: the icon stays inline with the label, the text
// shows as a tooltip on hover or focus. The label names it for readers and tests.
var infoIcon = sync.OnceValue(func() *gui.SVG {
	return gui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><circle cx="8" cy="8" r="6.5" fill="none" stroke="currentColor" stroke-width="1.3"/><path d="M8 7.2v3.8" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/><circle cx="8" cy="4.7" r="1" fill="currentColor"/></svg>`))
})

func hintIcon(c *gui.Context, name, hint string) {
	gui.Icon(c, infoIcon()).FontSize(11).TextColor(textFaint(c.Theme())).
		Label(name + "说明").Tooltip(hint)
}

// truncate shortens a string to n runes, for a caption that must stay on one
// line in a fixed column.
func truncate(text string, n int) string {
	runes := []rune(text)
	if len(runes) <= n {
		return text
	}
	if n <= 1 {
		return string(runes[:n])
	}
	return string(runes[:n-1]) + "…"
}
