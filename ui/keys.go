package ui

import (
	"fmt"
	"time"

	gui "github.com/egoist/mygo/ui"
	"github.com/learningdog1/ada_prune/internal/store"
)

// keysPage manages downstream keys: the one-time plaintext banner, the pool
// table with its quota meters, and the接入 block a client copies.
func (s *uiState) keysPage(c *gui.Context) {
	gui.Scroll(c).Grow(1).FillWidth().Children(func() {
		gui.Column(c).FillWidth().Padding(32, spL, spL, 32).Gap(spM).Children(func() {
			s.errorLine(c)

			// The one-time plaintext: a full-width banner, because a thin line
			// inside a form reads as dismissible noise rather than the one
			// chance to copy the secret.
			if s.createdToken != "" {
				s.oneTimeBanner(c)
			}

			rows := s.clientKeys
			if len(rows) == 0 {
				card(c, func() {
					emptyStateAction(c, "还没有客户端密钥", "下游工具用 sk-prune-* 作为 Bearer token", func() {
						if primaryIconButton(c, iconPlus(), "新建客户端密钥").Clicked() {
							s.openKeyForm()
						}
					})
				})
			} else {
				s.keyTableCard(c, rows)
			}

			// The接入 block and the plaintext boundary sit side by side; a
			// narrow window stacks them.
			widePair := false
			if w, _ := c.Size(); w >= 1000 {
				widePair = true
			}
			gui.Row(c).FillWidth().AlignItems(gui.Stretch).Gap(spM).Children(func() {
				gui.Column(c).Grow(1).Children(func() { s.keyDialInCard(c) })
				if widePair {
					gui.Column(c).Width(340).Children(func() { s.keyBoundaryCard(c) })
				}
			})
			if !widePair {
				gui.Row(c).FillWidth().Children(func() {
					gui.Column(c).FillWidth().Children(func() { s.keyBoundaryCard(c) })
				})
			}
		})
	})
}

// keyTableCard is the key pool's table: header with its counts, the rows with
// their quota meters, and the rotation note under the table.
func (s *uiState) keyTableCard(c *gui.Context, rows []store.ClientKey) {
	t := c.Theme()
	enabled, expired, disabled := keyCounts(rows)
	card(c, func() {
		gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
			gui.Text(c, "客户端密钥").FontSize(fsCard).Bold()
			gui.Text(c, fmt.Sprintf("%d 个启用 · %d 过期 · %d 停用", enabled, expired, disabled)).
				FontSize(fsLabel).TextColor(t.TextMuted).SingleLine()
			gui.Spacer(c)
		})
		gui.Divider(c)

		s.keyTable.Selected = &s.keySel
		s.keyTable.Key = func(i int) any {
			if i >= 0 && i < len(rows) {
				return rows[i].ID
			}
			return i
		}
		compact := false
		if w, _ := c.Size(); w < 1114 {
			// The full eight-column set needs ~818 DIPs of table; below this
			// width it would clip the fixed action column, so the table keeps
			// the identity, verdict and quota columns.
			compact = true
		}
		cols := []gui.TableColumn{
			// 名称 shares the room the others leave, so the fixed 操作 column
			// stays pinned to the card's right edge at any window width.
			{Title: "名称"},
			{Title: "前缀", Width: 150},
			{Title: "状态", Width: 84},
			{Title: "允许模型", Width: 90},
			{Title: "额度（已用 / 上限）", Width: 190},
			{Title: "最近使用", Width: 90},
			{Title: "过期", Width: 90},
			{Title: "操作", Width: 64, Fixed: true, Align: gui.Center},
		}
		if compact {
			cols = []gui.TableColumn{
				{Title: "名称"},
				{Title: "前缀", Width: 150},
				{Title: "状态", Width: 84},
				{Title: "额度（已用 / 上限）", Width: 190},
				{Title: "操作", Width: 64, Fixed: true, Align: gui.Center},
			}
		}
		gui.Table(c, &s.keyTable, cols, len(rows), func(row, col int) {
			if row < 0 || row >= len(rows) {
				return
			}
			entry := rows[row]
			selected := row == s.keySel
			primary, secondary := rowColors(c, selected)
			data := col
			if compact {
				data = []int{0, 1, 2, 4, 7}[col]
			}
			switch data {
			case 0:
				gui.Text(c, entry.Name).FontSize(fsBody).TextColor(primary).SingleLine()
			case 1:
				gui.Text(c, entry.KeyPrefix).FontSize(fsBody).Font(monoFamily).
					TextColor(secondary).SingleLine()
			case 2:
				if keyExpired(entry) {
					pill(c, "已过期", t.Warning, t.Warning.Alpha(0.12))
					return
				}
				statusPill(c, entry.Enabled, "启用", "停用", selected)
			case 3:
				if len(entry.AllowedModels) == 0 {
					gui.Text(c, "全部模型").FontSize(fsBody).TextColor(secondary)
					return
				}
				gui.Text(c, fmt.Sprintf("%d 个模型", len(entry.AllowedModels))).
					FontSize(fsBody).TextColor(secondary)
			case 4:
				if entry.QuotaTokens <= 0 {
					gui.Text(c, "不限").FontSize(fsBody).TextColor(secondary)
					return
				}
				gui.Column(c).FillWidth().Gap(3).Children(func() {
					gui.Row(c).Gap(4).AlignItems(gui.Baseline).Children(func() {
						gui.Text(c, fmtTokens(entry.QuotaUsed)).FontSize(fsBody).
							Font(monoFamily).TextColor(primary)
						gui.Text(c, "/ "+fmtTokens(entry.QuotaTokens)).FontSize(fsLabel).
							Font(monoFamily).TextColor(secondary)
					})
					meter(c, float64(entry.QuotaUsed), float64(entry.QuotaTokens), 150)
				})
			case 5:
				last := "—"
				if entry.LastUsedAt != nil {
					last = relativeTime(*entry.LastUsedAt)
				}
				gui.Text(c, last).FontSize(fsBody).TextColor(secondary).SingleLine()
			case 6:
				expiry := "永不过期"
				if entry.ExpiresAt != nil {
					if keyExpired(entry) {
						expiry = "已过期"
					} else {
						expiry = relativeTime(*entry.ExpiresAt)
					}
				}
				gui.Text(c, expiry).FontSize(fsBody).TextColor(secondary).SingleLine()
			case 7:
				s.keyRowActions(c, row, entry)
			}
		})
		gui.Divider(c)
		gui.Row(c).FillWidth().AlignItems(gui.Center).Children(func() {
			gui.Text(c, "共 "+fmtInt(int64(len(rows)))+" 个密钥 · 轮换会立刻失效旧钥并返回新明文").
				FontSize(fsLabel).TextColor(t.TextMuted)
		})
	})
}

