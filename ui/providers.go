package ui

import (
	"fmt"

	gui "github.com/egoist/mygo/ui"
	"github.com/learningdog1/ada_prune/internal/admin"
	"github.com/learningdog1/ada_prune/internal/gateway"
	"github.com/learningdog1/ada_prune/internal/store"
)

// providersPage is the upstream list with its master-detail layout: the list
// on the left, the selected provider's full anatomy on the right — the same
// shape the design gives 供应商、请求日志 and 客户端密钥, so a selection reads
// the same everywhere.
func (s *uiState) providersPage(c *gui.Context) {
	gui.Scroll(c).Grow(1).FillWidth().Children(func() {
		gui.Column(c).FillWidth().Padding(32, spL, spL, 32).Gap(spM).Children(func() {
			s.errorLine(c)

			if len(s.providers) == 0 {
				card(c, func() {
					emptyStateAction(c, "还没有供应商", "先建一个供应商，再为它添加凭据与模型", func() {
						if primaryIconButton(c, iconPlus(), "新建供应商").Clicked() {
							s.openNewProvider()
						}
					})
				})
				return
			}

			s.providerKpiBand(c)

			if s.twoColumn(c) {
				gui.Row(c).FillWidth().AlignItems(gui.Stretch).Gap(spM).Children(func() {
					gui.Column(c).Grow(3).Children(func() { s.providerListCard(c) })
					gui.Column(c).Width(420).Children(func() { s.providerDetailCard(c) })
				})
				return
			}
			s.providerListCard(c)
			if s.providerSel >= 0 && s.providerSel < len(s.providers) {
				s.providerDetailCard(c)
			}
		})
	})
}

// providerKpiBand is the page's instrument strip: the pool sizes and how much
// of each is usable right now.
func (s *uiState) providerKpiBand(c *gui.Context) {
	var api, proxy, usable, creds, activeCreds, models, enabledModels int64
	for _, p := range s.providers {
		if p.AccessMode == gateway.AccessReverseProxy {
			proxy++
		} else {
			api++
		}
		if p.Routable {
			usable++
		}
		creds += p.CredentialCount
		activeCreds += p.ActiveCredentialCount
		models += p.ModelCount
		enabledModels += p.EnabledModelCount
	}
	kpiStrip(c, []kpiCell{
		{Label: "上游", Value: fmtInt(int64(len(s.providers))),
			Hint: fmt.Sprintf("%d API · %d 反代", api, proxy)},
		{Label: "可用", Value: fmtInt(usable), Unit: fmt.Sprintf("/ %d", len(s.providers)),
			Hint: "当前可路由"},
		{Label: "凭据", Value: fmtInt(activeCreds), Unit: fmt.Sprintf("/ %d", creds),
			Hint: "活跃 / 全部"},
		{Label: "可路由模型", Value: fmtInt(enabledModels), Unit: fmt.Sprintf("/ %d", models),
			Hint: "启用 / 全部"},
	})
}

// providerListCard is the upstream list: one row per provider with its
// meters, the cascade warning under it, and the dashed add tile.
func (s *uiState) providerListCard(c *gui.Context) {
	t := c.Theme()
	card(c, func() {
		gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
			gui.Text(c, "供应商").FontSize(fsCard).Bold()
			gui.Text(c, "类型与协议由适配器派生").FontSize(fsLabel).TextColor(t.TextMuted)
			gui.Spacer(c)
		})
		gui.Divider(c)

		for i, p := range s.providers {
			s.providerRow(c, i, p)
			if i < len(s.providers)-1 {
				gui.Divider(c)
			}
		}

		gui.Divider(c)
		gui.Text(c, "删除供应商会级联删除凭据与模型；被路由模型引用的模型会被服务端拒绝。").
			FontSize(fsLabel).TextColor(t.TextMuted)
		dashedAction(c, "接入新的上游", "", func() { s.openNewProvider() })
	})
}

