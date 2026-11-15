package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	gui "github.com/egoist/mygo/ui"
	"github.com/learningdog1/ada_prune/internal/store"
)

// logsPage lists recent calls with filters. The live-tail toggle lives in the
// page header; the page keeps the endpoint and status filters, the table and
// its master-detail drawer.
func (s *uiState) logsPage(c *gui.Context) {
	t := c.Theme()
	gui.Scroll(c).Grow(1).FillWidth().Children(func() {
		gui.Column(c).FillWidth().Padding(32, spL, spL, 32).Gap(spM).Children(func() {
			s.errorLine(c)

			gui.Row(c).Gap(spS).AlignItems(gui.Center).Children(func() {
				gui.Text(c, "端点").FontSize(fsBody).TextColor(t.TextMuted)
				endpoints := []string{"全部", "/v1/chat/completions", "/v1/responses", "/v1/messages"}
				selected := s.logEndpoint
				if gui.Select(c, &selected, endpoints).Changed() || selected != s.logEndpoint {
					s.logEndpoint = selected
					s.logPage = 1
					s.reload()
				}
				gui.Text(c, "状态").FontSize(fsBody).TextColor(t.TextMuted)
				statuses := []string{"全部", "2xx", "4xx", "5xx"}
				status := s.logStatus
				if gui.Select(c, &status, statuses).Changed() || status != s.logStatus {
					s.logStatus = status
					s.logPage = 1
					s.reload()
				}
				gui.Spacer(c)
				shown := int64(len(s.logs.Rows))
				pill(c, fmt.Sprintf("%s / %s", fmtInt(shown), fmtInt(s.logs.Total)),
					t.TextMuted, t.TextMuted.Alpha(0.1))
			})

			rows := s.logs.Rows
			if len(rows) == 0 {
				card(c, func() {
					emptyState(c, "还没有请求", "把下游工具的 Base URL 指向本服务即可")
				})
				return
			}

			wide := false
			compact := false
			if w, _ := c.Size(); w >= 1410 {
				wide = true
			} else if w < 1040 {
				// The full ten-column set needs ~736 DIPs of table; below this
				// width it would clip its right edge, so the table drops its
				// secondary columns and the drawer keeps the detail.
				compact = true
			}
			gui.Row(c).FillWidth().AlignItems(gui.Stretch).Gap(spM).Children(func() {
				gui.Column(c).Grow(1).Gap(spM).Children(func() {
					s.logTable.Selected = &s.logSel
					s.logTable.Key = func(i int) any {
						if i >= 0 && i < len(rows) {
							return rows[i].ID
						}
						return i
					}
					card(c, func() {
						cols := []gui.TableColumn{
							{Title: "时间", Width: 76},
							{Title: "端点", Width: 120},
							{Title: "对外模型", Width: 150},
							{Title: "状态", Width: 56},
							{Title: "流", Width: 34, Align: gui.End},
							{Title: "耗时", Width: 60, Align: gui.End},
							{Title: "TTFT", Width: 60, Align: gui.End},
							{Title: "输入", Width: 60, Align: gui.End},
							{Title: "输出", Width: 60, Align: gui.End},
							{Title: "费用", Align: gui.End},
						}
						if compact {
							cols = []gui.TableColumn{
								{Title: "时间", Width: 76},
								{Title: "端点", Width: 110},
								{Title: "对外模型", Width: 150},
								{Title: "状态", Width: 56},
								{Title: "耗时", Width: 60, Align: gui.End},
								{Title: "费用", Align: gui.End},
							}
						}
						gui.Table(c, &s.logTable, cols, len(rows), func(row, col int) {
							if row < 0 || row >= len(rows) {
								return
							}
							entry := rows[row]
							selected := row == s.logSel
							primary, secondary := rowColors(c, selected)
							// The compact table renumbers: col is the visible
							// column, data the field it shows.
							data := col
							if compact {
								data = []int{0, 1, 2, 3, 5, 9}[col]
							}
							switch data {
							case 0:
								gui.Text(c, time.UnixMilli(entry.TS).Format("15:04:05")).FontSize(fsBody).
									Font(monoFamily).TextColor(primary)
							case 1:
								gui.Text(c, shortEndpoint(entry.Endpoint)).FontSize(fsBody).
									TextColor(secondary).SingleLine()
							case 2:
								gui.Text(c, entry.Model).FontSize(fsBody).TextColor(primary).SingleLine()
							case 3:
								// The verdict is a chip, the way the design's log
								// reads: one glance per row, color carries it.
								statusPillCode(c, entry.StatusCode, selected)
							case 4:
								stream := ""
								if entry.Stream {
									stream = "SSE"
								}
								gui.Text(c, stream).FontSize(fsBody).TextColor(secondary)
							case 5:
								gui.Text(c, fmtDuration(entry.DurationMs)).FontSize(fsBody).
									Font(monoFamily).TextColor(secondary)
							case 6:
								gui.Text(c, fmtDuration(entry.TTFTMs)).FontSize(fsBody).
									Font(monoFamily).TextColor(secondary)
							case 7:
								gui.Text(c, fmtTokens(entry.InputTokens)).FontSize(fsBody).
									Font(monoFamily).TextColor(secondary)
							case 8:
								gui.Text(c, fmtTokens(entry.OutputTokens)).FontSize(fsBody).
									Font(monoFamily).TextColor(secondary)
							case 9:
								gui.Text(c, "$"+fmtMoney(entry.Cost)).FontSize(fsBody).
									Font(monoFamily).TextColor(secondary)
							}
						})
					})

					// History is a page flip away; the strip sits below the table.
					s.logPager(c)
				})
				if wide && s.logSel >= 0 && s.logSel < len(rows) {
					s.logDrawer(c, rows[s.logSel])
				}
			})

			// Narrow windows keep the detail below the table: a 360px drawer
			// would leave less than the table's fixed columns need.
			if !wide && s.logSel >= 0 && s.logSel < len(rows) {
				s.logDetail(c, rows[s.logSel])
			}
		})
	})
}

