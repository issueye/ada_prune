package ui

import (
	"fmt"
	"time"

	gui "github.com/egoist/mygo/ui"
	"github.com/learningdog1/ada_prune/internal/store"
	components "github.com/oneo-me/onevra/source/components"
)

// usageRangeOptions are the time windows the range select offers, display
// first with their value twins in usageRangeValues.
var usageRangeOptions = []string{"近 7 天", "近 30 天", "全部"}

var usageRangeValues = []string{"7d", "30d", "all"}

// usageGroupOptions pairs the dimension chips' labels with their query values.
var usageGroupOptions = []struct {
	Label string
	Value string
}{
	{"按天", "day"}, {"每日模型", "dayModel"}, {"按模型", "model"}, {"按供应商", "provider"}, {"按密钥", "clientKey"},
}

// usagePage aggregates consumption. It leads with the token instrument band,
// then the daily trend (Token / requests / cost), the model and provider
// share charts, then the detail table whose grouping the user picks — the
// same band / surface / table language the rest of the console speaks.
func (s *uiState) usagePage(c *gui.Context) {
	t := c.Theme()
	s.pageScroll(c, func() {
		s.errorLine(c)

		// The filter row: dimension facets on the left, the window select
		// on the right — both re-fetch, since the window bounds summary,
		// trend and table alike.
		gui.Row(c).FillWidth().Gap(2).AlignItems(gui.Center).Children(func() {
			labels := make([]string, len(usageGroupOptions))
			groupIndex := 0
			for i, g := range usageGroupOptions {
				labels[i] = g.Label
				if s.usageGroup == g.Value {
					groupIndex = i
				}
			}
			tabs := components.Tabs(c, &groupIndex, components.TabsHighlight, labels...)
			if tabs.List.Changed() {
				s.usageGroup = usageGroupOptions[groupIndex].Value
				s.reload()
			}
			gui.Spacer(c)
			gui.Text(c, "区间").FontSize(fsLabel).TextColor(t.TextMuted)
			selected := usageRangeLabel(s.usageRange)
			rangeSel := selectField(c, "区间", &selected, usageRangeOptions)
			rangeSel.Trigger.Width(112)
			if rangeSel.Trigger.Changed() {
				for i, label := range usageRangeOptions {
					if label == selected {
						s.usageRange = usageRangeValues[i]
					}
				}
				s.reload()
			}
		})

		// The instrument band: six readings, hairline separators, tabular
		// numerals — one surface instead of six equal cards.
		s.usageKpiBand(c)

		s.usageTrendCard(c)

		s.usageShareCards(c)

		rows := s.usage.Rows
		if len(rows) == 0 {
			surface(c, func() {
				panelHeader(c, "用量明细", "", nil)
				panelBody(c, func() {
					emptyPanel(c, iconUsage(), "这个区间没有用量",
						"换一个区间或分组维度，或先发起调用", nil)
				})
			})
			return
		}

		s.usageTableCard(c, rows)
	})
}

// usageKpiBand is the page's instrument band: what the gateway metered in the
// selected window, with each reading's口径 as its hint.
func (s *uiState) usageKpiBand(c *gui.Context) {
	summary := s.usage.Summary
	total := summary.InputTokens + summary.OutputTokens
	var average int64
	if summary.Requests > 0 {
		average = total / summary.Requests
	}
	cacheHint := "占输入 -"
	if summary.InputTokens > 0 {
		cacheHint = fmt.Sprintf("占输入 %.0f%%", float64(summary.CachedTokens)/float64(summary.InputTokens)*100)
	}
	inValue, inUnit := fmtTokensParts(summary.InputTokens)
	outValue, outUnit := fmtTokensParts(summary.OutputTokens)
	cacheValue, cacheUnit := fmtTokensParts(summary.CachedTokens)
	totalValue, totalUnit := fmtTokensParts(total)
	kpiStrip(c, []kpiCell{
		{Label: "请求", Value: fmtInt(summary.Requests),
			Hint: fmt.Sprintf("平均 %s token / 次", fmtInt(average))},
		{Label: "输入 TOKEN", Value: inValue, Unit: inUnit, Hint: fmtInt(summary.InputTokens)},
		{Label: "输出 TOKEN", Value: outValue, Unit: outUnit, Hint: fmtInt(summary.OutputTokens)},
		{Label: "缓存 TOKEN", Value: cacheValue, Unit: cacheUnit, Hint: cacheHint},
		{Label: "合计 TOKEN", Value: totalValue, Unit: totalUnit, Hint: "输入 + 输出"},
		{Label: "费用 · USD", Value: "$" + fmtMoney(summary.Cost), Hint: "按模型单价"},
	})
}

