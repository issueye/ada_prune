package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	gui "github.com/egoist/mygo/ui"
	"github.com/learningdog1/ada_prune/internal/admin"
	"github.com/learningdog1/ada_prune/internal/store"
)

// dashboardPage is the landing page: the instrument strip, the last day's
// traffic beside the health of every provider, then the recent calls beside
// where the service lives.
func (s *uiState) dashboardPage(c *gui.Context) {
	gui.Scroll(c).Grow(1).FillWidth().Children(func() {
		gui.Column(c).FillWidth().Padding(32, spL, spL, 32).Gap(spM).Children(func() {
			s.errorLine(c)

			// First run: the three steps with their actions beat a lone empty
			// state, because the next move is a click instead of a direction.
			if len(s.providers) == 0 {
				s.onboardingLayout(c)
				return
			}

			s.kpiBand(c)

			// Wide windows pair the chart with the health card; a narrow one
			// stacks them in the same order.
			if s.twoColumn(c) {
				gui.Row(c).FillWidth().AlignItems(gui.Stretch).Gap(spM).Children(func() {
					gui.Column(c).Grow(3).Children(func() { s.chartCard(c) })
					gui.Column(c).Grow(2).Children(func() { s.healthCard(c) })
				})
				gui.Row(c).FillWidth().AlignItems(gui.Stretch).Gap(spM).Children(func() {
					gui.Column(c).Grow(3).Children(func() { s.recentCard(c) })
					gui.Column(c).Grow(2).Children(func() { s.serviceCard(c) })
				})
				return
			}
			s.chartCard(c)
			s.healthCard(c)
			s.recentCard(c)
			s.serviceCard(c)
		})
	})
}

// twoColumn reports whether the window fits the dashboard's side-by-side
// pairs. The threshold matches the wrapped KPI band's breakpoint.
func (s *uiState) twoColumn(c *gui.Context) bool {
	w, _ := c.Size()
	return w >= 1000
}

// ---- KPI band ----

// kpiBand is the one-surface instrument strip: five readings, hairline
// separators, mono numerals, each compare line colored by its verdict.
func (s *uiState) kpiBand(c *gui.Context) {
	yesterday := s.dayBucket(yesterdayDay())
	cells := []kpiCell{
		s.deltaCell("今日请求", strconv.FormatInt(s.overview.Today.Requests, 10), "",
			float64(s.overview.Today.Requests), float64(yesterday.Requests), true, ""),
		{Label: "成功率", Value: percent(s.overview.Today.SuccessRate), Hint: "今日完成 " +
			fmtInt(s.overview.Today.Requests-s.overview.Today.Errors) + " 次"},
		s.tokensCell("输入 TOKEN", s.overview.Today.InputTokens, yesterday.InputTokens),
		s.tokensCell("输出 TOKEN", s.overview.Today.OutputTokens, yesterday.OutputTokens),
		s.deltaCell("费用 · USD", "$"+fmtMoney(s.overview.Today.Cost), "",
			s.overview.Today.Cost, yesterday.Cost, false, ""),
	}
	kpiStrip(c, cells)
}

// deltaCell builds one reading with a percent compare line. upIsGood decides
// the verdict color: more traffic reads success, more spend reads danger.
func (s *uiState) deltaCell(label, value, unit string, cur, prev float64, upIsGood bool, hint string) kpiCell {
	cell := kpiCell{Label: label, Value: value, Unit: unit, Hint: hint}
	if prev > 0 {
		change := (cur - prev) / prev * 100
		switch {
		case change >= 0.05:
			cell.Delta = fmt.Sprintf("↗ %.1f%% 对比昨日", change)
			cell.DeltaGood = upIsGood
		case change <= -0.05:
			cell.Delta = fmt.Sprintf("↓ %.1f%% 对比昨日", -change)
			cell.DeltaGood = !upIsGood
		default:
			cell.Delta = "与昨日持平"
			cell.DeltaNeutral = true
		}
		return cell
	}
	if cur > 0 && prev == 0 {
		cell.Delta = "昨日无数据"
		cell.DeltaNeutral = true
	}
	return cell
}

