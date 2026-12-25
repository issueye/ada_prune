package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	gui "github.com/egoist/mygo/ui"
	"github.com/issueye/ada_prune/internal/store"
	components "github.com/oneo-me/onevra/source/components"
)

// logsPage lists recent calls with filters. The live-tail toggle lives in the
// page header; the page keeps the endpoint and status filters, the table and
// its detail drawer, which overlays the list instead of taking room beside or
// below it.
func (s *uiState) logsPage(c *gui.Context) {
	s.pageScroll(c, func() {
		s.errorLine(c)

		rows := s.logs.Rows
		if len(rows) == 0 {
			// The filter bar stays even with no rows: a filter that matches
			// nothing must not hide the controls that would clear it, and
			// "no matches" is a different fact from "no requests yet".
			surface(c, func() {
				s.logFilterBar(c, rows)
				panelBody(c, func() {
					if s.logFiltersActive() {
						emptyPanel(c, iconLogs(), "没有匹配的请求",
							"当前端点 / 状态筛选下没有记录，清除筛选后查看全部请求", func() {
								if secondaryButton(c, "清除筛选").Clicked() {
									s.clearLogFilters()
								}
							})
						return
					}
					emptyPanel(c, iconLogs(), "还没有请求",
						"把下游工具的 Base URL 指向本服务，第一笔调用就会出现在这里", nil)
				})
			})
			return
		}

		compact := false
		if w, _ := c.Size(); w < 1040 {
			// The full six-column set needs ~460 DIPs of table plus the model
			// column; below this width it would clip its right edge, so the
			// table drops its secondary columns and the drawer keeps the detail.
			compact = true
		}

		s.logTableCard(c, rows, compact)
	})

	// The detail is a window-level drawer: it overlays the list instead of
	// taking a column beside it or a panel below it, so the table keeps its
	// full width at every window size.
	s.logDrawer(c)
}

// logFiltersActive reports whether either log filter narrows the list.
func (s *uiState) logFiltersActive() bool {
	return (s.logEndpoint != "" && s.logEndpoint != "全部") ||
		(s.logStatus != "" && s.logStatus != "全部")
}

// clearLogFilters resets both filters and reloads from the newest page.
func (s *uiState) clearLogFilters() {
	s.logEndpoint = "全部"
	s.logStatus = "全部"
	s.logPage = 1
	s.reload()
}

// logFilterBar is the log card's header: the title, the endpoint and status
// filters, and the row count. It renders with or without rows, so an empty
// result never strands the user without the controls that produced it.
func (s *uiState) logFilterBar(c *gui.Context, rows []store.RequestRow) {
	t := c.Theme()
	gui.Row(c).FillWidth().Padding(9, cardPadding).Gap(spS).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border).
		AlignItems(gui.Center).Children(func() {
		gui.Text(c, "请求日志").FontSize(fsCard).Bold().SingleLine()
		gui.Text(c, "端点").FontSize(fsLabel).TextColor(t.TextMuted)
		// The last entry is the desktop's conversation test bench: it
		// enters the relay in-process, but its rows are real upstream
		// calls and stay filterable alongside client traffic.
		endpoints := []string{"全部", "/v1/chat/completions", "/v1/responses",
			"/v1/messages", "/ui/chat-test"}
		selected := s.logEndpoint
		endpointSel := selectField(c, "端点", &selected, endpoints)
		endpointSel.Trigger.Width(176)
		if endpointSel.Trigger.Changed() || selected != s.logEndpoint {
			s.logEndpoint = selected
			s.logPage = 1
			s.reload()
		}
		gui.Text(c, "状态").FontSize(fsLabel).TextColor(t.TextMuted)
		statuses := []string{"全部", "2xx", "4xx", "5xx"}
		status := s.logStatus
		statusSel := selectField(c, "状态", &status, statuses)
		statusSel.Trigger.Width(92)
		if statusSel.Trigger.Changed() || status != s.logStatus {
			s.logStatus = status
			s.logPage = 1
			s.reload()
		}
		gui.Spacer(c)
		countBadge(c, fmt.Sprintf("%s / %s", fmtInt(int64(len(rows))),
			fmtInt(s.logs.Total)))
	})
}