// usageTrendMetrics are the trend chart's measures in switch order: the
// value the state keeps, the segment label, the card title and caption.
var usageTrendMetrics = []struct {
	Value   string
	Label   string
	Title   string
	Caption string
}{
	{"token", "Token", "Token 趋势", "每日输入与输出堆叠"},
	{"requests", "请求", "请求趋势", "每日请求数"},
	{"cost", "费用", "费用趋势", "每日费用（USD）"},
}

// usageTrendMetricIndex resolves the state's metric to its switch position,
// defaulting to Token for anything unrecognized.
func (s *uiState) usageTrendMetricIndex() int {
	for i, m := range usageTrendMetrics {
		if s.usageTrendMetric == m.Value {
			return i
		}
	}
	return 0
}

// usageTrendCard is the daily trend: the surface's header (title and caption
// follow the chosen metric, the metric switch and — for Token — the legend),
// the bars with date ticks, and the one-line footer. Switching the metric
// only re-renders from the daily buckets already loaded; the rows carry
// requests and cost beside the token counts.
func (s *uiState) usageTrendCard(c *gui.Context) {
	t := c.Theme()
	metric := usageTrendMetrics[s.usageTrendMetricIndex()]
	surface(c, func() {
		panelHeader(c, metric.Title, usageRangeLabel(s.usageRange)+" · "+metric.Caption,
			func() {
				if metric.Value == "token" {
					legendDot(c, t.Accent, "输入")
					legendDot(c, t.Warning, "输出")
				}
				labels := make([]string, len(usageTrendMetrics))
				for i, m := range usageTrendMetrics {
					labels[i] = m.Label
				}
				index := s.usageTrendMetricIndex()
				tabs := components.Tabs(c, &index, components.TabsHighlight, labels...)
				if tabs.List.Changed() {
					s.usageTrendMetric = usageTrendMetrics[index].Value
				}
			})
		panelBody(c, func() {
			s.trendChart(c)
		})
	})
}

// trendValue reads one day's measure for the chosen metric.
func trendValue(metric string, r store.UsageRow) float64 {
	switch metric {
	case "requests":
		return float64(r.Requests)
	case "cost":
		return r.Cost
	default:
		return float64(r.InputTokens + r.OutputTokens)
	}
}

// trendFormat renders a trend total or peak in the metric's unit.
func trendFormat(metric string, v float64) string {
	switch metric {
	case "requests":
		return fmtInt(int64(v)) + " 次"
	case "cost":
		return "$" + fmtMoney(v)
	default:
		return fmtInt(int64(v)) + " token"
	}
}