// tokensCell is a token reading whose value splits into numeral and unit, the
// way the spec renders 8.72 with a small M beside it.
func (s *uiState) tokensCell(label string, cur, prev int64) kpiCell {
	value, unit := fmtTokensParts(cur)
	cell := kpiCell{Label: label, Value: value, Unit: unit}
	if prev > 0 {
		change := (float64(cur) - float64(prev)) / float64(prev) * 100
		switch {
		case change >= 0.05:
			cell.Delta = fmt.Sprintf("↗ %.1f%% 对比昨日", change)
			cell.DeltaGood = true
		case change <= -0.05:
			cell.Delta = fmt.Sprintf("↓ %.1f%% 对比昨日", -change)
		default:
			cell.Delta = "与昨日持平"
			cell.DeltaNeutral = true
		}
	}
	return cell
}

// dayBucket returns the usage row of one day from the dashboard's daily
// window, empty when the day has no rows.
func (s *uiState) dayBucket(day string) store.UsageRow {
	for _, r := range s.usageDaily.Rows {
		if r.Day == day {
			return r
		}
	}
	return store.UsageRow{}
}

// yesterdayDay is yesterday's local calendar day, the bucket the compare lines
// read. Local — not UTC — because overview.Today counts from local midnight.
func yesterdayDay() string {
	return time.Now().AddDate(0, 0, -1).Format("2006-01-02")
}

// ---- chart ----

// chartCard is the 24 hour traffic card: title, legend, the bars with hour
// ticks, and the footer that reads the window back.
func (s *uiState) chartCard(c *gui.Context) {
	t := c.Theme()
	card(c, func() {
		gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
			gui.Text(c, "24 小时流量").FontSize(fsCard).Bold()
			gui.Text(c, "每小时请求与错误").FontSize(fsLabel).TextColor(t.TextMuted)
			gui.Spacer(c)
			legendDot(c, t.Accent, "请求")
			legendDot(c, t.Danger, "错误")
		})
		s.chart(c)
	})
}

// chart draws the rolling 24 hour request bars. Errors stack at the top of
// each bar in the danger tone, and every bar reads itself out on hover, so a
// spike can be traced to an hour without opening the log. Hour ticks mark the
// bottom at six-hour steps, the way the design's axis reads.
func (s *uiState) chart(c *gui.Context) {
	t := c.Theme()
	points := s.overview.Last24h.Points
	if len(points) == 0 {
		emptyState(c, "还没有请求", "数据面收到第一笔调用后这里就会有柱状图")
		return
	}
	peak := s.overview.Last24h.Peak
	if peak <= 0 {
		peak = 1
	}

	// Each bucket is a column that pushes its bar to the bottom, so a bar's
	// baseline stays put no matter how short the row of bars is.
	gui.Row(c).FillWidth().Height(104).Gap(3).AlignItems(gui.Stretch).Children(func() {
		for _, point := range points {
			point := point
			label := fmt.Sprintf("%s · 请求 %d · 错误 %d · $%s",
				time.UnixMilli(point.TS).Format("15:04"),
				point.Requests, point.Errors, fmtMoney(point.Cost))
			col := gui.Column(c).Grow(1).Justify(gui.End)
			col.Children(func() {
				if point.Requests == 0 {
					// An empty hour still gets a baseline tick, or the chart looks
					// like it is missing data instead of showing a quiet hour.
					gui.Box(c).FillWidth().Height(3).Radius(2).Background(t.Border)
					return
				}
				height := float32(point.Requests) / float32(peak) * 96
				if point.Errors > 0 {
					// The error segment rides on top of the request volume.
					errHeight := height * float32(point.Errors) / float32(point.Requests)
					baseHeight := height - errHeight
					gui.Box(c).FillWidth().Height(errHeight).Radius(2).Background(t.Danger)
					if baseHeight > 0 {
						gui.Box(c).FillWidth().Height(baseHeight).Radius(2).
							Background(t.Accent.Alpha(0.55))
					}
					return
				}
				bar := gui.Box(c).FillWidth().Radius(3)
				if float32(point.Requests)/float32(peak) > 0.9 {
					bar.Height(height).Background(t.Accent)
				} else {
					bar.Height(height).Background(t.Accent.Alpha(0.55))
				}
			})
			col.Tooltip(label)
		}
	})

	// Hour ticks: every sixth bucket gets its label under the axis. The label
	// is the bare hour — a full HH:MM does not fit a bucket's width.
	gui.Row(c).FillWidth().Gap(3).Children(func() {
		for i, point := range points {
			gui.Column(c).Grow(1).Children(func() {
				if i%6 == 0 {
					gui.Text(c, time.UnixMilli(point.TS).Format("15")).
						FontSize(fsLabel).Font(monoFamily).TextColor(c.Theme().TextMuted)
				}
			})
		}
	})

	errorRate := 0.0
	if s.overview.Last24h.Total > 0 {
		errors := int64(0)
		for _, point := range points {
			errors += point.Errors
		}
		errorRate = float64(errors) / float64(s.overview.Last24h.Total) * 100
	}
	gui.Row(c).FillWidth().Gap(spL).AlignItems(gui.Center).Children(func() {
		gui.Text(c, "合计 "+fmtInt(s.overview.Last24h.Total)).FontSize(fsBody).Font(monoFamily).
			TextColor(c.Theme().TextMuted)
		peakAt := ""
		if len(points) > 0 {
			best := points[0]
			for _, point := range points {
				if point.Requests > best.Requests {
					best = point
				}
			}
			peakAt = "（" + time.UnixMilli(best.TS).Format("15:04") + "）"
		}
		gui.Text(c, "峰值 "+fmtInt(s.overview.Last24h.Peak)+" /h"+peakAt).FontSize(fsBody).
			Font(monoFamily).TextColor(c.Theme().TextMuted)
		gui.Text(c, fmt.Sprintf("错误率 %.1f%%", errorRate)).FontSize(fsBody).Font(monoFamily).
			TextColor(c.Theme().TextMuted)
		gui.Spacer(c)
		yesterday := s.dayBucket(yesterdayDay())
		if yesterday.Requests > 0 {
			change := (float64(s.overview.Last24h.Total) - float64(yesterday.Requests)) /
				float64(yesterday.Requests) * 100
			gui.Text(c, fmt.Sprintf("较昨日 %+.1f%%", change)).FontSize(fsBody).Font(monoFamily).
				TextColor(c.Theme().TextMuted)
		}
	})
}

