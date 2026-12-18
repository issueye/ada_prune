package ui

import (
	"fmt"
	"strconv"

	gui "github.com/egoist/mygo/ui"
	"github.com/learningdog1/ada_prune/internal/admin"
	"github.com/learningdog1/ada_prune/internal/gateway"
	"github.com/learningdog1/ada_prune/internal/store"
	components "github.com/oneo-me/onevra/source/components"
)

// providersPage is the upstream list with its master-detail layout: the list on
// the left, the selected provider's full anatomy on the right — the same shape
// the design gives 供应商、请求日志 and 客户端密钥, so a selection reads the same
// everywhere.
func (s *uiState) providersPage(c *gui.Context) {
	s.pageScroll(c, func() {
		s.errorLine(c)

		if len(s.providers) == 0 {
			surface(c, func() {
				panelHeader(c, "供应商", "上游服务、探活与适配器配置", nil)
				panelBody(c, func() {
					emptyPanel(c, iconProviders(), "还没有供应商",
						"先建一个供应商，再为它添加凭据与模型", func() {
							if primaryIconButton(c, iconPlus(), "新建供应商").Clicked() {
								s.openNewProvider()
							}
						})
				})
			})
			return
		}

		s.providerKpiBand(c)

		if s.twoColumn(c) {
			gui.Row(c).FillWidth().AlignItems(gui.Stretch).Gap(spM).Children(func() {
				gui.Column(c).Grow(3).Children(func() { s.providerListCard(c) })
				gui.Column(c).Width(400).Children(func() { s.providerDetailCard(c) })
			})
			return
		}
		s.providerListCard(c)
		if s.providerSel >= 0 && s.providerSel < len(s.providers) {
			s.providerDetailCard(c)
		}
	})
}

// providerKpiBand is the page's instrument band: the pool sizes and how much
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

// providerListCard is the upstream list: one row per provider, a dashed tile to
// add another, and the cascade rule under the footer rule.
func (s *uiState) providerListCard(c *gui.Context) {
	t := c.Theme()
	surface(c, func() {
		panelHeader(c, "供应商", "类型与协议由适配器派生", func() {
			countBadge(c, strconv.Itoa(len(s.providers)))
		})

		gui.Column(c).FillWidth().Children(func() {
			for i, p := range s.providers {
				s.providerRow(c, i, p, i == len(s.providers)-1)
			}
		})

		panelBody(c, func() {
			dashedAction(c, "接入新的上游", "", func() { s.openNewProvider() })
		})
		panelFooter(c, "删除供应商会级联删除凭据与模型；被路由模型引用的模型会被服务端拒绝。", nil)
	})
	_ = t
}

// providerRow is one list line: initials, then the name, the protocol and host,
// and the pool counts underneath — three quiet lines, with the state as a chip
// at the end. Selected reads as a tinted row, not a filled block.
func (s *uiState) providerRow(c *gui.Context, index int, p admin.ProviderView, last bool) {
	t := c.Theme()
	selected := index == s.providerSel
	row := gui.Row(c.Key(fmt.Sprintf("provider-%d", p.ID))).FillWidth().
		Padding(rowPaddingV, cardPadding).Gap(spM).AlignItems(gui.Center).
		Cursor(gui.CursorPointer)
	if !last {
		row.BorderWidth(0, 0, 1, 0).BorderColor(t.Border)
	}
	switch {
	case selected:
		row.Background(accentWash(t))
	case row.Hovered():
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		avatarBadge(c, p.Kind)
		gui.Column(c).Grow(1).Gap(1).Children(func() {
			gui.Text(c, p.Name).FontSize(fsBody).Bold().SingleLine()
			gui.Text(c, s.providerProtocolLabel(p)+" · "+hostOf(p.BaseURL)).FontSize(fsMicro).
				TextColor(t.TextMuted).SingleLine()
			gui.Text(c, "凭据 "+fmtInt(p.ActiveCredentialCount)+"/"+fmtInt(p.CredentialCount)+
				" · 模型 "+fmtInt(p.EnabledModelCount)+"/"+fmtInt(p.ModelCount)).
				FontSize(fsMicro).TextColor(t.TextMuted).SingleLine()
		})
		stateDot(c, p)
		s.providerRowActions(c, index, p)
	})
	if row.Clicked() || row.Shortcut(0, gui.KeyEnter) || row.Shortcut(0, gui.KeySpace) {
		s.providerSel = index
	}
}

// stateDot is a provider's readiness as a single dot, with the reason as its
// tooltip: the list rows keep the verdict without spending a chip's width.
func stateDot(c *gui.Context, p admin.ProviderView) {
	t := c.Theme()
	tone, label := t.Success, "正常"
	switch {
	case !p.Enabled:
		tone, label = t.TextMuted, "已停用"
	case p.Routable:
	default:
		tone, label = t.Warning, "不可路由"
		if p.RoutableReason != "" {
			label += " · " + routableReasonLabel(p.RoutableReason)
		}
	}
	statusDot(c, tone, label)
}