// trendChart draws the daily bars for the chosen metric: Token stacks input
// under output, requests and cost are single-tone bars. Days without usage
// keep a baseline tick so a quiet day reads as zero rather than missing
// data, and a hover reads a day out without crosshair maths. Date ticks
// follow the dashboard chart's axis: evenly spaced bare labels that fit
// their column.
func (s *uiState) trendChart(c *gui.Context) {
	t := c.Theme()
	metric := usageTrendMetrics[s.usageTrendMetricIndex()].Value
	rows := s.usageDaily.Rows
	if len(rows) == 0 {
		emptyState(c, "这个区间没有 token 用量", "发起调用后这里会按天显示输入与输出 token")
		return
	}

	byDay := make(map[string]store.UsageRow, len(rows))
	for _, r := range rows {
		byDay[r.Day] = r
	}

	// The window fixes the x axis: 7 and 30 day views show every day including
	// the empty ones. All time charts only the most recent 60 days with data.
	days := make([]string, 0, 30)
	if n := s.usageRangeDays(); n > 0 {
		start := time.Now().AddDate(0, 0, -(n - 1))
		for i := 0; i < n; i++ {
			days = append(days, start.AddDate(0, 0, i).Format("2006-01-02"))
		}
	} else {
		for _, r := range rows {
			days = append(days, r.Day)
		}
		if len(days) > 60 {
			days = days[len(days)-60:]
		}
	}

	var peak, total float64
	var peakDay string
	for _, day := range days {
		v := trendValue(metric, byDay[day])
		total += v
		if v > peak {
			peak = v
			peakDay = day
		}
	}
	if peak <= 0 {
		switch metric {
		case "requests":
			emptyState(c, "这个区间没有请求", "换一个区间，或先发起调用")
		case "cost":
			emptyState(c, "这个区间没有费用", "换一个区间，或先发起调用")
		default:
			emptyState(c, "这个区间没有 token 用量", "换一个区间，或先发起调用")
		}
		return
	}

	gui.Row(c).FillWidth().Height(104).Gap(3).AlignItems(gui.Stretch).Children(func() {
		for _, day := range days {
			day := day
			r := byDay[day]
			v := trendValue(metric, r)
			col := gui.Column(c).Grow(1).Justify(gui.End)
			col.Children(func() {
				if v == 0 {
					gui.Box(c).FillWidth().Height(3).Radius(2).Background(t.Border)
					return
				}
				height := float32(v / peak * 96)
				if height < 4 {
					height = 4
				}
				if metric != "token" {
					tone := t.Accent
					if metric == "cost" {
						tone = t.Success
					}
					gui.Box(c).FillWidth().Height(height).Radius(2).Background(tone)
					return
				}
				input, output := r.InputTokens, r.OutputTokens
				inputHeight := height * float32(input) / float32(v)
				outputHeight := height - inputHeight
				// Both series keep a visible sliver even when one of them is tiny.
				if input > 0 && inputHeight < 2 {
					inputHeight = 2
				}
				if output > 0 && outputHeight < 2 {
					outputHeight = 2
				}
				if output > 0 {
					gui.Box(c).FillWidth().Height(outputHeight).Radius(2).
						Background(t.Warning.Alpha(0.75))
				}
				if input > 0 {
					gui.Box(c).FillWidth().Height(inputHeight).Radius(2).
						Background(t.Accent)
				}
			})
			switch metric {
			case "requests":
				col.Tooltip(fmt.Sprintf("%s · 请求 %s 次", day, fmtInt(r.Requests)))
			case "cost":
				col.Tooltip(fmt.Sprintf("%s · 费用 $%s", day, fmtMoney(r.Cost)))
			default:
				col.Tooltip(fmt.Sprintf("%s · 输入 %s · 输出 %s", day,
					fmtTokens(r.InputTokens), fmtTokens(r.OutputTokens)))
			}
		}
	})

	// Date ticks: about six labels, bare month-day so each fits its column.
	step := (len(days) + 5) / 6
	if step < 1 {
		step = 1
	}
	gui.Row(c).FillWidth().Gap(3).Children(func() {
		for i, day := range days {
			gui.Column(c).Grow(1).Children(func() {
				if i%step == 0 {
					gui.Text(c, day[5:]).FontSize(fsMicro).Font(monoFamily).
						TextColor(t.TextMuted)
				}
			})
		}
	})

	gui.Row(c).FillWidth().Gap(spL).AlignItems(gui.Center).Children(func() {
		gui.Text(c, "合计 "+trendFormat(metric, total)).FontSize(fsLabel).Font(monoFamily).
			TextColor(textSecondary(t))
		gui.Text(c, "峰值 "+trendFormat(metric, peak)+"（"+peakDay+"）").FontSize(fsLabel).
			Font(monoFamily).TextColor(textSecondary(t))
		gui.Spacer(c)
		gui.Text(c, days[0]+" → "+days[len(days)-1]).FontSize(fsLabel).
			Font(monoFamily).TextColor(t.TextMuted)
	})
}