// ---- health ----

// healthCard is the 上游健康 card: one row per provider with its credential
// and model meters, ending in the week's availability line.
func (s *uiState) healthCard(c *gui.Context) {
	t := c.Theme()
	card(c, func() {
		models := int64(0)
		for _, p := range s.providers {
			models += p.ModelCount
		}
		gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
			gui.Text(c, "上游健康").FontSize(fsCard).Bold()
			gui.Text(c, fmt.Sprintf("%d 个上游 · %d 个模型", len(s.providers), models)).
				FontSize(fsLabel).TextColor(t.TextMuted)
			gui.Spacer(c)
			if linkButton(c, "管理").Clicked() {
				s.navigate("/providers")
			}
		})
		gui.Divider(c)

		if len(s.providers) == 0 {
			emptyState(c, "还没有供应商", "到「供应商」页新建一个，或点右上角的新建供应商")
			return
		}
		gui.Column(c).FillWidth().Gap(spM).Children(func() {
			for _, p := range s.providers {
				s.healthRow(c, p)
			}
		})

		gui.Divider(c)
		availability := 100.0
		total7d := int64(0)
		for _, r := range s.usageDaily.Rows {
			total7d += r.Requests
		}
		if total7d > 0 {
			availability = float64(total7d-s.failed7d) / float64(total7d) * 100
		}
		gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
			gui.Text(c, "过去 7 天可用性").FontSize(fsBody).TextColor(t.TextMuted)
			gui.Text(c, fmt.Sprintf("%.1f%%", availability)).FontSize(fsBody).Font(monoFamily).
				TextColor(t.Success)
			gui.Spacer(c)
			gui.Text(c, fmtInt(s.failed7d)+" 次失败").FontSize(fsLabel).TextColor(t.TextMuted)
		})
	})
}