// shortEndpoint trims the /v1 prefix the log table does not need; the drawer
// keeps the full path.
func shortEndpoint(endpoint string) string {
	return strings.TrimPrefix(endpoint, "/v1")
}

// logPager is the log table's pagination strip: one flip to any page of the
// filtered history, with the page size beside the totals.
func (s *uiState) logPager(c *gui.Context) {
	pager(c, s.logPage, s.logTotalPages(),
		fmt.Sprintf("共 %d 条", s.logs.Total),
		func() {
			gui.Text(c, "每页").FontSize(fsLabel).TextColor(c.Theme().TextMuted)
			// The select speaks in strings; the state keeps the number. A new
			// size reopens on page 1, the newest rows.
			size := strconv.Itoa(s.logPageSize)
			if gui.Select(c, &size, logPageSizeOptions).Width(88).Changed() {
				if n, err := strconv.Atoi(size); err == nil {
					s.setLogPageSize(n)
				}
			}
		},
		s.moveLogPage)
}

// logDetail is the narrow-window detail: the same sections as the drawer, but
// below the table where a fixed-width column would not fit.
func (s *uiState) logDetail(c *gui.Context, r store.RequestRow) {
	panel(c, "请求 · "+time.UnixMilli(r.TS).Format("01-02 15:04:05"), func() {
		s.logDetailSections(c, r)
	})
}

// logDrawer is the wide-window detail: a 360px card beside the table, keeping
// the list in view while a row is inspected.
func (s *uiState) logDrawer(c *gui.Context, r store.RequestRow) {
	t := c.Theme()
	gui.Column(c).Width(360).Children(func() {
		card(c, func() {
			gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
				gui.Column(c).Gap(2).Children(func() {
					gui.Text(c, "请求详情").FontSize(fsCard).Bold()
					gui.Text(c, time.UnixMilli(r.TS).Format("01-02 15:04:05")).
						FontSize(fsLabel).Font(monoFamily).TextColor(t.TextMuted)
				})
				gui.Spacer(c)
				close := gui.Button(c, "").Padding(2, 5)
				close.Children(func() {
					gui.Icon(c, iconClose()).FontSize(14).TextColor(t.TextMuted).
						Label("关闭请求详情")
				})
				if close.Clicked() {
					s.logSel = -1
				}
			})
			gui.Divider(c)
			s.logDetailSections(c, r)
			gui.Spacer(c)
			if gui.Button(c, "复制请求 ID").Clicked() {
				c.WriteClipboard(fmt.Sprintf("%d", r.ID))
				s.flash("已复制到剪贴板", false)
			}
		})
	})
}

