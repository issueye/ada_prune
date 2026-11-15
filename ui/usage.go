package ui

import (
	"fmt"
	gui "github.com/egoist/mygo/ui"
	"github.com/learningdog1/ada_prune/internal/store"
	"time"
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
	{"按天", "day"}, {"按模型", "model"}, {"按供应商", "provider"}, {"按密钥", "clientKey"},
}

// usagePage aggregates consumption. It leads with the token instrument strip,
// then the daily trend, then the detail table whose grouping the user picks —
// the same chips / band / chart-card language the rest of the v0.3 console
// speaks.
func (s *uiState) usagePage(c *gui.Context) {
	t := c.Theme()
	gui.Scroll(c).Grow(1).FillWidth().Children(func() {
		gui.Column(c).FillWidth().Padding(32, spL, spL, 32).Gap(spM).Children(func() {
			s.errorLine(c)

			// The filter row: dimension facets on the left, the window select
			// on the right — both re-fetch, since the window bounds summary,
			// trend and table alike.
			gui.Row(c).Gap(spS).AlignItems(gui.Center).Children(func() {
				for _, g := range usageGroupOptions {
					if facetChip(c, g.Label, s.usageGroup == g.Value) {
						s.usageGroup = g.Value
						s.reload()
					}
				}
				gui.Spacer(c)
				gui.Text(c, "区间").FontSize(fsBody).TextColor(t.TextMuted)
				selected := usageRangeLabel(s.usageRange)
				if gui.Select(c, &selected, usageRangeOptions).Width(120).Changed() {
					for i, label := range usageRangeOptions {
						if label == selected {
							s.usageRange = usageRangeValues[i]
						}
					}
					s.reload()
				}
			})

			// The instrument strip: six readings, hairline separators, mono
			// numerals — one surface instead of six equal cards.
			s.usageKpiBand(c)

			s.usageTrendCard(c)

			rows := s.usage.Rows
			if len(rows) == 0 {
				card(c, func() {
					emptyState(c, "这个区间没有用量", "换一个区间或分组维度，或先发起调用")
				})
				return
			}

			s.usageTableCard(c, rows)
		})
	})
}

// usageKpiBand is the page's instrument strip: what the gateway metered in the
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

// usageTrendCard is the daily token trend: the chart card's header (title,
// caption, legend), the stacked bars with hour-style date ticks, and the
// one-line footer.
func (s *uiState) usageTrendCard(c *gui.Context) {
	t := c.Theme()
	card(c, func() {
		gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
			gui.Text(c, "Token 趋势").FontSize(fsCard).Bold()
			gui.Text(c, usageRangeLabel(s.usageRange)+" · 每日输入与输出堆叠").
				FontSize(fsLabel).TextColor(t.TextMuted)
			gui.Spacer(c)
			legendDot(c, t.Accent, "输入")
			legendDot(c, t.Warning, "输出")
		})
		gui.Divider(c)
		s.tokenChart(c)
	})
}

// tokenChart stacks input under output per day. Days without usage keep a
// baseline tick so a quiet day reads as zero rather than missing data, and a
// hover reads a day out without crosshair maths. Date ticks follow the
// dashboard chart's axis: evenly spaced bare labels that fit their column.
func (s *uiState) tokenChart(c *gui.Context) {
	t := c.Theme()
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

	var peak, total int64
	var peakDay string
	for _, day := range days {
		r := byDay[day]
		v := r.InputTokens + r.OutputTokens
		total += v
		if v > peak {
			peak = v
			peakDay = day
		}
	}
	if peak <= 0 {
		emptyState(c, "这个区间没有 token 用量", "换一个区间，或先发起调用")
		return
	}

	gui.Row(c).FillWidth().Height(108).Gap(3).AlignItems(gui.Stretch).Children(func() {
		for _, day := range days {
			day := day
			r := byDay[day]
			input, output := r.InputTokens, r.OutputTokens
			v := input + output
			col := gui.Column(c).Grow(1).Justify(gui.End)
			col.Children(func() {
				if v == 0 {
					gui.Box(c).FillWidth().Height(3).Radius(2).Background(t.Border)
					return
				}
				height := float32(v) / float32(peak) * 100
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
					gui.Box(c).FillWidth().Height(outputHeight).Radius(2).Background(t.Warning.Alpha(0.7))
				}
				if input > 0 {
					gui.Box(c).FillWidth().Height(inputHeight).Radius(2).Background(t.Accent.Alpha(0.7))
				}
			})
			col.Tooltip(fmt.Sprintf("%s · 输入 %s · 输出 %s", day, fmtTokens(input), fmtTokens(output)))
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
					gui.Text(c, day[5:]).FontSize(fsLabel).Font(monoFamily).
						TextColor(t.TextMuted)
				}
			})
		}
	})

	gui.Row(c).FillWidth().Gap(spL).AlignItems(gui.Center).Children(func() {
		gui.Text(c, "合计 "+fmtInt(total)+" token").FontSize(fsBody).Font(monoFamily).
			TextColor(t.TextMuted)
		gui.Text(c, "峰值 "+fmtInt(peak)+"（"+peakDay+"）").FontSize(fsBody).Font(monoFamily).
			TextColor(t.TextMuted)
		gui.Spacer(c)
		gui.Text(c, days[0]+" → "+days[len(days)-1]).FontSize(fsBody).Font(monoFamily).
			TextColor(t.TextMuted)
	})
}