// logTableCard is the filtered call list: the filter bar in the surface's
// header, the table, the pager, and the totals under its footer rule.
func (s *uiState) logTableCard(c *gui.Context, rows []store.RequestRow, compact bool) {
	t := c.Theme()
	surface(c, func() {
		s.logFilterBar(c, rows)

		s.logTable.Selected = &s.logSel
		s.logTable.Key = func(i int) any {
			if i >= 0 && i < len(rows) {
				return rows[i].ID
			}
			return i
		}
		cols := []gui.TableColumn{
			{Title: "时间", Width: 74},
			{Title: "模型"},
			{Title: "状态", Width: 66},
			{Title: "TTFT", Width: 62, Align: gui.End},
			{Title: "耗时", Width: 62, Align: gui.End},
			{Title: "tok/s", Width: 62, Align: gui.End},
			{Title: "费用", Width: 68, Align: gui.End},
		}
		if compact {
			cols = []gui.TableColumn{
				{Title: "时间", Width: 70},
				{Title: "模型"},
				{Title: "状态", Width: 64},
				{Title: "费用", Width: 62, Align: gui.End},
			}
		}
		// The table scrolls inside its card, so the pager stays in view
		// however many rows a page holds. tableHead is the header band and
		// its rule; logRow is a two-line row at the design's density.
		const tableHead, logRow = 40, 44
		_, winH := c.Size()
		tableHeight := float32(len(rows))*logRow + tableHead
		if limit := float32(winH) - 300; tableHeight > limit {
			tableHeight = limit
		}
		if tableHeight < 180 {
			tableHeight = 180
		}
		gui.Table(c, &s.logTable, cols, len(rows), func(row, col int) {
			if row < 0 || row >= len(rows) {
				return
			}
			entry := rows[row]
			selected := row == s.logSel
			primary, secondary := rowColors(c, selected)
			// The compact table renumbers: col is the visible column, data the
			// field it shows.
			data := col
			if compact {
				data = []int{0, 1, 2, 6}[col]
			}
			switch data {
			case 0:
				gui.Text(c, time.UnixMilli(entry.TS).Format("15:04:05")).FontSize(fsMicro).
					Font(monoFamily).TextColor(secondary)
			case 1:
				name := s.modelDisplayName(entry.Model)
				gui.Column(c).Gap(0).Children(func() {
					gui.Text(c, name).FontSize(fsBody).LineHeight(1.2).
						TextColor(primary).SingleLine().Tooltip(name)
					if name != entry.Model {
						gui.Text(c, entry.Model).FontSize(fsMicro).LineHeight(1.2).
							TextColor(secondary).SingleLine().Tooltip(entry.Model)
					}
				})
			case 2:
				// The verdict is a chip, the way the design's log reads: one
				// glance per row, color carries it.
				statusPillCode(c, entry.StatusCode, selected)
			case 3:
				gui.Text(c, fmtDuration(entry.TTFTMs)).FontSize(fsBody).
					Font(monoFamily).TextColor(secondary)
			case 4:
				gui.Text(c, fmtDuration(entry.DurationMs)).FontSize(fsBody).
					Font(monoFamily).TextColor(secondary)
			case 5:
				gui.Text(c, fmtTokensPerSecond(entry.TokensPerSecond)).FontSize(fsBody).
					Font(monoFamily).TextColor(secondary)
			case 6:
				gui.Text(c, "$"+fmtMoney(entry.Cost)).FontSize(fsBody).
					Font(monoFamily).TextColor(secondary)
			}
		}).Height(tableHeight)

		// History is a page flip away; the strip sits under the table.
		gui.Row(c).FillWidth().Padding(9, cardPadding).Gap(6).
			BorderWidth(1, 0, 0, 0).BorderColor(t.Border).
			AlignItems(gui.Center).Children(func() {
			s.logPagerInline(c)
		})
	})
}