// providerRow is one list line: initials, name and pills, the protocol line,
// the credential and model meters, the row menu. Selected reads as a tinted
// row with an accent bar, not an accent-filled block.
func (s *uiState) providerRow(c *gui.Context, index int, p admin.ProviderView) {
	t := c.Theme()
	selected := index == s.providerSel
	row := gui.Row(c.Key(fmt.Sprintf("provider-%d", p.ID))).FillWidth().Padding(spS, 8).
		Radius(8).Gap(spM).AlignItems(gui.Center).Cursor(gui.CursorPointer)
	switch {
	case selected:
		row.Background(t.Accent.Alpha(0.08)).Border(1, t.Accent.Alpha(0.35))
	case row.Hovered():
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		bar := gui.Box(c).Size(3, 24).Radius(2)
		if selected {
			bar.Background(t.Accent)
		}
		avatarBadge(c, p.Kind)
		gui.Column(c).Grow(1).Gap(2).Children(func() {
			gui.Row(c).Gap(spS).AlignItems(gui.Center).Children(func() {
				gui.Text(c, p.Name).FontSize(fsBody).Bold().SingleLine()
				accessModePill(c, p.AccessMode, false)
				healthPill(c, p)
			})
			gui.Text(c, s.providerProtocolLabel(p)+" · "+hostOf(p.BaseURL)).FontSize(fsLabel).
				TextColor(t.TextMuted).SingleLine()
		})
		meterRow(c, "凭据 "+fmtInt(p.ActiveCredentialCount)+"/"+fmtInt(p.CredentialCount),
			p.ActiveCredentialCount, p.CredentialCount)
		meterRow(c, "模型 "+fmtInt(p.EnabledModelCount)+"/"+fmtInt(p.ModelCount),
			p.EnabledModelCount, p.ModelCount)
		s.providerRowActions(c, index, p)
	})
	if row.Clicked() || row.Shortcut(0, gui.KeyEnter) || row.Shortcut(0, gui.KeySpace) {
		s.providerSel = index
	}
}

// providerRowActions is the dropdown of one provider row.
func (s *uiState) providerRowActions(c *gui.Context, index int, p admin.ProviderView) {
	rowActions(c, func(m *gui.Menu) {
		if m.Item("编辑").Chosen() {
			s.openEditProvider(index)
		}
		if m.Item("探活").Chosen() {
			s.probeProvider(index)
		}
		label := "启用"
		if p.Enabled {
			label = "停用"
		}
		if m.Item(label).Chosen() {
			s.toggleProvider(index, !p.Enabled)
		}
		m.Separator()
		if m.Item("删除").Chosen() {
			s.deleteProvider(index)
		}
	})
}

// providerDetailCard is the selected provider's anatomy: identity, the
// credential warning, what the adapter can do, how it connects, its
// credential pool and models, and the action bar.
func (s *uiState) providerDetailCard(c *gui.Context) {
	t := c.Theme()
	if s.providerSel < 0 || s.providerSel >= len(s.providers) {
		card(c, func() {
			emptyState(c, "选中一个供应商查看详情", "能力徽标、凭据水位与连接参数都在这里")
		})
		return
	}
	p := s.providers[s.providerSel]

	// The detail holds its anatomy in a tighter column than card(): at the
	// window's minimum height the action bar must stay above the fold, or a
	// click on 停用 lands on the footer.
	gui.Column(c).FillWidth().Padding(spL).Gap(8).Radius(12).
		Background(t.Surface).Border(1, t.Border).Children(func() {
		// Identity header.
		gui.Row(c).FillWidth().Gap(spM).AlignItems(gui.Center).Children(func() {
			avatarBadge(c, p.Kind)
			gui.Column(c).Grow(1).Gap(2).Children(func() {
				gui.Row(c).Gap(spS).AlignItems(gui.Center).Children(func() {
					gui.Text(c, p.Name).FontSize(fsSection).Bold().SingleLine()
					healthPill(c, p)
				})
				gui.Text(c, s.providerProtocolLabel(p)+" · "+hostOf(p.BaseURL)).
					FontSize(fsLabel).TextColor(t.TextMuted).SingleLine()
			})
			accessModePill(c, p.AccessMode, false)
		})

		// The credential warning is the one state that breaks every request,
		// so it gets the banner before anything else.
		if p.Enabled && p.ActiveCredentialCount == 0 {
			gui.Row(c).FillWidth().Padding(8, spM).Radius(8).Gap(spS).AlignItems(gui.Center).
				Background(t.Warning.Alpha(0.10)).Children(func() {
				gui.Icon(c, iconWarning()).FontSize(12).TextColor(t.Warning).Label("凭据为空")
				gui.Text(c, "凭据为空 · 上游请求会被 400，不落数据面").FontSize(fsBody).TextColor(t.Warning)
			})
		}

		gui.Divider(c)

		// Adapter capabilities as a two-state chip grid.
		gui.Text(c, "适配器能力").FontSize(fsBody).Bold()
		if p.AdapterCapabilities == nil {
			emptyState(c, "该供应商没有可用的适配器", "检查 providers.kind 是否已注册")
		} else {
			caps := *p.AdapterCapabilities
			gui.Grid(c).FillWidth().Columns(2).Gap(spXS).Children(func() {
				capChip(c, caps.Stream, "流式")
				capChip(c, caps.Tools, "工具")
				capChip(c, caps.Vision, "视觉")
				capChip(c, caps.ModelDiscovery, "模型发现")
				capChip(c, caps.AccountUsage, "账号用量")
				capChip(c, caps.Fingerprint, "设备指纹")
				capChip(c, caps.Quota, "额度语义")
			})
		}

		gui.Divider(c)

		// Connection.
		gui.Text(c, "连接").FontSize(fsBody).Bold()
		s.detailKV(c, "类型 / 协议", accessModeLabel(p.AccessMode)+" · "+s.providerProtocolLabel(p))
		s.detailKVAction(c, "基础地址", p.BaseURL, "复制", func(cc *gui.Context) {
			cc.WriteClipboard(p.BaseURL)
			s.flash("已复制到剪贴板", false)
		})
		proxy := p.ProxyURL
		if proxy == "" {
			proxy = "直连"
		}
		s.detailKV(c, "网络代理", proxy)
		s.detailKV(c, "自定义 Header", fmt.Sprintf("%d 项", len(p.ExtraHeaders)))

		gui.Divider(c)

		// Credential pool.
		pool := s.providerCredentials(p.ID)
		gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
			gui.Text(c, "凭据 · "+fmtInt(int64(len(pool)))).FontSize(fsBody).Bold()
		})
		if len(pool) == 0 {
			gui.Text(c, "还没有凭据；编辑供应商即可添加上游密钥。").FontSize(fsBody).
				TextColor(t.TextMuted)
		}
		for _, cred := range pool {
			gui.Row(c).FillWidth().Padding(4, 0).Gap(spM).AlignItems(gui.Center).Children(func() {
				credentialPill(c, cred, false)
				gui.Text(c, cred.Name).FontSize(fsBody).SingleLine()
				gui.Spacer(c)
				meta := "手动"
				if cred.LastUsedAt != nil {
					meta = relativeTime(*cred.LastUsedAt)
				}
				gui.Text(c, meta).FontSize(fsLabel).TextColor(t.TextMuted).SingleLine()
			})
		}

		gui.Divider(c)

		// Models and the action bar.
		mine := s.providerModels(p.ID)
		gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
			gui.Text(c, fmt.Sprintf("模型 · %d / %d 可路由", routableCount(mine), len(mine))).
				FontSize(fsBody).Bold()
			gui.Spacer(c)
			if linkButton(c, "添加模型").Clicked() {
				s.openModelForm()
			}
		})
		if len(mine) == 0 {
			gui.Text(c, "还没有模型。").FontSize(fsBody).TextColor(t.TextMuted)
		}
		gui.Row(c).Gap(spXS).Wrap().Children(func() {
			for _, m := range mine {
				tone := t.TextMuted
				if m.Routable && m.Enabled {
					tone = t.Success
				}
				chip := pill(c, m.PublicName, tone, tone.Alpha(0.10))
				chip.Tooltip(m.PublicName)
			}
		})

		gui.Divider(c)
		gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
			if iconButton(c, iconSettings(), "编辑").Clicked() {
				s.openEditProvider(s.providerSel)
			}
			if iconButton(c, iconRefresh(), "探活").Clicked() {
				s.probeProvider(s.providerSel)
			}
			toggle := "停用"
			if !p.Enabled {
				toggle = "启用"
			}
			if iconButton(c, iconCheck(), toggle).Clicked() {
				s.toggleProvider(s.providerSel, !p.Enabled)
			}
			gui.Spacer(c)
			if dangerIconButton(c, iconTrash(), "删除").Clicked() {
				s.deleteProvider(s.providerSel)
			}
		})
	})
}