// usageTableCard is the detail table: the group's title, the rows in mono
// numerals, and the window's totals in the card's footer strip.
func (s *uiState) usageTableCard(c *gui.Context, rows []store.UsageRow) {
	t := c.Theme()
	title := map[string]string{
		"day": "按天", "model": "按模型", "provider": "按供应商", "clientKey": "按密钥",
	}[s.usageGroup]
	label := map[string]string{
		"day": "日期", "model": "模型", "provider": "供应商", "clientKey": "密钥",
	}[s.usageGroup]
	summary := s.usage.Summary
	card(c, func() {
		gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
			gui.Text(c, title).FontSize(fsCard).Bold()
			gui.Text(c, fmt.Sprintf("%d 行", len(rows))).FontSize(fsLabel).
				Font(monoFamily).TextColor(t.TextMuted)
			gui.Spacer(c)
		})
		gui.Divider(c)
		gui.Table(c, &s.usageTable, []gui.TableColumn{
			{Title: label, Width: 260},
			{Title: "请求", Width: 80, Align: gui.End},
			{Title: "输入", Width: 100, Align: gui.End},
			{Title: "输出", Width: 100, Align: gui.End},
			{Title: "缓存", Width: 100, Align: gui.End},
			{Title: "合计", Width: 100, Align: gui.End},
			{Title: "费用", Align: gui.End},
		}, len(rows), func(row, col int) {
			if row < 0 || row >= len(rows) {
				return
			}
			entry := rows[row]
			switch col {
			case 0:
				gui.Text(c, usageLabel(s.usageGroup, entry)).FontSize(fsBody).SingleLine()
			case 1:
				gui.Text(c, fmtInt(entry.Requests)).FontSize(fsBody).Font(monoFamily)
			case 2:
				gui.Text(c, fmtTokens(entry.InputTokens)).FontSize(fsBody).Font(monoFamily).
					TextColor(t.TextMuted)
			case 3:
				gui.Text(c, fmtTokens(entry.OutputTokens)).FontSize(fsBody).Font(monoFamily).
					TextColor(t.TextMuted)
			case 4:
				gui.Text(c, fmtTokens(entry.CachedTokens)).FontSize(fsBody).Font(monoFamily).
					TextColor(t.TextMuted)
			case 5:
				gui.Text(c, fmtTokens(entry.InputTokens+entry.OutputTokens)).FontSize(fsBody).
					Font(monoFamily)
			case 6:
				gui.Text(c, "$"+fmtMoney(entry.Cost)).FontSize(fsBody).Font(monoFamily).
					TextColor(t.TextMuted)
			}
		})
		gui.Divider(c)
		total := summary.InputTokens + summary.OutputTokens
		gui.Row(c).FillWidth().Gap(spM).AlignItems(gui.Center).Children(func() {
			gui.Text(c, "合计").FontSize(fsBody).Bold().Width(260 - spM)
			gui.Text(c, fmtInt(summary.Requests)).FontSize(fsBody).Font(monoFamily).Width(80)
			gui.Text(c, fmtTokens(summary.InputTokens)).FontSize(fsBody).Font(monoFamily).Width(100)
			gui.Text(c, fmtTokens(summary.OutputTokens)).FontSize(fsBody).Font(monoFamily).Width(100)
			gui.Text(c, fmtTokens(summary.CachedTokens)).FontSize(fsBody).Font(monoFamily).Width(100)
			gui.Text(c, fmtTokens(total)).FontSize(fsBody).Font(monoFamily).Width(100)
			gui.Text(c, "$"+fmtMoney(summary.Cost)).FontSize(fsBody).Font(monoFamily)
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

func indexOf(list []string, want string) int {
	for i, v := range list {
		if v == want {
			return i
		}
	}
	return 0
}