// providerRowActions is the dropdown of one provider row.
func (s *uiState) providerRowActions(c *gui.Context, index int, p admin.ProviderView) {
	rowActions(c, func(m *components.Menu) {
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
// credential warning, what the adapter can do, how it connects, its credential
// pool and models, and the action bar.
func (s *uiState) providerDetailCard(c *gui.Context) {
	t := c.Theme()
	if s.providerSel < 0 || s.providerSel >= len(s.providers) {
		surface(c, func() {
			panelHeader(c, "供应商详情", "", nil)
			panelBody(c, func() {
				emptyPanel(c, iconAbout(), "选中一个供应商查看详情",
					"能力徽标、凭据水位与连接参数都在这里", nil)
			})
		})
		return
	}
	p := s.providers[s.providerSel]

	surface(c, func() {
		// Identity header.
		panelHeader(c, "详情", "", func() {
			accessModePill(c, p.AccessMode, false)
		})
		panelBody(c, func() {
			gui.Row(c).FillWidth().Gap(spM).AlignItems(gui.Center).Children(func() {
				avatarBadge(c, p.Kind)
				gui.Column(c).Grow(1).Gap(1).Children(func() {
					gui.Row(c).Gap(spS).AlignItems(gui.Center).Children(func() {
						gui.Text(c, p.Name).FontSize(fsSection).Bold().SingleLine()
					})
					gui.Text(c, s.providerProtocolLabel(p)+" · "+hostOf(p.BaseURL)).
						FontSize(fsMicro).TextColor(t.TextMuted).SingleLine()
				})
				healthPill(c, p)
			})

			// The credential warning is the one state that breaks every
			// request, so it gets the banner before anything else.
			if p.Enabled && p.ActiveCredentialCount == 0 {
				warnLine(c, t.Warning, "凭据为空 · 上游请求会被 400，不落数据面")
			}

			gui.Divider(c)

			// Adapter capabilities as a two-state chip grid.
			sectionKicker(c, "适配器能力")
			if p.AdapterCapabilities == nil {
				emptyState(c, "该供应商没有可用的适配器", "检查 providers.kind 是否已注册")
			} else {
				caps := *p.AdapterCapabilities
				gui.Row(c).FillWidth().Wrap().Gap(spXS).Children(func() {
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
			sectionKicker(c, "连接")
			s.infoRow(c, "类型 / 协议", accessModeLabel(p.AccessMode)+" · "+s.providerProtocolLabel(p))
			s.infoRowAction(c, "基础地址", p.BaseURL, "复制")
			proxy := p.ProxyURL
			if proxy == "" {
				proxy = "直连"
			}
			s.infoRow(c, "网络代理", proxy)
			s.infoRow(c, "自定义 Header", fmt.Sprintf("%d 项", len(p.ExtraHeaders)))

			gui.Divider(c)

			// Credential pool.
			pool := s.providerCredentials(p.ID)
			sectionKicker(c, "凭据 · "+fmtInt(int64(len(pool))))
			if len(pool) == 0 {
				gui.Text(c, "还没有凭据；编辑供应商即可添加上游密钥。").FontSize(fsLabel).
					TextColor(t.TextMuted)
			}
			for _, cred := range pool {
				gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
					credentialPill(c, cred, false)
					gui.Text(c, cred.Name).FontSize(fsLabel).SingleLine().Grow(1)
					meta := "手动"
					if cred.LastUsedAt != nil {
						meta = relativeTime(*cred.LastUsedAt)
					}
					gui.Text(c, meta).FontSize(fsMicro).TextColor(t.TextMuted).SingleLine()
				})
			}

			gui.Divider(c)

			// Models and the action bar.
			mine := s.providerModels(p.ID)
			gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
				gui.Text(c, fmt.Sprintf("模型 · %d / %d 可路由", routableCount(mine), len(mine))).
					FontSize(fsLabel).Bold()
				gui.Spacer(c)
				if linkButton(c, "添加模型").Clicked() {
					s.openModelForm()
				}
			})
			if len(mine) == 0 {
				gui.Text(c, "还没有模型。").FontSize(fsLabel).TextColor(t.TextMuted)
			}
			gui.Row(c).FillWidth().Wrap().Gap(spXS).Children(func() {
				for _, m := range mine {
					tone := t.TextMuted
					if m.Routable && m.Enabled {
						tone = t.Success
					}
					chip := pill(c, m.PublicName, tone, washTone(tone))
					chip.Tooltip(m.PublicName)
				}
			})
		})

		// The action bar closes the surface under its own rule.
		gui.Row(c).FillWidth().Padding(9, cardPadding).Gap(spS).
			BorderWidth(1, 0, 0, 0).BorderColor(t.Border).
			AlignItems(gui.Center).Children(func() {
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