// detailKV is one label/value line of the detail card.
func (s *uiState) detailKV(c *gui.Context, label, value string) {
	t := c.Theme()
	gui.Row(c).FillWidth().Gap(spM).AlignItems(gui.Center).Children(func() {
		gui.Text(c, label).FontSize(fsBody).TextColor(t.TextMuted).Width(90)
		gui.Text(c, value).FontSize(fsBody).Grow(1).SingleLine().Tooltip(value)
	})
}

// detailKVAction is a detailKV whose value can be copied.
func (s *uiState) detailKVAction(c *gui.Context, label, value, action string, fn func(*gui.Context)) {
	t := c.Theme()
	gui.Row(c).FillWidth().Gap(spM).AlignItems(gui.Center).Children(func() {
		gui.Text(c, label).FontSize(fsBody).TextColor(t.TextMuted).Width(90)
		gui.Text(c, value).FontSize(fsBody).Font(monoFamily).Grow(1).SingleLine().Tooltip(value)
		if linkButton(c, action).Clicked() && fn != nil {
			fn(c)
		}
	})
}

// providerCredentials filters the loaded credential list to one provider.
func (s *uiState) providerCredentials(providerID int64) []store.Credential {
	var out []store.Credential
	for _, cred := range s.credentials {
		if cred.ProviderID == providerID {
			out = append(out, cred)
		}
	}
	return out
}

// providerModels filters the loaded catalogue to one provider.
func (s *uiState) providerModels(providerID int64) []admin.ModelView {
	var out []admin.ModelView
	for _, m := range s.models {
		if m.ProviderID == providerID {
			out = append(out, m)
		}
	}
	return out
}

// routableCount counts the models that can serve right now.
func routableCount(models []admin.ModelView) int {
	n := 0
	for _, m := range models {
		if m.Routable {
			n++
		}
	}
	return n
}