// usageTableCard is the detail table: the group's title, the rows in tabular
// numerals, and the window's totals in the surface's footer strip. The
// dayModel grouping carries two label columns (date, then model) so each
// day's consumption is attributable per model.
func (s *uiState) usageTableCard(c *gui.Context, rows []store.UsageRow) {
	t := c.Theme()
	title := map[string]string{
		"day": "按天", "dayModel": "每日模型", "model": "按模型",
		"provider": "按供应商", "clientKey": "按密钥",
	}[s.usageGroup]
	label := map[string]string{
		"day": "日期", "model": "模型", "provider": "供应商", "clientKey": "密钥",
	}[s.usageGroup]

	// Narrow windows cannot fit every column plus the totals strip (which
	// does not scroll with the table): shrink the label columns and drop
	// the cache column there instead of clipping the fee total.
	winW, _ := c.Size()
	compact := winW > 0 && winW < 1100
	// At the 720 minimum width the content column is only ~616px (folded
	// rail + page gutters), so compact alone still clips the fee column:
	// shrink every fixed column again below 820.
	narrow := winW > 0 && winW < 820

	// Label columns lead; the metric columns after them are the same for
	// every grouping.
	type labelColumn struct {
		title string
		width float32
		value func(store.UsageRow) string
	}
	var labels []labelColumn
	if s.usageGroup == "dayModel" {
		dateWidth, modelWidth := float32(104), float32(196)
		if compact {
			dateWidth, modelWidth = 88, 140
		}
		if narrow {
			dateWidth, modelWidth = 80, 112
		}
		labels = []labelColumn{
			{"日期", dateWidth, func(r store.UsageRow) string { return r.Day }},
			{"模型", modelWidth, func(r store.UsageRow) string { return r.Model }},
		}
	} else {
		group := s.usageGroup
		labelWidth := float32(240)
		if compact {
			labelWidth = 180
		}
		if narrow {
			labelWidth = 150
		}
		labels = []labelColumn{
			{label, labelWidth, func(r store.UsageRow) string { return usageLabel(group, r) }},
		}
	}

	type metricColumn struct {
		title string
		width float32 // 0 = flexible (the fee column)
		value func(store.UsageRow) string
		total func(store.UsageSummary) string
	}
	reqWidth, metricWidth := float32(72), float32(88)
	if narrow {
		reqWidth, metricWidth = 56, 72
	}
	metrics := []metricColumn{
		{"请求", reqWidth,
			func(r store.UsageRow) string { return fmtInt(r.Requests) },
			func(s store.UsageSummary) string { return fmtInt(s.Requests) }},
		{"输入", metricWidth,
			func(r store.UsageRow) string { return fmtTokens(r.InputTokens) },
			func(s store.UsageSummary) string { return fmtTokens(s.InputTokens) }},
		{"输出", metricWidth,
			func(r store.UsageRow) string { return fmtTokens(r.OutputTokens) },
			func(s store.UsageSummary) string { return fmtTokens(s.OutputTokens) }},
	}
	if !compact {
		metrics = append(metrics, metricColumn{"缓存", metricWidth,
			func(r store.UsageRow) string { return fmtTokens(r.CachedTokens) },
			func(s store.UsageSummary) string { return fmtTokens(s.CachedTokens) }})
	}
	metrics = append(metrics,
		metricColumn{"合计", metricWidth,
			func(r store.UsageRow) string { return fmtTokens(r.InputTokens + r.OutputTokens) },
			func(s store.UsageSummary) string { return fmtTokens(s.InputTokens + s.OutputTokens) }},
		metricColumn{"费用", 0,
			func(r store.UsageRow) string { return "$" + fmtMoney(r.Cost) },
			func(s store.UsageSummary) string { return "$" + fmtMoney(s.Cost) }},
	)

	columns := make([]gui.TableColumn, 0, len(labels)+len(metrics))
	labelWidth := float32(0)
	for _, l := range labels {
		columns = append(columns, gui.TableColumn{Title: l.title, Width: l.width})
		labelWidth += l.width
	}
	for _, m := range metrics {
		columns = append(columns, gui.TableColumn{Title: m.title, Width: m.width, Align: gui.End})
	}

	summary := s.usage.Summary
	surface(c, func() {
		panelHeader(c, title, "", func() {
			countBadge(c, fmt.Sprintf("%d 行", len(rows)))
		})
		gui.Table(c, &s.usageTable, columns, len(rows), func(row, col int) {
			if row < 0 || row >= len(rows) {
				return
			}
			entry := rows[row]
			if col < len(labels) {
				text := labels[col].value(entry)
				gui.Text(c, text).FontSize(fsBody).SingleLine().Tooltip(text)
				return
			}
			metric := metrics[col-len(labels)]
			text := gui.Text(c, metric.value(entry)).FontSize(fsBody).Font(monoFamily)
			if metric.title != "请求" && metric.title != "合计" {
				text.TextColor(t.TextMuted)
			}
		})
		// The totals strip closes the surface under its own hairline, with
		// the same column widths and the same alignments as the table above.
		gui.Row(c).FillWidth().Padding(9, cardPadding).Gap(0).
			BorderWidth(1, 0, 0, 0).BorderColor(t.Border).
			AlignItems(gui.Center).Children(func() {
			gui.Text(c, "合计").FontSize(fsLabel).Bold().Width(labelWidth)
			for _, m := range metrics {
				cell := gui.Text(c, m.total(summary)).FontSize(fsLabel).
					Font(monoFamily).TextAlign(gui.End).SingleLine()
				if m.width > 0 {
					cell.Width(m.width)
				} else {
					cell.Grow(1)
				}
			}
		})
	})
}

// usageRangeLabel names the selected window for the range select and the
// trend header.
func usageRangeLabel(r string) string {
	switch r {
	case "7d":
		return "近 7 天"
	case "30d":
		return "近 30 天"
	default:
		return "全部"
	}
}

func usageLabel(group string, row store.UsageRow) string {
	switch group {
	case "model":
		return row.Model
	case "provider":
		return row.ProviderName
	case "clientKey":
		return row.KeyName
	default:
		return row.Day
	}
}

func percent(v float64) string {
	if v <= 0 {
		return "-"
	}
	return fmt.Sprintf("%.0f%%", v*100)
}

func storageLabel(degraded bool) string {
	if degraded {
		return "降级（内存，重启丢失）"
	}
	return "SQLite"
}