// healthRow is one provider's line: initials, name, protocol and host, the
// credential and model meters, and the state pill. The whole row opens the
// provider's page with it selected.
func (s *uiState) healthRow(c *gui.Context, p admin.ProviderView) {
	t := c.Theme()
	row := gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).
		Cursor(gui.CursorPointer)
	if row.Hovered() {
		row.Background(t.SurfaceHover).Radius(8)
	}
	row.Children(func() {
		avatarBadge(c, p.Kind)
		gui.Column(c).Width(150).Gap(1).Children(func() {
			gui.Text(c, p.Name).FontSize(fsBody).SingleLine()
			gui.Text(c, s.providerProtocolLabel(p)+" · "+hostOf(p.BaseURL)).FontSize(fsLabel).
				TextColor(t.TextMuted).SingleLine()
		})
		gui.Spacer(c)
		meterRow(c, "凭据 "+fmtInt(p.ActiveCredentialCount)+"/"+fmtInt(p.CredentialCount),
			p.ActiveCredentialCount, p.CredentialCount)
		meterRow(c, "模型 "+fmtInt(p.EnabledModelCount)+"/"+fmtInt(p.ModelCount),
			p.EnabledModelCount, p.ModelCount)
		gui.Row(c).Width(90).Justify(gui.End).Children(func() {
			healthPill(c, p)
		})
	})
	if row.Clicked() {
		index := 0
		for i, listed := range s.providers {
			if listed.ID == p.ID {
				index = i
				break
			}
		}
		s.navigate("/providers")
		s.providerSel = index
	}
}

// healthPill is the provider's state: 正常 when routable, otherwise the reason.
func healthPill(c *gui.Context, p admin.ProviderView) {
	t := c.Theme()
	switch {
	case !p.Enabled:
		pill(c, "已停用", t.TextMuted, t.TextMuted.Alpha(0.1))
	case p.Routable:
		pill(c, "正常", t.Success, t.Success.Alpha(0.12))
	default:
		pill(c, routableReasonLabel(p.RoutableReason), t.Warning, t.Warning.Alpha(0.12))
	}
}

// linkButton is a quiet in-page link: accent text with a chevron. The text
// itself is the accessible name, so the chevron stays unlabeled.
func linkButton(c *gui.Context, label string) gui.Element {
	t := c.Theme()
	b := gui.Row(c).Gap(2).AlignItems(gui.Center).Padding(2, 6).Radius(5).
		Cursor(gui.CursorPointer)
	b.Children(func() {
		gui.Text(c, label).FontSize(fsBody).TextColor(t.Accent)
		gui.Icon(c, iconChevronRight()).FontSize(10).TextColor(t.Accent)
	})
	return b
}

// ---- recent ----

// recentCard is the 最近请求 card: the last calls with their verdicts, and the
// link into the full log.
func (s *uiState) recentCard(c *gui.Context) {
	t := c.Theme()
	card(c, func() {
		gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
			gui.Text(c, "最近请求").FontSize(fsCard).Bold()
			gui.Spacer(c)
			if s.liveTail {
				pill(c, "实时尾已 · 5 秒轮询", t.Success, t.Success.Alpha(0.12))
			}
			if linkButton(c, "全部日志").Clicked() {
				s.navigate("/logs")
			}
		})
		gui.Divider(c)

		rows := s.logs.Rows
		if len(rows) == 0 {
			emptyState(c, "还没有请求", "把下游工具的 Base URL 指向本服务即可")
			return
		}
		header := gui.Row(c).FillWidth().Padding(spXS, 0).Gap(spM).Children(func() {
			gui.Text(c, "时间").FontSize(fsLabel).TextColor(t.TextMuted).Width(70)
			gui.Text(c, "对外模型").FontSize(fsLabel).TextColor(t.TextMuted).Grow(1)
			gui.Text(c, "状态").FontSize(fsLabel).TextColor(t.TextMuted).Width(56)
			gui.Text(c, "TTFT").FontSize(fsLabel).TextColor(t.TextMuted).Width(64)
			gui.Text(c, "耗时").FontSize(fsLabel).TextColor(t.TextMuted).Width(64)
			gui.Text(c, "费用").FontSize(fsLabel).TextColor(t.TextMuted).Width(70)
		})
		_ = header
		for _, entry := range rows {
			entry := entry
			row := gui.Row(c).FillWidth().Padding(spXS, 0).Gap(spM).AlignItems(gui.Center).
				Cursor(gui.CursorPointer)
			if row.Hovered() {
				row.Background(t.SurfaceHover).Radius(8)
			}
			row.Children(func() {
				gui.Text(c, time.UnixMilli(entry.TS).Format("15:04:05")).FontSize(fsBody).
					Font(monoFamily).TextColor(t.TextMuted).Width(70)
				gui.Text(c, entry.Model).FontSize(fsBody).Grow(1).SingleLine()
				gui.Row(c).Width(56).Children(func() {
					statusPillCode(c, entry.StatusCode, false)
				})
				gui.Text(c, fmtDuration(entry.TTFTMs)).FontSize(fsBody).Font(monoFamily).
					TextColor(t.TextMuted).Width(64)
				gui.Text(c, fmtDuration(entry.DurationMs)).FontSize(fsBody).Font(monoFamily).
					TextColor(t.TextMuted).Width(64)
				gui.Text(c, "$"+fmtMoney(entry.Cost)).FontSize(fsBody).Font(monoFamily).
					TextColor(t.TextMuted).Width(70)
			})
			if row.Clicked() {
				s.navigate("/logs")
			}
		}
	})
}

