package ui

import (
	"fmt"

	gui "github.com/egoist/mygo/ui"

	"github.com/learningdog1/ada_prune/internal/admin"
	"github.com/learningdog1/ada_prune/internal/store"
	components "github.com/oneo-me/onevra/source/components"
)

// routeModelsPage aggregates models from several providers under one public
// name. The name is what clients send in the model field; the members are the
// failover chain.
func (s *uiState) routeModelsPage(c *gui.Context) {
	t := c.Theme()
	s.pageScroll(c, func() {
		s.errorLine(c)

		rows := s.routeModels
		if len(rows) == 0 {
			surface(c, func() {
				panelHeader(c, "路由模型", "把多家供应商的模型聚合成一个对外 ID", nil)
				panelBody(c, func() {
					emptyPanel(c, iconRoutes(), "还没有路由模型",
						"把一个或多个供应商的成员模型聚合成一个对外 ID", func() {
							if primaryIconButton(c, iconPlus(), "新建路由模型").Clicked() {
								s.openRouteForm()
							}
						})
				})
			})
			return
		}

		routable := 0
		members := 0
		for _, r := range rows {
			if s.routeRoutable(r) {
				routable++
			}
			members += len(r.Members)
		}
		kpiStrip(c, []kpiCell{
			{Label: "路由模型", Value: fmtInt(int64(len(rows))), Hint: "对外的聚合 ID"},
			{Label: "可路由", Value: fmtInt(int64(routable)),
				Unit: fmt.Sprintf("/ %d", len(rows)), Hint: "至少一个成员可用"},
			{Label: "成员", Value: fmtInt(int64(members)), Hint: "跨供应商的失败切换链"},
		})

		gui.Text(c, "把多家供应商的模型聚合成一个对外 ID，客户端只认这个 ID。").
			FontSize(fsLabel).TextColor(t.TextMuted).SingleLine()

		gui.Grid(c).FillWidth().Columns(2).Gap(spM).Children(func() {
			for i, r := range rows {
				s.routeCard(c, i, r)
			}
		})
	})
}

// routeCard is one route model: the public id with its copy action, the
// strategy, and the member chain with each member's priority.
func (s *uiState) routeCard(c *gui.Context, index int, r store.RouteModel) {
	t := c.Theme()
	surface(c, func() {
		panelHeader(c, r.Name, "", func() {
			if ghostButton(c, "复制").Clicked() {
				c.WriteClipboard(r.Name)
				s.flash("已复制到剪贴板", false)
			}
			s.routeActions(c, index, r)
		})

		panelBody(c, func() {
			strategy := "优先级（主备）"
			if r.Strategy == store.StrategyWeighted {
				strategy = "加权轮询"
			}
			gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
				gui.Text(c, fmt.Sprintf("%s · %d 个成员", strategy, len(r.Members))).
					FontSize(fsMicro).TextColor(t.TextMuted).SingleLine()
				gui.Spacer(c)
				statusPill(c, r.Enabled, "已启用", "已停用", false)
			})
			if r.Remark != "" {
				gui.Text(c, r.Remark).FontSize(fsMicro).TextColor(t.TextMuted).SingleLine()
			}

			gui.Column(c).FillWidth().Gap(3).Children(func() {
				for _, member := range r.Members {
					s.routeMemberRow(c, r.Strategy, member)
				}
			})

			gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
				routablePill(c, s.routeRoutable(r), "", false)
			})
			if r.Enabled && !s.routeRoutable(r) {
				noticeLine(c, t.Warning, "成员都不可路由：检查模型、供应商和凭据是否启用")
			}
		})
	})
}

// routeMemberRow is one member of a route card. The tag reads the
// number the strategy actually uses: priority under 主备， effective
// weight (member × provider) under 加权轮询.
func (s *uiState) routeMemberRow(c *gui.Context, strategy string, member store.RouteModelMember) {
	t := c.Theme()
	gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
		if strategy == store.StrategyWeighted {
			weight := member.Weight
			if weight <= 0 {
				weight = 1
			}
			providerWeight := member.ProviderWeight
			if providerWeight <= 0 {
				providerWeight = 1
			}
			label := fmt.Sprintf("W%d", weight*providerWeight)
			if providerWeight != 1 {
				label = fmt.Sprintf("W%d×%d", weight, providerWeight)
			}
			outlineTag(c, label, t.TextMuted)
		} else {
			outlineTag(c, fmt.Sprintf("P%d", member.Priority), t.TextMuted)
		}
		gui.Text(c, member.ProviderName).FontSize(fsMicro).TextColor(t.TextMuted).
			Width(88).SingleLine()
		gui.Text(c, member.PublicName).FontSize(fsLabel).Grow(1).SingleLine().
			Tooltip(member.PublicName)
		if !member.Enabled {
			statusBadge(c, t.Warning, "成员停用")
		}
	})
}