// logPagerInline is the pager's contents, for a strip the card already frames.
func (s *uiState) logPagerInline(c *gui.Context) {
	t := c.Theme()
	move := func(label string, target int, disabled bool) {
		b := components.Button(c, label, components.ButtonGhost).FontSize(fsMicro)
		if disabled {
			b.Disabled(true)
		}
		if b.Clicked() {
			s.moveLogPage(target)
		}
	}
	page, pages := s.logPage, s.logTotalPages()
	move("首页", 1, page <= 1)
	move("上一页", page-1, page <= 1)
	gui.Text(c, fmt.Sprintf("第 %d / %d 页", page, pages)).
		FontSize(fsMicro).TextColor(textSecondary(t)).Font(monoFamily).SingleLine()
	move("下一页", page+1, page >= pages)
	move("末页", pages, page >= pages)
	gui.Spacer(c)
	gui.Text(c, "每页").FontSize(fsMicro).TextColor(t.TextMuted)
	size := strconv.Itoa(s.logPageSize)
	sizeSel := selectField(c, "每页", &size, logPageSizeOptions)
	sizeSel.Trigger.Width(72)
	if sizeSel.Trigger.Changed() {
		if n, err := strconv.Atoi(size); err == nil {
			s.setLogPageSize(n)
		}
	}
	gui.Text(c, fmt.Sprintf("共 %d 条", s.logs.Total)).FontSize(fsMicro).
		Font(monoFamily).TextColor(t.TextMuted).SingleLine()
}

// shortEndpoint trims the /v1 prefix the log table does not need; the drawer
// keeps the full path.
func shortEndpoint(endpoint string) string {
	return strings.TrimPrefix(endpoint, "/v1")
}

// logPager is the log table's standalone pagination strip, for the page's own
// layout outside a card.
func (s *uiState) logPager(c *gui.Context) {
	pager(c, s.logPage, s.logTotalPages(),
		fmt.Sprintf("共 %d 条", s.logs.Total),
		func() {
			gui.Text(c, "每页").FontSize(fsMicro).TextColor(c.Theme().TextMuted)
			// The select speaks in strings; the state keeps the number. A new
			// size reopens on page 1, the newest rows.
			size := strconv.Itoa(s.logPageSize)
			sizeSel := selectField(c, "每页", &size, logPageSizeOptions)
			sizeSel.Trigger.Width(76)
			if sizeSel.Trigger.Changed() {
				if n, err := strconv.Atoi(size); err == nil {
					s.setLogPageSize(n)
				}
			}
		},
		s.moveLogPage)
}

// logDrawer is the request detail, shown in the shared right-edge drawer at
// every width: the table stays full-width behind it and the selected row
// remains in view on the list. The footer keeps the copy action reachable
// while the body scrolls.
func (s *uiState) logDrawer(c *gui.Context) {
	if !s.logDetailOpen() {
		modalDrawer(c, false, drawerOptions{})
		return
	}
	rows := s.logs.Rows
	sel := s.logSel
	r := rows[sel]
	modalDrawer(c, true, drawerOptions{
		Title:   "请求详情",
		Caption: time.UnixMilli(r.TS).Format("01-02 15:04:05"),
		Width:   360,
		OnClose: func() { s.logSel = -1 },
		Body:    func() { s.logDetailSections(c, r) },
		Footer: func() {
			panelFooter(c, "", func() {
				if iconButton(c, iconCopy(), "复制请求 ID").FontSize(fsMicro).
					Padding(1, 8).Clicked() {
					c.WriteClipboard(fmt.Sprintf("%d", r.ID))
					s.flash("已复制到剪贴板", false)
				}
			})
		},
	})
}