// ---- service info ----

// serviceCard is the 服务信息 card: where the gateway listens, where the data
// lives, what the adapters can do.
func (s *uiState) serviceCard(c *gui.Context) {
	t := c.Theme()
	card(c, func() {
		gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
			gui.Text(c, "服务信息").FontSize(fsCard).Bold()
			gui.Spacer(c)
			pill(c, storageLabel(s.overview.Degraded), t.TextMuted, t.TextMuted.Alpha(0.1))
		})
		gui.Divider(c)

		s.serviceRow(c, "监听地址", s.endpoint(), "复制", func(c *gui.Context) {
			c.WriteClipboard(s.endpoint())
			s.flash("已复制到剪贴板", false)
		})
		s.serviceRow(c, "数据目录", s.overview.DataDir, "", nil)
		s.serviceRow(c, "在途", fmt.Sprintf("当前 %s（上限见设置）", fmtInt(s.overview.Inflight)), "", nil)

		caps := s.adapterCapabilitySummary()
		s.serviceRow(c, "适配器", fmt.Sprintf("%d 个 · %s", len(s.adapters), caps), "", nil)

		gui.Divider(c)
		if linkButton(c, "查看服务与日志").Clicked() {
			s.navigate("/logs")
		}
	})
}

// serviceRow is one info line with an optional trailing action.
func (s *uiState) serviceRow(c *gui.Context, label, value, action string, fn func(*gui.Context)) {
	t := c.Theme()
	gui.Row(c).FillWidth().Gap(spM).AlignItems(gui.Center).Children(func() {
		gui.Text(c, label).FontSize(fsBody).TextColor(t.TextMuted).Width(90)
		gui.Text(c, value).FontSize(fsBody).Font(monoFamily).Grow(1).SingleLine().Tooltip(value)
		if action != "" {
			if linkButton(c, action).Clicked() && fn != nil {
				fn(c)
			}
		}
	})
}

// adapterCapabilitySummary lists which of the three headline capabilities the
// registered adapters cover, the way the design's 服务信息 reads.
func (s *uiState) adapterCapabilitySummary() string {
	stream, tools, vision := false, false, false
	for _, d := range s.adapters {
		stream = stream || d.Capabilities.Stream
		tools = tools || d.Capabilities.Tools
		vision = vision || d.Capabilities.Vision
	}
	var parts []string
	if stream {
		parts = append(parts, "流式")
	}
	if tools {
		parts = append(parts, "工具")
	}
	if vision {
		parts = append(parts, "视觉")
	}
	if len(parts) == 0 {
		return "基础转发"
	}
	out := parts[0]
	for _, p := range parts[1:] {
		out += " / " + p
	}
	return out
}

// hostOf reduces a base URL to its host:port, the way the health rows read.
func hostOf(baseURL string) string {
	v := strings.TrimPrefix(strings.TrimPrefix(baseURL, "https://"), "http://")
	if i := strings.Index(v, "/"); i > 0 {
		v = v[:i]
	}
	return v
}

// ---- first run ----