// logDetailSections is the request anatomy shared by the drawer and the
// narrow-window panel: verdict, routing, the time line, usage, and how the
// stream ended.
func (s *uiState) logDetailSections(c *gui.Context, r store.RequestRow) {
	t := c.Theme()

	// Verdict chips.
	gui.Row(c).Gap(spS).AlignItems(gui.Center).Children(func() {
		statusPillCode(c, r.StatusCode, false)
		if r.Stream {
			infoChip(c, "SSE")
		}
		if r.ClientDisconnected {
			pill(c, "客户端断开", t.Warning, t.Warning.Alpha(0.12))
		}
	})

	// Routing: what served the call.
	gui.Column(c).Gap(spXS).Children(func() {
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

	gui.Divider(c)

	// The time line: first token and completion against the whole duration.
	gui.Text(c, "时间线").FontSize(fsBody).Bold()
	s.timelineRow(c, "首字", r.TTFTMs, r.DurationMs)
	s.timelineRow(c, "完成", r.DurationMs, r.DurationMs)
	gui.Row(c).Gap(spM).Children(func() {
		gui.Text(c, "耗时 "+fmtDuration(r.DurationMs)).FontSize(fsLabel).Font(monoFamily).
			TextColor(t.TextMuted)
		gui.Text(c, "TTFT "+fmtDuration(r.TTFTMs)).FontSize(fsLabel).Font(monoFamily).
			TextColor(t.TextMuted)
	})

	gui.Divider(c)

	// Usage and cost.
	gui.Text(c, "用量与费用").FontSize(fsBody).Bold()
	gui.Row(c).FillWidth().Gap(spM).Children(func() {
		s.usageCol(c, "输入", fmtTokens(r.InputTokens))
		s.usageCol(c, "缓存", fmtTokens(r.CachedTokens))
		s.usageCol(c, "输出", fmtTokens(r.OutputTokens))
	})
	gui.Row(c).FillWidth().Gap(spM).Children(func() {
		s.usageCol(c, "合计", fmtTokens(r.InputTokens+r.OutputTokens))
		s.usageCol(c, "费用", "$"+fmtMoney(r.Cost))
	})

	// How the stream ended: the design's finish banner. A failure names
	// itself; a clean stop says no fallback fired.
	if r.ErrorType != "" {
		gui.Row(c).FillWidth().Padding(8, spM).Radius(8).Gap(spS).AlignItems(gui.Center).
			Background(t.Danger.Alpha(0.1)).Children(func() {
			gui.Icon(c, iconWarning()).FontSize(12).TextColor(t.Danger).Label("失败")
			gui.Text(c, "失败 · "+r.ErrorType).FontSize(fsBody).TextColor(t.Danger)
		})
	} else if r.FinishReason != "" {
		gui.Row(c).FillWidth().Padding(8, spM).Radius(8).Gap(spS).AlignItems(gui.Center).
			Background(t.Success.Alpha(0.1)).Children(func() {
			gui.Icon(c, iconCheck()).FontSize(12).TextColor(t.Success).Label("完成")
			kind := "非流式"
			if r.Stream {
				kind = "流式"
			}
			gui.Text(c, kind+"结束 · finish_reason="+r.FinishReason+" · 无降级").
				FontSize(fsBody).TextColor(t.Success)
		})
	}

	// The design's promise about polling, said once where it is felt.
	gui.Row(c).FillWidth().Padding(6, spM).Radius(8).
		Background(t.Success.Alpha(0.08)).Children(func() {
		gui.Text(c, "实时轮询会保留这一行的选中状态").FontSize(fsLabel).TextColor(t.Success)
	})
}

// timelineRow is one proportional bar of the time line: a fixed 120-DIP track
// keeps the two bars comparable at any drawer width.
func (s *uiState) timelineRow(c *gui.Context, label string, value, total int64) {
	t := c.Theme()
	gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
		gui.Text(c, label).FontSize(fsLabel).TextColor(t.TextMuted).Width(36)
		track := float64(total)
		if track <= 0 {
			track = 1
		}
		w := float64(value) / track
		if w < 0 {
			w = 0
		}
		if w > 1 {
			w = 1
		}
		meter(c, float64(value), track, 120)
		gui.Text(c, fmtDuration(value)).FontSize(fsLabel).Font(monoFamily).
			TextColor(t.TextMuted).Width(52)
		gui.Spacer(c)
	})
}

// usageCol is one number of the usage grid: caption above, mono value below.
func (s *uiState) usageCol(c *gui.Context, caption, value string) {
	t := c.Theme()
	gui.Column(c).Grow(1).Gap(1).Children(func() {
		gui.Text(c, caption).FontSize(fsLabel).TextColor(t.TextMuted)
		gui.Text(c, value).FontSize(fsBody).Font(monoFamily)
	})
}
