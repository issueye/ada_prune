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

// dashboardPage is the landing page: the instrument band, the last day's
// traffic beside the health of every provider, then the recent calls beside
// where the service lives. Wide windows pair the cards two by two; a narrow one
// stacks them in the same reading order.
func (s *uiState) dashboardPage(c *gui.Context) {
	s.pageScroll(c, func() {
		s.errorLine(c)

		// First run: the three steps with their actions beat a lone empty
		// state, because the next move is a click instead of a direction.
		if len(s.providers) == 0 {
			s.onboardingLayout(c)
			return
		}
		// Setup is not done at step one: until a routable model and a
		// client key exist, the guide stays on top of the dashboard as a
		// progress card (dismissible for the session) instead of vanishing
		// the moment the first provider lands.
		if !s.onboardingDone() && !s.onboardingDismissed {
			s.onboardingGuideCard(c)
		}

		s.kpiBand(c)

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
}

// twoColumn reports whether the window fits the dashboard's side-by-side
// pairs. The 1000px slot is still single-column: with the open rail the left
// card was ~420px, too narrow for the recent table's six columns.
func (s *uiState) twoColumn(c *gui.Context) bool {
	w, _ := c.Size()
	return w >= 1100
}

// ---- KPI band ----

// kpiBand is the one-surface instrument band: five readings, hairline
// separators, tabular numerals, each compare line colored by its verdict.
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

// chartCard is the 24 hour traffic surface: title and legend in its header,
// the bars with hour ticks, and a footer that reads the window back.
func (s *uiState) chartCard(c *gui.Context) {
	surface(c, func() {
		panelHeader(c, "24 小时流量", "每小时请求与错误", func() {
			t := c.Theme()
			legendDot(c, t.Accent, "请求")
			legendDot(c, t.Danger, "错误")
		})
		panelBody(c, func() {
			s.chart(c)
		})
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
		emptyPanel(c, iconUsage(), "还没有请求", "数据面收到第一笔调用后这里就会有柱状图", nil)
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
				if height < 4 {
					height = 4
				}
				if point.Errors > 0 {
					// The error segment rides on top of the request volume.
					errHeight := height * float32(point.Errors) / float32(point.Requests)
					baseHeight := height - errHeight
					gui.Box(c).FillWidth().Height(errHeight).Radius(2).Background(t.Danger)
					if baseHeight > 0 {
						gui.Box(c).FillWidth().Height(baseHeight).Radius(2).
							Background(t.Accent)
					}
					return
				}
				gui.Box(c).FillWidth().Height(height).Radius(2).Background(t.Accent)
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
						FontSize(fsMicro).Font(monoFamily).TextColor(t.TextMuted)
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
		gui.Text(c, "合计 "+fmtInt(s.overview.Last24h.Total)).FontSize(fsLabel).
			Font(monoFamily).TextColor(textSecondary(t))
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
		gui.Text(c, "峰值 "+fmtInt(s.overview.Last24h.Peak)+" /h"+peakAt).FontSize(fsLabel).
			Font(monoFamily).TextColor(textSecondary(t))
		gui.Text(c, fmt.Sprintf("错误率 %.1f%%", errorRate)).FontSize(fsLabel).
			Font(monoFamily).TextColor(textSecondary(t))
		gui.Spacer(c)
		yesterday := s.dayBucket(yesterdayDay())
		if yesterday.Requests > 0 {
			change := (float64(s.overview.Last24h.Total) - float64(yesterday.Requests)) /
				float64(yesterday.Requests) * 100
			gui.Text(c, fmt.Sprintf("较昨日 %+.1f%%", change)).FontSize(fsLabel).
				Font(monoFamily).TextColor(textSecondary(t))
		}
	})
}

// ---- health ----

// healthCard is the 上游健康 surface: one row per provider with its credential
// and model counts, ending in the week's availability line.
func (s *uiState) healthCard(c *gui.Context) {
	t := c.Theme()
	models := int64(0)
	for _, p := range s.providers {
		models += p.ModelCount
	}
	surface(c, func() {
		panelHeader(c,
			"上游健康",
			fmt.Sprintf("%d 个上游 · %d 个模型", len(s.providers), models),
			func() {
				if linkButton(c, "管理").Clicked() {
					s.navigate("/providers")
				}
			})
		if len(s.providers) == 0 {
			panelBody(c, func() {
				emptyState(c, "还没有供应商", "到「供应商」页新建一个，或点右上角的「+ 新建供应商」")
			})
			return
		}
		gui.Column(c).FillWidth().Children(func() {
			for i, p := range s.providers {
				s.healthRow(c, i, p, i == len(s.providers)-1)
			}
		})

		// The availability line closes the surface under its own hairline.
		availability := 100.0
		total7d := int64(0)
		for _, r := range s.usageDaily.Rows {
			total7d += r.Requests
		}
		if total7d > 0 {
			availability = float64(total7d-s.failed7d) / float64(total7d) * 100
		}
		gui.Row(c).FillWidth().Padding(9, cardPadding).Gap(spS).
			BorderWidth(1, 0, 0, 0).AlignItems(gui.Center).Children(func() {
			gui.Text(c, "过去 7 天可用性").FontSize(fsLabel).TextColor(t.TextMuted)
			gui.Text(c, fmt.Sprintf("%.1f%%", availability)).FontSize(fsLabel).
				Font(monoFamily).TextColor(t.Success)
			gui.Spacer(c)
			gui.Text(c, fmtInt(s.failed7d)+" 次失败").FontSize(fsMicro).TextColor(t.TextMuted)
		})
	})
}

// healthRow is one provider's line: initials, then two lines — the name with
// its state beside it, and what the row is worth knowing underneath. The whole
// row opens the provider's page with it selected.
func (s *uiState) healthRow(c *gui.Context, index int, p admin.ProviderView, last bool) {
	t := c.Theme()
	row := gui.Row(c.Key(fmt.Sprintf("health-%d", p.ID))).FillWidth().
		Padding(rowPaddingV, cardPadding).Gap(spM).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border).
		AlignItems(gui.Center).Cursor(gui.CursorPointer)
	if last {
		row.BorderWidth(0)
	}
	if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		avatarBadge(c, p.Kind)
		gui.Column(c).Grow(1).Gap(1).Children(func() {
			gui.Row(c).Gap(spS).AlignItems(gui.Center).Children(func() {
				gui.Text(c, p.Name).FontSize(fsBody).Bold().SingleLine()
				healthPill(c, p)
			})
			gui.Text(c, strings.Join([]string{
				s.providerProtocolLabel(p),
				"凭据 " + fmtInt(p.ActiveCredentialCount) + "/" + fmtInt(p.CredentialCount),
				"模型 " + fmtInt(p.EnabledModelCount) + "/" + fmtInt(p.ModelCount),
				hostOf(p.BaseURL),
			}, " · ")).FontSize(fsMicro).TextColor(t.TextMuted).SingleLine()
		})
	})
	if row.Clicked() || row.Shortcut(0, gui.KeyEnter) || row.Shortcut(0, gui.KeySpace) {
		s.navigate("/providers")
		s.providerSel = index
	}
}