// onboardingLayout is the first-run screen: the three-step guide on the left,
// the startup self-check and the client's接入 block on the right. A narrow
// window stacks them in the same order.
func (s *uiState) onboardingLayout(c *gui.Context) {
	if s.twoColumn(c) {
		gui.Row(c).FillWidth().AlignItems(gui.Stretch).Gap(spM).Children(func() {
			gui.Column(c).Grow(3).Children(func() { s.onboardingGuideCard(c) })
			gui.Column(c).Grow(2).Gap(spM).Children(func() {
				s.onboardingSelfCheckCard(c)
				s.onboardingClientCard(c)
			})
		})
		return
	}
	s.onboardingGuideCard(c)
	s.onboardingSelfCheckCard(c)
	s.onboardingClientCard(c)
}

// onboardingGuideCard is the 三步把网关接上 card: one numbered step per line,
// each with its own action. A step's action enables when its prerequisite is
// met, so the order the design draws is also the order the buttons allow.
func (s *uiState) onboardingGuideCard(c *gui.Context) {
	t := c.Theme()
	card(c, func() {
		gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
			gui.Text(c, "三步把网关接上").FontSize(fsSection).Bold()
			gui.Spacer(c)
			pill(c, "等待接入", t.Warning, t.Warning.Alpha(0.12))
		})
		gui.Text(c, "网关已在 "+s.endpoint()+" 监听，数据目录已初始化。接上第一个上游后，"+
			"健康度与请求日志会自动出现。").FontSize(fsBody).TextColor(t.TextMuted)
		gui.Divider(c)

		hasProvider := len(s.providers) > 0
		routable := int64(0)
		for _, m := range s.models {
			if m.Routable {
				routable++
			}
		}
		hasKey := len(s.clientKeys) > 0

		s.onboardingStep(c, 1, "接入一个上游", "从这里开始",
			"选择类型（API / 反代），填入基础地址与上游密钥。凭据会以加密形式写入本地数据库。",
			hasProvider, func() { s.openNewProvider() }, "+ 新建供应商", true)
		s.onboardingStep(c, 2, "添加模型", "",
			"从上游拉取目录，或手填对外 ID。可路由的模型才会出现在 /v1/models 里。",
			routable > 0, func() { s.openDiscover() }, "从上游拉取", hasProvider)
		s.onboardingStep(c, 3, "创建客户端密钥", "",
			"生成 sk-prune-*，把下游工具的 Base URL 指向网关。明文只显示一次。",
			hasKey, func() { s.openKeyForm() }, "创建密钥", routable > 0)

		gui.Divider(c)
		done := 0
		for _, ok := range []bool{hasProvider, routable > 0, hasKey} {
			if ok {
				done++
			}
		}
		gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
			gui.Text(c, fmt.Sprintf("%d / 3", done)).FontSize(fsBody).Font(monoFamily).
				TextColor(t.TextMuted)
			gui.Box(c).FillWidth().Height(4).Radius(2).Background(t.Border).Children(func() {
				if done > 0 {
					gui.Box(c).Width(float32(done) / 3 * 220).Height(4).Radius(2).Background(t.Accent)
				}
			})
			gui.Text(c, "完成后总览会显示流量、错误与上游健康度").FontSize(fsLabel).
				TextColor(t.TextMuted)
		})
	})
}

// onboardingStep draws one numbered step with its action; a step whose
// prerequisite is missing renders its button disabled with the reason nearby.
func (s *uiState) onboardingStep(c *gui.Context, n int, title, tag, body string, done bool, action func(), label string, enabled bool) {
	t := c.Theme()
	gui.Row(c).FillWidth().Gap(spM).AlignItems(gui.Center).Padding(spS, 0).Children(func() {
		mark := gui.Box(c).Size(26, 26).Radius(13).Center()
		if done {
			mark.Background(t.Success.Alpha(0.14)).Children(func() {
				gui.Icon(c, iconCheck()).FontSize(13).TextColor(t.Success).Label(title + "完成")
			})
		} else {
			mark.Background(t.Accent.Alpha(0.12)).Children(func() {
				gui.Text(c, strconv.Itoa(n)).FontSize(fsBody).Bold().TextColor(t.Accent)
			})
		}
		gui.Column(c).Grow(1).Gap(2).Children(func() {
			gui.Row(c).Gap(spS).AlignItems(gui.Center).Children(func() {
				gui.Text(c, title).FontSize(fsBody).Bold()
				if tag != "" {
					pill(c, tag, t.Accent, t.Accent.Alpha(0.12))
				}
			})
			gui.Text(c, body).FontSize(fsLabel).TextColor(t.TextMuted)
		})
		if done {
			gui.Text(c, "已完成").FontSize(fsBody).TextColor(t.Success)
			return
		}
		if enabled {
			if primaryIconButton(c, iconPlus(), label).Clicked() {
				action()
			}
		} else {
			gui.Button(c, label).Disabled(true)
		}
	})
}