// oneTimeBanner is the created key's only appearance in cleartext: title,
// consequence, the token in a copyable chip, and the close that wipes it.
func (s *uiState) oneTimeBanner(c *gui.Context) {
	t := c.Theme()
	gui.Column(c).FillWidth().Padding(spL).Radius(12).Gap(spS).
		Background(t.Success.Alpha(0.10)).Border(1, t.Success.Alpha(0.35)).Children(func() {
		gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
			gui.Icon(c, iconWarning()).FontSize(14).TextColor(t.Success).Label("一次性明文")
			gui.Text(c, "新密钥已创建 · 仅显示这一次").FontSize(fsBody).Bold()
			gui.Spacer(c)
			chip := gui.Row(c).Height(26).Padding(0, 8).Radius(6).Gap(spS).
				Background(t.Surface).Border(1, t.Border).AlignItems(gui.Center).
				Cursor(gui.CursorPointer)
			chip.Children(func() {
				gui.Text(c, s.createdToken).FontSize(fsBody).Font(monoFamily).SingleLine()
			})
			chip.Tooltip(s.createdToken)
			if chip.Clicked() || iconButton(c, iconCopy(), "复制").Clicked() {
				c.WriteClipboard(s.createdToken)
				s.flash("已复制到剪贴板", false)
			}
			// The banner answers only to its owner: closing it (or leaving the
			// page) clears it from state. The plaintext itself stays retrievable
			// through the row actions.
			if gui.Button(c, "关闭").FontSize(fsBody).Padding(2, 8).Clicked() {
				s.createdToken = ""
			}
		})
		gui.Text(c, "关闭后无法再次查看明文，只能轮换；离开本页也会自动清空。").
			FontSize(fsLabel).TextColor(t.TextMuted)
	})
}

// keyDialInCard is the block a client copies: the base URL and the three env
// lines an OpenAI-compatible tool needs.
func (s *uiState) keyDialInCard(c *gui.Context) {
	t := c.Theme()
	panel(c, "下游接入 · 把工具的基础地址指向这里，无需改协议", func() {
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
			gui.Text(c, "OPENAI_API_KEY="+s.keyEnvToken()).FontSize(fsBody).Font(monoFamily)
			gui.Text(c, "OPENAI_MODEL="+s.keyDefaultModel()).FontSize(fsBody).Font(monoFamily)
		})
		gui.Text(c, "API_KEY 显示前缀掩码；创建密钥后把明文粘贴到工具里，界面不留存。").
			FontSize(fsLabel).TextColor(t.TextMuted)
	})
}

