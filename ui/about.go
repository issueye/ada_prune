package ui

import (
	"fmt"
	"time"

	gui "github.com/egoist/mygo/ui"
)

// aboutPage shows build identity, runtime paths and the registered adapters.
func (s *uiState) aboutPage(c *gui.Context) {
	t := c.Theme()
	s.pageScroll(c, func() {
		s.errorLine(c)

		if s.twoColumn(c) {
			gui.Row(c).FillWidth().AlignItems(gui.Stretch).Gap(spM).Children(func() {
				gui.Column(c).Grow(1).Children(func() { s.aboutBuildCard(c) })
				gui.Column(c).Grow(1).Children(func() { s.aboutRuntimeCard(c) })
			})
		} else {
			s.aboutBuildCard(c)
			s.aboutRuntimeCard(c)
		}

		s.aboutAdaptersCard(c)
		_ = t
	})
}

// aboutBuildCard is the build identity: what this binary is, where its data
// lives, and the licence it ships under.
func (s *uiState) aboutBuildCard(c *gui.Context) {
	t := c.Theme()
	surface(c, func() {
		panelHeader(c, "AdaPrune", "本地 AI 网关", func() {
			tag(c, "v"+s.status2.Version, accentInk(t), accentWash(t))
		})
		gui.Column(c).FillWidth().Children(func() {
			rows := [][2]string{
				{"版本", s.status2.Version},
				{"数据目录", s.status2.DataDir},
				{"数据库", s.status2.DatabasePath},
				{"日志文件", s.status2.LogFile},
			}
			for i, pair := range rows {
				last := i == len(rows)-1
				r := dataRow(c, func() {
					gui.Text(c, pair[0]).FontSize(fsLabel).TextColor(t.TextMuted).Width(76)
					gui.Text(c, orDash(pair[1])).FontSize(fsLabel).Font(monoFamily).
						TextColor(textSecondary(t)).Grow(1).SingleLine().
						Tooltip(pair[1])
				})
				if last {
					r.BorderWidth(0)
				}
			}
		})
		panelFooter(c, "许可: MIT · Command Code 协议的派生声明见 NOTICE", nil)
	})
}

// aboutRuntimeCard is what the process is doing right now: uptime, the storage
// mode, the goroutines, and the rate-limit windows the router is holding.
func (s *uiState) aboutRuntimeCard(c *gui.Context) {
	t := c.Theme()
	surface(c, func() {
		panelHeader(c, "运行时", "", func() {
			statusBadge(c, t.Success, "运行中")
		})
		gui.Column(c).FillWidth().Children(func() {
			rows := [][3]string{
				{"运行时长", fmtUptime(s.status2.UptimeSec), ""},
				{"协程数", fmt.Sprintf("%d", s.status2.GoRoutines), ""},
				{"存储", storageLabel(s.status2.Degraded), storageLabel(s.status2.Degraded)},
				{"监听地址", s.endpoint(), s.endpoint()},
			}
			for i, row := range rows {
				last := i == len(rows)-1
				r := dataRow(c, func() {
					gui.Text(c, row[0]).FontSize(fsLabel).TextColor(t.TextMuted).Width(76)
					tone := textSecondary(t)
					if row[0] == "存储" && s.status2.Degraded {
						tone = t.Warning
					}
					gui.Text(c, row[1]).FontSize(fsLabel).Font(monoFamily).
						TextColor(tone).Grow(1).SingleLine().Tooltip(row[2])
				})
				if last {
					r.BorderWidth(0)
				}
			}
		})
		panelFooter(c,
			fmt.Sprintf("被限流窗口阻塞的凭据: %d", s.router().Windows().Len()), nil)
	})
}

// aboutAdaptersCard is the registered adapter registry: one row per adapter,
// its kind, and the capabilities the UI derives its whole navigation from.
func (s *uiState) aboutAdaptersCard(c *gui.Context) {
	t := c.Theme()
	surface(c, func() {
		panelHeader(c, "已注册适配器", "界面能力由适配器派生，而不是写死某个供应商", func() {
			countBadge(c, fmt.Sprintf("%d", len(s.adapters)))
		})
		if len(s.adapters) == 0 {
			panelBody(c, func() {
				emptyState(c, "没有适配器", "检查 provider 包的 init 注册")
			})
			return
		}
		gui.Column(c).FillWidth().Children(func() {
			for i, a := range s.adapters {
				last := i == len(s.adapters)-1
				r := dataRow(c, func() {
					gui.Text(c, a.Label).FontSize(fsBody).Bold().Width(140).SingleLine()
					gui.Text(c, string(a.Kind)).FontSize(fsMicro).Font(monoFamily).
						TextColor(t.TextMuted).Width(140).SingleLine()
					gui.Spacer(c)
					gui.Row(c).Gap(spXS).Wrap().Children(func() {
						if a.Capabilities.Fingerprint {
							tag(c, "指纹", accentInk(t), accentWash(t))
						}
						if a.Capabilities.AccountUsage {
							tag(c, "账号用量", accentInk(t), accentWash(t))
						}
						if a.Capabilities.ModelDiscovery {
							tag(c, "模型发现", t.TextMuted, t.SurfaceHover)
						}
						capChip(c, a.Capabilities.Stream, "流式")
						capChip(c, a.Capabilities.Tools, "工具")
						capChip(c, a.Capabilities.Vision, "视觉")
					})
				})
				if last {
					r.BorderWidth(0)
				}
			}
		})
	})
}

// formatTime renders a millisecond timestamp for table cells.
func formatTime(ts int64) string {
	if ts <= 0 {
		return "-"
	}
	return time.UnixMilli(ts).Format("01-02 15:04")
}