// logDetailSections is the request anatomy the drawer shows: verdict, routing,
// the time line, usage, and how the stream ended.
func (s *uiState) logDetailSections(c *gui.Context, r store.RequestRow) {
	t := c.Theme()

	// Verdict chips.
	gui.Row(c).FillWidth().Gap(spXS).Wrap().Children(func() {
		statusPillCode(c, r.StatusCode, false)
		if r.Stream {
			infoChip(c, "SSE")
		}
		if r.ClientDisconnected {
			statusBadge(c, t.Warning, "客户端断开")
		}
	})

	// Routing: what served the call.
	gui.Column(c).FillWidth().Gap(3).Children(func() {
		s.infoRow(c, "请求 ID", fmt.Sprintf("%d", r.ID))
		if r.ProviderName != nil {
			s.infoRow(c, "上游", *r.ProviderName)
		}
		if r.ClientKeyName != nil {
			s.infoRow(c, "客户端密钥", *r.ClientKeyName)
		}
		if r.CredentialID != nil {
			s.infoRow(c, "凭据", fmt.Sprintf("#%d", *r.CredentialID))
		}
		s.infoRow(c, "对外模型", r.Model)
		s.infoRow(c, "入站协议", r.InboundProtocol)
		s.infoRow(c, "端点", r.Endpoint)
	})

	if len(r.Attempts) > 0 {
		gui.Divider(c)
		sectionKicker(c, fmt.Sprintf("上游尝试 · %d", len(r.Attempts)))
		for _, attempt := range r.Attempts {
			s.attemptRow(c, attempt)
		}
	}

	if r.Privacy != nil {
		gui.Divider(c)
		sectionKicker(c, "隐私脱敏")
		s.infoRow(c, "审计", privacySummaryText(r.Privacy.Action, r.Privacy.Hits))
	}

	if len(r.Warnings) > 0 {
		gui.Divider(c)
		sectionKicker(c, fmt.Sprintf("转换降级 · %d", len(r.Warnings)))
		for _, warning := range r.Warnings {
			s.infoRow(c, "告警", warning)
		}
	}

	gui.Divider(c)

	// The time line: first token and completion against the whole duration.
	sectionKicker(c, "时间线")
	s.timelineRow(c, "首字", r.TTFTMs, r.DurationMs)
	s.timelineRow(c, "完成", r.DurationMs, r.DurationMs)

	gui.Divider(c)

	// Usage and cost.
	sectionKicker(c, "用量与费用")
	gui.Row(c).FillWidth().Gap(spM).Children(func() {
		s.usageCol(c, "输入", fmtTokens(r.InputTokens))
		s.usageCol(c, "缓存", fmtTokens(r.CachedTokens))
		s.usageCol(c, "输出", fmtTokens(r.OutputTokens))
	})
	gui.Row(c).FillWidth().Gap(spM).Children(func() {
		s.usageCol(c, "合计", fmtTokens(r.InputTokens+r.OutputTokens))
		s.usageCol(c, "生成速度", fmtTokensPerSecond(r.TokensPerSecond)+" tok/s")
		s.usageCol(c, "费用", "$"+fmtMoney(r.Cost))
	})

	// How the stream ended: the design's finish banner. A failure names
	// itself; a clean stop says no fallback fired.
	if r.ErrorType != "" {
		warnLine(c, t.Danger, "失败 · "+r.ErrorType)
	} else if r.FinishReason != "" {
		kind := "非流式"
		if r.Stream {
			kind = "流式"
		}
		gui.Row(c).FillWidth().Padding(8, spM).Radius(6).Gap(spS).
			Background(washTone(t.Success)).Border(1, t.Success.Alpha(0.28)).
			AlignItems(gui.Center).Children(func() {
			gui.Icon(c, iconCheck()).FontSize(fsLabel).TextColor(t.Success).Label("完成")
			gui.Text(c, kind+"结束 · finish_reason="+r.FinishReason+" · 无降级").
				FontSize(fsLabel).TextColor(t.Success).LineHeight(1.4)
		})
	}

	// The design's promise about polling, said once where it is felt.
	gui.Row(c).FillWidth().Padding(6, spM).Radius(6).
		Background(t.SurfaceHover).Children(func() {
		gui.Text(c, "实时轮询会保留这一行的选中状态").FontSize(fsMicro).TextColor(t.TextMuted)
	})
}