// keyBoundaryCard restates the plaintext rules the design pins on the page.
func (s *uiState) keyBoundaryCard(c *gui.Context) {
	t := c.Theme()
	panel(c, "一次性的边界", func() {
		gui.Column(c).Gap(spS).Children(func() {
			s.boundaryRow(c, iconCheck(), t.Success, "明文只出现一次：创建与轮换后立刻复制，界面不留存。")
			s.boundaryRow(c, iconWarning(), t.Warning, "轮换即失效旧钥：先改下游配置，再轮换，避免中断。")
			s.boundaryRow(c, iconClose(), t.Danger, "离开页面自动清空：关闭提示条或跳页后不再可取回。")
		})
	})
}

// boundaryRow is one line of the boundary card.
func (s *uiState) boundaryRow(c *gui.Context, svg *gui.SVG, tone gui.Color, text string) {
	t := c.Theme()
	gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
		gui.Icon(c, svg).FontSize(12).TextColor(tone).Label(text)
		gui.Text(c, text).FontSize(fsBody).TextColor(t.TextMuted)
	})
}

// keyEnvToken is what the env block shows for the key: the masked prefix
// only. The plaintext's single appearance is the banner; the UI never
// reprints a stored secret, even while that banner is up.
func (s *uiState) keyEnvToken() string {
	if s.keySel >= 0 && s.keySel < len(s.clientKeys) {
		return s.clientKeys[s.keySel].KeyPrefix
	}
	if len(s.clientKeys) > 0 {
		return s.clientKeys[0].KeyPrefix
	}
	return "<创建密钥后自动生成>"
}

// keyDefaultModel is the model the env block suggests: the first routable
// model, or a placeholder the user replaces.
func (s *uiState) keyDefaultModel() string {
	for _, m := range s.models {
		if m.Routable {
			return m.PublicName
		}
	}
	return "<在「模型」页确认可路由的对外 ID>"
}

// keyDialog is the create-key modal: a name and an optional token quota.
func (s *uiState) keyDialog(c *gui.Context) {
	t := c.Theme()
	gui.Column(c).Width(420).Padding(spL).Gap(spM).Children(func() {
		gui.Text(c, "新建客户端密钥").FontSize(fsSection).Bold()
		gui.Column(c).Gap(4).Children(func() {
			gui.Text(c, "名称").FontSize(fsBody)
			gui.TextInput(c, &s.keyFormName).FillWidth().Placeholder("例如 codex-local、ci-runner")
		})
		gui.Column(c).Gap(4).Children(func() {
			gui.Row(c).Gap(spXS).AlignItems(gui.Center).Children(func() {
				gui.Text(c, "额度（token）").FontSize(fsBody)
				hintIcon(c, "额度", "该密钥可消耗的 token 上限；留空表示不限")
			})
			gui.TextInput(c, &s.keyFormQuota).FillWidth().Font(monoFamily).Placeholder("留空表示不限")
		})
		if s.keyFormError != "" {
			gui.Text(c, s.keyFormError).FontSize(fsBody).TextColor(t.Danger)
		}
		gui.Row(c).Gap(spS).Justify(gui.End).Children(func() {
			if gui.Button(c, "取消").Clicked() {
				s.keyFormOpen = false
			}
			if gui.PrimaryButton(c, "创建").Clicked() {
				s.createClientKey()
			}
		})
	})
}

// keyRowActions is the dropdown of one client key row.
func (s *uiState) keyRowActions(c *gui.Context, index int, entry store.ClientKey) {
	rowActions(c, func(m *gui.Menu) {
		if m.Item("复制").Chosen() {
			s.copyClientKey(c, index)
		}
		if m.Item("轮换").Chosen() {
			s.rotateClientKey(index)
		}
		m.Separator()
		if m.Item("删除").Chosen() {
			s.deleteClientKey(index)
		}
	})
}

// keyCounts summarizes the pool for the table card's header.
func keyCounts(rows []store.ClientKey) (enabled, expired, disabled int) {
	for _, k := range rows {
		switch {
		case keyExpired(k):
			expired++
		case k.Enabled:
			enabled++
		default:
			disabled++
		}
	}
	return enabled, expired, disabled
}

// keyExpired reports whether the key's expiry has passed.
func keyExpired(k store.ClientKey) bool {
	return k.ExpiresAt != nil && *k.ExpiresAt < time.Now().UnixMilli()
}

// relativeTime renders a millisecond timestamp as a short age.
func relativeTime(ms int64) string {
	d := time.Since(time.UnixMilli(ms))
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%d 天前", int(d.Hours()/24))
	case d < 365*24*time.Hour:
		return fmt.Sprintf("%d 个月前", int(d.Hours()/(24*30)))
	default:
		return fmt.Sprintf("%d 年前", int(d.Hours()/(24*365)))
	}
}