// routeActions is the dropdown of one route card.
func (s *uiState) routeActions(c *gui.Context, index int, r store.RouteModel) {
	rowActions(c, func(menu *components.Menu) {
		if menu.Item("编辑").Chosen() {
			s.openEditRoute(index)
		}
		label := "启用"
		if r.Enabled {
			label = "停用"
		}
		if menu.Item(label).Chosen() {
			s.toggleRoute(index, !r.Enabled)
		}
		menu.Separator()
		if menu.Item("删除").Chosen() {
			s.deleteRoute(index)
		}
	})
}

// routeDialog is the create/edit modal. It lists every model of every provider
// with a checkbox, so one route can span providers; the chain's order decides
// the priority — up and down buttons move a member, no number typing.
func (s *uiState) routeDialog(c *gui.Context) {
	t := c.Theme()
	title := "新建路由模型"
	if !s.routeFormIsNew {
		title = "编辑路由模型"
	}
	gui.Column(c).Width(640).Gap(spM).Children(func() {
		dialogHeader(c, title, "成员可以来自不同供应商；客户端请求的 model 字段填路由模型的 ID。")

		if s.routeFormError != "" {
			noticeLine(c, t.Danger, s.routeFormError)
		}

		fieldWith(c, "路由模型 ID", "客户端在 model 字段回传这一整串；不能与已有模型 ID 重复", func() {
			textField(c, &s.routeFormName).FillWidth().Placeholder("例如 fast")
		})
		fieldWith(c, "备注", "仅用于列表展示，可留空", func() {
			textField(c, &s.routeFormRemark).FillWidth()
		})

		gui.Row(c).FillWidth().Gap(spL).AlignItems(gui.Center).Children(func() {
			label := "优先级（主备）"
			if s.routeFormStrategy == store.StrategyWeighted {
				label = "加权轮询"
			}
			gui.Text(c, "策略").FontSize(fsLabel).TextColor(t.TextMuted)
			strategySel := selectField(c, "策略", &label, []string{"优先级（主备）", "加权轮询"})
			strategySel.Trigger.Width(168)
			if label == "加权轮询" {
				s.routeFormStrategy = store.StrategyWeighted
			} else {
				s.routeFormStrategy = store.StrategyPriority
			}
			enabled := s.routeFormEnabled
			components.Switch(c, &enabled, "启用该路由模型")
			s.routeFormEnabled = enabled
		})
		if s.routeFormStrategy == store.StrategyWeighted {
			gui.Text(c, "按成员权重平滑轮询（确定性交错，不是随机）；有效权重 = 成员权重 × 供应商权重。不可用成员不参与本轮。").
				FontSize(fsMicro).TextColor(t.TextMuted).LineHeight(1.4)
		}

		// The failover chain: the selected members in try order. The pill shows
		// the derived priority, the arrows move a member, the cross removes it.
		gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
			gui.Text(c, "成员顺序").FontSize(fsLabel).Bold()
			if s.routeFormStrategy == store.StrategyWeighted {
				hintIcon(c, "成员顺序", "加权轮询按权重分配；顺序只在同分时决胜，靠上优先")
			} else {
				hintIcon(c, "成员顺序", "越靠上越先尝试，失败自动切到下一个可用成员；优先级由位置自动派生")
			}
			tag(c, fmt.Sprintf("已选 %d", s.routeMemberCount()), accentInk(t), accentWash(t))
			gui.Spacer(c)
			if ghostButton(c, "清空").FontSize(fsMicro).Clicked() {
				s.routeClearMembers()
			}
		})
		if len(s.routeFormOrder) == 0 {
			gui.Text(c, "还没有成员：在下方目录勾选模型，勾选顺序即主备顺序。").
				FontSize(fsLabel).TextColor(t.TextMuted)
		} else {
			chainHeight := float32(len(s.routeFormOrder))*30 + 4
			if chainHeight > 150 {
				chainHeight = 150
			}
			gui.Scroll(c).Height(chainHeight).FillWidth().Children(func() {
				gui.Column(c).FillWidth().Gap(2).Children(func() {
					for i, id := range s.routeFormOrder {
						s.routeChainRow(c, i, id)
					}
				})
			})
		}

		// The catalogue: checking a model appends it to the chain.
		gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
			gui.Text(c, "可选模型").FontSize(fsLabel).Bold()
			gui.Spacer(c)
			if ghostButton(c, "全选").FontSize(fsMicro).Clicked() {
				s.routeSelectAll()
			}
		})
		if len(s.models) == 0 {
			emptyState(c, "还没有模型", "先到「模型」页添加模型，再回来创建路由模型")
		} else {
			// Keep the modal compact for a short catalogue and scroll only when
			// the list would otherwise make it taller than the window allows.
			listHeight := float32(len(s.models))*30 + 4
			if listHeight > 240 {
				listHeight = 240
			}
			gui.Scroll(c).Height(listHeight).FillWidth().Children(func() {
				gui.Column(c).FillWidth().Gap(2).Children(func() {
					for _, m := range s.models {
						draft := s.routeFormMembers[m.ID]
						if draft == nil {
							draft = &routeMemberDraft{Weight: 1, WeightText: "1", Enabled: true}
							s.routeFormMembers[m.ID] = draft
						}
						s.routeMemberRowForm(c, m, draft)
					}
				})
			})
		}

		dialogFooter(c, func() {
			if secondaryButton(c, "取消").Clicked() {
				s.routeFormOpen = false
				s.routeFormError = ""
			}
			save := primaryButton(c, "保存")
			if len(s.models) == 0 || s.routeFormSaving {
				save.Disabled(true)
			}
			if save.Clicked() {
				s.saveRouteForm()
			}
		})
	})
}