// attemptRow is one upstream try in the detail drawer: verdict first,
// then where it was spent. Two lines at drawer width, so a long
// provider or model name wraps instead of clipping the verdict.
func (s *uiState) attemptRow(c *gui.Context, attempt store.RequestAttempt) {
	t := c.Theme()
	gui.Column(c).FillWidth().Gap(2).Padding(6, spS).Radius(6).
		Background(t.SurfaceHover).Children(func() {
		gui.Row(c).FillWidth().Gap(spXS).AlignItems(gui.Center).Wrap().Children(func() {
			outlineTag(c, fmt.Sprintf("#%d", attempt.Seq), t.TextMuted)
			statusBadge(c, attemptTone(t, attempt.Outcome), attemptOutcomeLabel(attempt.Outcome))
			if attempt.StatusCode > 0 {
				gui.Text(c, fmt.Sprintf("%d", attempt.StatusCode)).FontSize(fsMicro).
					Font(monoFamily).TextColor(t.TextMuted)
			}
			gui.Text(c, fmtDuration(attempt.DurationMs)).FontSize(fsMicro).
				Font(monoFamily).TextColor(t.TextMuted)
			if attempt.Rotated {
				infoChip(c, "额度轮转")
			}
			switch attempt.Sticky {
			case "hit":
				infoChip(c, "粘性命中")
			case "reselected":
				statusBadge(c, t.Warning, "粘性重选")
			}
		})
		where := attempt.ProviderName
		if where == "" {
			where = fmt.Sprintf("供应商 #%d", attempt.ProviderID)
		}
		gui.Text(c, fmt.Sprintf("%s · %s · 凭据 #%d", where, attempt.Model, attempt.CredentialID)).
			FontSize(fsMicro).TextColor(t.TextMuted).LineHeight(1.4)
	})
}

// attemptOutcomeLabel names an attempt outcome for the drawer; unknown
// outcomes keep their contract name.
func attemptOutcomeLabel(outcome string) string {
	switch outcome {
	case "success":
		return "成功"
	case "quota_credit":
		return "信用耗尽"
	case "quota_window":
		return "额度窗口"
	case "rate_limited":
		return "瞬时限速"
	case "network_error":
		return "网络错误"
	case "client_disconnected":
		return "客户端断开"
	default:
		return "上游失败"
	}
}

// attemptTone colors an attempt verdict: success green, quota and
// throttle amber (the credential, not the request shape, is the
// problem), hard failures red, a disconnect neutral.
func attemptTone(t *gui.Theme, outcome string) gui.Color {
	switch outcome {
	case "success":
		return t.Success
	case "quota_credit", "quota_window", "rate_limited":
		return t.Warning
	case "client_disconnected":
		return t.TextMuted
	default:
		return t.Danger
	}
}

// timelineRow is one proportional bar of the time line: a fixed 120-DIP track
// keeps the two bars comparable at any drawer width.
func (s *uiState) timelineRow(c *gui.Context, label string, value, total int64) {
	t := c.Theme()
	gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
		gui.Text(c, label).FontSize(fsMicro).TextColor(t.TextMuted).Width(32)
		track := float64(total)
		if track <= 0 {
			track = 1
		}
		meter(c, float64(value), track, 120)
		gui.Text(c, fmtDuration(value)).FontSize(fsMicro).Font(monoFamily).
			TextColor(t.TextMuted).Width(48)
		gui.Spacer(c)
	})
}

// usageCol is one number of the usage grid: caption above, mono value below.
func (s *uiState) usageCol(c *gui.Context, caption, value string) {
	t := c.Theme()
	gui.Column(c).Grow(1).Gap(1).Children(func() {
		gui.Text(c, caption).FontSize(fsMicro).TextColor(t.TextMuted).SingleLine()
		gui.Text(c, value).FontSize(fsBody).Font(monoFamily).TextColor(t.Text)
	})
}