// onboardingSelfCheckCard is the 启动自检 card: what the shell verified at
// boot, each line checkable, the failed ones in the warning tone.
func (s *uiState) onboardingSelfCheckCard(c *gui.Context) {
	t := c.Theme()
	card(c, func() {
		gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
			gui.Text(c, "启动自检").FontSize(fsCard).Bold()
			gui.Spacer(c)
			tone := t.Success
			label := "网关就绪"
			if s.overview.Degraded {
				tone = t.Warning
				label = "存储降级"
			}
			pill(c, label, tone, tone.Alpha(0.12))
		})
		gui.Divider(c)

		check := func(ok bool, label, value string, warn bool) {
			gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
				tone := t.Success
				if warn {
					tone = t.Warning
				}
				if ok {
					gui.Icon(c, iconCheck()).FontSize(12).TextColor(tone).Label(label + "通过")
				} else {
					gui.Icon(c, iconWarning()).FontSize(12).TextColor(tone).Label(label + "待办")
				}
				gui.Text(c, label).FontSize(fsBody).Grow(1)
				gui.Text(c, value).FontSize(fsBody).Font(monoFamily).TextColor(t.TextMuted).SingleLine()
			})
		}
		check(true, "监听地址", s.endpointHostPort(), false)
		check(!s.overview.Degraded, "存储", storageLabel(s.overview.Degraded), s.overview.Degraded)
		check(true, "适配器", fmt.Sprintf("%d 个已注册", len(s.adapters)), false)
		check(len(s.providers) > 0, "上游", fmt.Sprintf("%d 个 · 待接入", len(s.providers)), len(s.providers) == 0)

		gui.Divider(c)
		gui.Text(c, "网关可接受请求，但对任何 /v1 调用都会因为「没有可用上游」返回 400。").
			FontSize(fsLabel).TextColor(t.TextMuted)
	})
}

// onboardingClientCard is the 客户端接入 card: the base URL, the env lines an
// OpenAI-compatible tool needs, and the endpoints the gateway serves.
func (s *uiState) onboardingClientCard(c *gui.Context) {
	t := c.Theme()
	panel(c, "客户端接入 · OpenAI 兼容工具直接可用", func() {
		gui.Row(c).FillWidth().Height(28).Padding(0, spM).Radius(6).
			Background(t.Background).Border(1, t.Border).AlignItems(gui.Center).Children(func() {
			gui.Text(c, s.endpoint()+"/v1").FontSize(fsBody).Font(monoFamily).Grow(1).SingleLine()
			if iconButton(c, iconCopy(), "复制地址").FontSize(10).Padding(1, 6).Clicked() {
				c.WriteClipboard(s.endpoint() + "/v1")
				s.flash("已复制到剪贴板", false)
			}
		})
		gui.Column(c).FillWidth().Padding(spM).Radius(8).Background(t.Background).Gap(2).Children(func() {
			gui.Text(c, "OPENAI_BASE_URL="+s.endpoint()+"/v1").FontSize(fsBody).Font(monoFamily)
			gui.Text(c, "OPENAI_API_KEY=<创建密钥后自动生成>").FontSize(fsBody).Font(monoFamily)
			gui.Text(c, "OPENAI_MODEL=prune/coding-primary").FontSize(fsBody).Font(monoFamily)
		})
		gui.Text(c, "密钥创建后会自动填充。模型 ID 需先在「模型」页确认可路由。").
			FontSize(fsLabel).TextColor(t.TextMuted)
		gui.Divider(c)
		for _, ep := range s.endpoints {
			gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
				gui.Icon(c, iconCheck()).FontSize(11).TextColor(t.Success).Label(ep.Path + "可用")
				gui.Text(c, ep.Name).FontSize(fsBody).Grow(1)
				gui.Text(c, ep.Path).FontSize(fsBody).Font(monoFamily).TextColor(t.TextMuted).SingleLine()
			})
		}
	})
}