// routeChainRow is one member of the failover chain: the derived priority, the
// provider and model, the up/down movers and the remove cross. The arrows
// disable at the ends, so the order is always a single clean swap away.
func (s *uiState) routeChainRow(c *gui.Context, index int, modelID int64) {
	t := c.Theme()
	draft := s.routeFormMembers[modelID]
	m := s.modelByID(modelID)
	if draft == nil || m == nil {
		return
	}
	gui.Row(c).Key(fmt.Sprintf("chain-%d", modelID)).FillWidth().Padding(2, 8).
		Radius(5).Gap(spS).AlignItems(gui.Center).Background(t.SurfaceHover).Children(func() {
		if s.routeFormStrategy == store.StrategyWeighted {
			tag(c, "权重", accentInk(t), accentWash(t))
		} else {
			tag(c, fmt.Sprintf("P%d", len(s.routeFormOrder)-index), accentInk(t), accentWash(t))
		}
		gui.Text(c, m.ProviderName).FontSize(fsMicro).TextColor(t.TextMuted).
			Width(88).SingleLine()
		gui.Text(c, m.PublicName).FontSize(fsBody).Grow(1).SingleLine().
			Tooltip(m.PublicName)
		if s.routeFormStrategy == store.StrategyWeighted {
			if draft.WeightText == "" {
				draft.WeightText = "1"
			}
			textField(c, &draft.WeightText).Width(56)
			if providerWeight := s.providerWeightOf(m.ProviderID); providerWeight != 1 {
				gui.Text(c, fmt.Sprintf("×供应商%d", providerWeight)).FontSize(fsMicro).
					TextColor(t.TextMuted).SingleLine()
			}
		}
		if !draft.Enabled {
			statusBadge(c, t.Warning, "成员停用")
		}
		up := components.IconButton(c, iconChevronUp(), "上移 "+m.PublicName, components.IconButtonCompact)
		if index == 0 {
			up.Disabled(true)
		}
		if up.Clicked() {
			s.routeMoveMember(modelID, true)
		}
		down := components.IconButton(c, iconChevronDown(), "下移 "+m.PublicName, components.IconButtonCompact)
		if index == len(s.routeFormOrder)-1 {
			down.Disabled(true)
		}
		if down.Clicked() {
			s.routeMoveMember(modelID, false)
		}
		remove := components.IconButton(c, iconClose(), "移出 "+m.PublicName, components.IconButtonCompact).
			TextColor(t.Danger)
		if remove.Clicked() {
			s.routeToggleMember(modelID, false)
		}
	})
}

// routeMemberRowForm is one selectable catalogue row: the checkbox adds or
// removes the model from the chain; no number field — the chain's order is the
// priority.
func (s *uiState) routeMemberRowForm(c *gui.Context, m admin.ModelView, draft *routeMemberDraft) {
	t := c.Theme()
	gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
		// The prefix keeps the checkbox label distinct from the card's member
		// text behind the modal; the page and the dialog can show the same id.
		before := draft.Selected
		components.Checkbox(c, &draft.Selected, "选择 "+m.PublicName)
		gui.Text(c, m.ProviderName).FontSize(fsMicro).TextColor(t.TextMuted).
			Width(88).SingleLine()
		if draft.Selected {
			gui.Spacer(c)
			statusBadge(c, t.Success, "已加入")
		}
		if draft.Selected != before {
			s.routeToggleMember(m.ID, draft.Selected)
		}
	})
}

// providerWeightOf reads a provider's weight multiplier for the form's
// annotation; unknown or non-positive reads as 1, matching routing.
func (s *uiState) providerWeightOf(providerID int64) int {
	for _, p := range s.providers {
		if p.ID == providerID {
			if p.Weight <= 0 {
				return 1
			}
			return p.Weight
		}
	}
	return 1
}

// modelByID finds one catalogue model.
func (s *uiState) modelByID(id int64) *admin.ModelView {
	for i := range s.models {
		if s.models[i].ID == id {
			return &s.models[i]
		}
	}
	return nil
}