// healthPill is the provider's state: 正常 when routable, otherwise the reason.
func healthPill(c *gui.Context, p admin.ProviderView) {
	t := c.Theme()
	switch {
	case !p.Enabled:
		statusBadge(c, t.TextMuted, "已停用")
	case p.Routable:
		statusBadge(c, t.Success, "正常")
	default:
		statusBadge(c, t.Warning, routableReasonLabel(p.RoutableReason))
	}
}

// ---- recent ----

// recentCard is the 最近请求 surface: the last calls with their verdicts, and
// the link into the full log. Rows carry the model's display name over its
// public id, the same two-line reading the log table uses.
func (s *uiState) recentCard(c *gui.Context) {
	t := c.Theme()
	surface(c, func() {
		panelHeader(c, "最近请求", "", func() {
			if s.liveTail {
				statusBadge(c, t.Success, "实时尾巴 · 5 秒轮询")
			}
			if linkButton(c, "全部日志").Clicked() {
				s.navigate("/logs")
			}
		})

		rows := s.logs.Rows
		if len(rows) == 0 {
			panelBody(c, func() {
				emptyState(c, "还没有请求", "把下游工具的 Base URL 指向本服务即可")
			})
			return
		}
		previous := s.recentSel
		s.recentTable.Selected = &s.recentSel
		s.recentTable.Key = func(i int) any {
			if i >= 0 && i < len(rows) {
				return rows[i].ID
			}
			return i
		}
		// The table scrolls inside the surface; size it to a whole number of
		// 44px rows plus the 32px header. The old flat 260px cap cut the fifth
		// row in half (it was written for 38px rows) — never leave a partial
		// row as the last thing the card shows.
		const recentHeader, recentRow = 32, 44
		height := recentHeader + float32(len(rows))*recentRow
		if whole := float32(recentHeader + 5*recentRow); height > whole {
			height = whole
		}
		gui.Table(c, &s.recentTable, []gui.TableColumn{
			{Title: "时间", Width: 72},
			{Title: "模型", Width: 260},
			{Title: "状态", Width: 64},
			{Title: "TTFT", Width: 58, Align: gui.End},
			{Title: "耗时", Width: 58, Align: gui.End},
			{Title: "tok/s", Width: 58, Align: gui.End},
			{Title: "费用", Width: 62, Align: gui.End},
		}, len(rows), func(row, col int) {
			if row < 0 || row >= len(rows) {
				return
			}
			entry := rows[row]
			selected := row == s.recentSel
			primary, secondary := rowColors(c, selected)
			switch col {
			case 0:
				gui.Text(c, time.UnixMilli(entry.TS).Format("15:04:05")).FontSize(fsMicro).
					Font(monoFamily).TextColor(secondary)
			case 1:
				name := s.modelDisplayName(entry.Model)
				gui.Column(c).Gap(0).Children(func() {
					gui.Text(c, name).FontSize(fsBody).LineHeight(1.25).
						TextColor(primary).SingleLine().Tooltip(name)
					if name != entry.Model {
						gui.Text(c, entry.Model).FontSize(fsMicro).LineHeight(1.25).
							TextColor(secondary).SingleLine().Tooltip(entry.Model)
					}
				})
			case 2:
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
		}).Height(height)
		if s.recentSel != previous && s.recentSel >= 0 {
			s.navigate("/logs")
		}
	})
}

// ---- service info ----

// serviceCard is the 服务信息 surface: where the gateway listens, where the data
// lives, what the adapters can do.
func (s *uiState) serviceCard(c *gui.Context) {
	t := c.Theme()
	surface(c, func() {
		panelHeader(c, "服务信息", "", func() {
			tag(c, storageLabel(s.overview.Degraded), t.TextMuted, t.SurfaceHover)
		})
		panelBody(c, func() {
			s.serviceRow(c, "监听地址", s.endpoint(), "复制")
			s.serviceRow(c, "数据目录", s.overview.DataDir, "")
			s.serviceRow(c, "在途", fmt.Sprintf("当前 %s（上限见设置）", fmtInt(s.overview.Inflight)), "")
			s.serviceRow(c, "适配器",
				fmt.Sprintf("%d 个 · %s", len(s.adapters), s.adapterCapabilitySummary()), "")
			gui.Divider(c)
			if linkButton(c, "查看服务与日志").Clicked() {
				s.navigate("/logs")
			}
		})
	})
}

// serviceRow is one info line with an optional trailing action.
func (s *uiState) serviceRow(c *gui.Context, label, value, action string) {
	t := c.Theme()
	gui.Row(c).FillWidth().Gap(spM).AlignItems(gui.Center).Children(func() {
		gui.Text(c, label).FontSize(fsLabel).TextColor(t.TextMuted).Width(76).SingleLine()
		gui.Text(c, value).FontSize(fsLabel).Font(monoFamily).TextColor(textSecondary(t)).
			Grow(1).SingleLine().Tooltip(value)
		if action != "" {
			if linkButton(c, action).Clicked() {
				c.WriteClipboard(value)
				s.flash("已复制到剪贴板", false)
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
	return strings.Join(parts, " / ")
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

// onboardingProgress reports the three setup steps from the data the
// dashboard already carries: a provider, a routable model, a client key.
func (s *uiState) onboardingProgress() (hasProvider bool, routable int64, hasKey bool) {
	hasProvider = len(s.providers) > 0
	for _, m := range s.models {
		if m.Routable {
			routable++
		}
	}
	hasKey = len(s.clientKeys) > 0
	return hasProvider, routable, hasKey
}

// onboardingDone reports whether all three setup steps are complete; only
// then does the guide leave the dashboard for good.
func (s *uiState) onboardingDone() bool {
	hasProvider, routable, hasKey := s.onboardingProgress()
	return hasProvider && routable > 0 && hasKey
}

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

// onboardingGuideCard is the 三步把网关接上 surface: one numbered step per line,
// each with its own action. A step's action enables when its prerequisite is
// met, so the order the design draws is also the order the buttons allow.
func (s *uiState) onboardingGuideCard(c *gui.Context) {
	t := c.Theme()
	surface(c, func() {
		panelHeader(c, "三步把网关接上", "", func() {
			statusBadge(c, t.Warning, "等待接入")
			if len(s.providers) > 0 {
				if ghostButton(c, "稍后再说").Clicked() {
					s.onboardingDismissed = true
				}
			}
		})
		panelBody(c, func() {
			gui.Text(c, "网关已在 "+s.endpoint()+" 监听，数据目录已初始化。接上第一个上游后，"+
				"健康度与请求日志会自动出现。").FontSize(fsLabel).TextColor(t.TextMuted).
				LineHeight(1.5)
			gui.Divider(c)

			hasProvider, routable, hasKey := s.onboardingProgress()

			s.onboardingStep(c, 1, "接入一个上游", "从这里开始",
				"选择类型（API / 反代），填入基础地址与上游密钥。凭据会以加密形式写入本地数据库。",
				hasProvider, func() { s.openNewProvider() }, "+ 新建供应商", true)
			s.onboardingStep(c, 2, "添加模型", "",
				"从上游拉取目录，或手填对外 ID。可路由的模型才会出现在 /v1/models 里。",
				routable > 0, func() { s.openDiscover() }, "从上游拉取", hasProvider)
			s.onboardingStep(c, 3, "创建客户端密钥", "",
				"生成 sk-prune-*，把下游工具的 Base URL 指向网关。创建后会跳到密钥页显示明文提示条。",
				hasKey, func() { s.openKeyForm() }, "创建密钥", routable > 0)

			gui.Divider(c)
			done := 0
			for _, ok := range []bool{hasProvider, routable > 0, hasKey} {
				if ok {
					done++
				}
			}
			gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
				gui.Text(c, fmt.Sprintf("%d / 3", done)).FontSize(fsLabel).Font(monoFamily).
					TextColor(t.TextMuted)
				gui.Box(c).Width(180).Height(3).Radius(2).Background(t.Border).Children(func() {
					if done > 0 {
						gui.Box(c).Width(float32(done) / 3 * 180).Height(3).Radius(2).
							Background(t.Accent)
					}
				})
				gui.Text(c, "完成后总览会显示流量、错误与上游健康度").FontSize(fsMicro).
					TextColor(t.TextMuted)
			})
		})
	})
}

// onboardingStep draws one numbered step with its action; a step whose
// prerequisite is missing renders its button disabled with the reason nearby.
func (s *uiState) onboardingStep(c *gui.Context, n int, title, tagText, body string, done bool, action func(), label string, enabled bool) {
	t := c.Theme()
	gui.Row(c).FillWidth().Gap(spM).AlignItems(gui.Center).Padding(spXS, 0).Children(func() {
		mark := gui.Box(c).Size(24, 24).Radius(12).Center()
		if done {
			mark.Background(t.Success.Alpha(0.14)).Children(func() {
				gui.Icon(c, iconCheck()).FontSize(fsLabel).TextColor(t.Success).
					Label(title + "完成")
			})
		} else {
			mark.Background(accentWash(t)).Children(func() {
				gui.Text(c, strconv.Itoa(n)).FontSize(fsLabel).Bold().TextColor(accentInk(t))
			})
		}
		gui.Column(c).Grow(1).Gap(1).Children(func() {
			gui.Row(c).Gap(spS).AlignItems(gui.Center).Children(func() {
				gui.Text(c, title).FontSize(fsBody).Bold().SingleLine()
				if tagText != "" {
					statusBadge(c, accentInk(t), tagText)
				}
			})
			gui.Text(c, body).FontSize(fsMicro).TextColor(t.TextMuted).LineHeight(1.45)
		})
		if done {
			statusBadge(c, t.Success, "已完成")
			return
		}
		if enabled {
			if primaryIconButton(c, iconPlus(), label).Clicked() {
				action()
			}
		} else {
			secondaryButton(c, label).Disabled(true)
		}
	})
}

// onboardingSelfCheckCard is the 启动自检 surface: what the shell verified at
// boot, each line checkable, the failed ones in the warning tone.
func (s *uiState) onboardingSelfCheckCard(c *gui.Context) {
	t := c.Theme()
	surface(c, func() {
		tone, label := t.Success, "网关就绪"
		if s.overview.Degraded {
			tone, label = t.Warning, "存储降级"
		}
		panelHeader(c, "启动自检", "", func() {
			statusBadge(c, tone, label)
		})
		panelBody(c, func() {
			check := func(ok bool, name, value string, warn bool) {
				gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
					tone := t.Success
					if warn {
						tone = t.Warning
					}
					if ok {
						gui.Icon(c, iconCheck()).FontSize(fsMicro).TextColor(tone).
							Label(name + "通过")
					} else {
						gui.Icon(c, iconWarning()).FontSize(fsMicro).TextColor(tone).
							Label(name + "待办")
					}
					gui.Text(c, name).FontSize(fsLabel).Grow(1)
					gui.Text(c, value).FontSize(fsLabel).Font(monoFamily).
						TextColor(t.TextMuted).SingleLine()
				})
			}
			check(true, "监听地址", s.endpointHostPort(), false)
			check(!s.overview.Degraded, "存储", storageLabel(s.overview.Degraded), s.overview.Degraded)
			check(true, "适配器", fmt.Sprintf("%d 个已注册", len(s.adapters)), false)
			check(len(s.providers) > 0, "上游", fmt.Sprintf("%d 个 · 待接入", len(s.providers)),
				len(s.providers) == 0)

			gui.Divider(c)
			gui.Text(c, "网关可接受请求，但对任何 /v1 调用都会因为「没有可用上游」返回 400。").
				FontSize(fsMicro).TextColor(t.TextMuted).LineHeight(1.5)
		})
	})
}

// onboardingClientCard is the 客户端接入 surface: the base URL, the env lines an
// OpenAI-compatible tool needs, and the endpoints the gateway serves.
func (s *uiState) onboardingClientCard(c *gui.Context) {
	t := c.Theme()
	surface(c, func() {
		panelHeader(c, "客户端接入", "OpenAI 兼容工具直接可用", nil)
		panelBody(c, func() {
			gui.Row(c).FillWidth().Height(28).Padding(0, spM).Radius(5).
				Background(t.SurfaceHover).Border(1, t.Border).
				AlignItems(gui.Center).Children(func() {
				gui.Text(c, s.endpoint()+"/v1").FontSize(fsLabel).Font(monoFamily).
					Grow(1).SingleLine()
				if iconButton(c, iconCopy(), "复制地址").FontSize(fsMicro).Padding(1, 6).Clicked() {
					c.WriteClipboard(s.endpoint() + "/v1")
					s.flash("已复制到剪贴板", false)
				}
			})
			gui.Column(c).FillWidth().Padding(spM).Radius(6).Background(t.SurfaceHover).
				Gap(2).Children(func() {
				gui.Text(c, "OPENAI_BASE_URL="+s.endpoint()+"/v1").FontSize(fsMicro).
					Font(monoFamily).SingleLine()
				gui.Text(c, "OPENAI_API_KEY=<创建密钥后自动生成>").FontSize(fsMicro).
					Font(monoFamily).SingleLine()
				gui.Text(c, "OPENAI_MODEL=prune/coding-primary").FontSize(fsMicro).
					Font(monoFamily).SingleLine()
			})
			gui.Text(c, "密钥创建后会自动填充。模型 ID 需先在「模型」页确认可路由。").
				FontSize(fsMicro).TextColor(t.TextMuted).LineHeight(1.45)
			gui.Divider(c)
			if len(s.endpoints) == 0 {
				emptyState(c, "还没有端点", "内置的三条端点始终可用")
				return
			}
			for i, ep := range s.endpoints {
				gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
					gui.Icon(c, iconCheck()).FontSize(fsMicro).TextColor(t.Success).
						Label(ep.Path + "可用")
					gui.Text(c, ep.Name).FontSize(fsLabel).Grow(1).SingleLine()
					gui.Text(c, ep.Path).FontSize(fsMicro).Font(monoFamily).
						TextColor(t.TextMuted).SingleLine()
				})
				_ = i
			}
		})
	})
}
