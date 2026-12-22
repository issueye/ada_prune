package ui

import (
	"fmt"
	"strings"

	gui "github.com/egoist/mygo/ui"
	"github.com/learningdog1/ada_prune/internal/admin"
	components "github.com/oneo-me/onevra/source/components"
)

// modelsPage shows callable models as a card grid: every card carries the
// mapping, the capabilities and the same dropdown actions the tables use.
// The create buttons live in the page header (chrome.go pageActions); the
// filter row keeps search, the capability facets and the provider scope.
func (s *uiState) modelsPage(c *gui.Context) {
	t := c.Theme()
	s.pageScroll(c, func() {
		s.errorLine(c)

		rows := s.models
		routable := 0
		for _, m := range rows {
			if m.Routable {
				routable++
			}
		}

		// The filter row: a search field, capability facets with their
		// whole-set counts, the provider scope, then the reading. A narrow
		// window (folded rail) splits it into search/facets and scope/count,
		// so the fixed-width search and select never squeeze the facets out.
		searchFilter := func() {
			gui.Icon(c, iconSearch()).FontSize(fsLabel).TextColor(t.TextMuted)
			// The catalogue is already in memory; filtering stays local, so
			// typing never round-trips to the store or shows a spinner.
			query := s.modelQuery
			if textField(c, &query).Width(220).
				Placeholder("对外 ID 或上游名").Changed() {
				s.modelQuery = query
				s.filterModels()
			}
		}
		facetFilter := func() {
			// Capability facets with their whole-set counts.
			facets := []string{"全部", "流式", "工具", "视觉"}
			for _, facet := range facets {
				if s.capChipButton(c, facet) {
					s.modelCapFilter = defaultCapFilter(facet)
					s.filterModels()
				}
			}
		}
		scopeFilter := func() {
			// Provider scope.
			names := []string{"全部供应商"}
			ids := []int64{0}
			for _, p := range s.providers {
				names = append(names, p.Name)
				ids = append(ids, p.ID)
			}
			selected := s.modelProviderName(ids)
			providerSel := selectField(c, "供应商", &selected, names)
			providerSel.Trigger.Width(160)
			if providerSel.Trigger.Changed() {
				for i, name := range names {
					if name == selected {
						s.modelProviderFilter = ids[i]
					}
				}
				s.filterModels()
			}
		}
		filterCount := func() {
			gui.Spacer(c)
			countBadge(c, fmt.Sprintf("%d 可路由 / %d", routable, len(rows)))
		}
		if w, _ := c.Size(); w >= 1100 {
			gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
				searchFilter()
				facetFilter()
				scopeFilter()
				filterCount()
			})
		} else {
			gui.Column(c).FillWidth().Gap(spS).Children(func() {
				gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
					searchFilter()
					facetFilter()
				})
				gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
					scopeFilter()
					filterCount()
				})
			})
		}

		if len(rows) == 0 {
			surface(c, func() {
				panelHeader(c, "模型目录", "对外模型、上游映射与可路由性", nil)
				panelBody(c, func() {
					hint := "点击「添加模型」手动添加，或「从上游拉取」从供应商目录勾选导入"
					if s.modelQuery != "" {
						hint = "换一个关键字试试，或清空搜索后再添加"
					}
					emptyPanel(c, iconModels(), "没有匹配的模型", hint, func() {
						if primaryIconButton(c, iconPlus(), "添加模型").Clicked() {
							s.openModelForm()
						}
					})
				})
			})
			return
		}

		// Three columns is the wide reading; at the minimum window a card is
		// only ~180px, which clips the price numerals ("$0...."). Use two
		// columns below 900 so every price and context line stays readable.
		columns := 3
		if w, _ := c.Size(); w < 900 {
			columns = 2
		}
		gui.Grid(c).FillWidth().Columns(columns).Gap(spM).Children(func() {
			for i, m := range rows {
				s.modelCard(c, i, m)
			}
			// The trailing dashed tile keeps "add one more" one click away.
			gui.Column(c).FillWidth().Children(func() {
				dashedAction(c, "添加模型", "或从上游拉取目录", func() { s.openModelForm() })
			})
		})
	})
}

// defaultCapFilter maps the chip label to its filter value; 全部 means none.
func defaultCapFilter(facet string) string {
	if facet == "全部" {
		return ""
	}
	return facet
}

// capChipButton renders one capability facet with its whole-set count and
// reports whether it was chosen.
func (s *uiState) capChipButton(c *gui.Context, facet string) bool {
	count := 0
	for _, m := range s.modelsAll {
		switch facet {
		case "流式":
			if m.SupportsStream {
				count++
			}
		case "工具":
			if m.SupportsTools {
				count++
			}
		case "视觉":
			if m.SupportsVision {
				count++
			}
		default:
			count++
		}
	}
	label := facet + " " + fmtInt(int64(count))
	active := s.modelCapFilter == defaultCapFilter(facet) ||
		(facet == "全部" && s.modelCapFilter == "")
	return facetChip(c, label, active)
}

// modelProviderName is the provider select's current label.
func (s *uiState) modelProviderName(ids []int64) string {
	for i, id := range ids {
		if id == s.modelProviderFilter && i < len(ids) {
			if i == 0 {
				return "全部供应商"
			}
			for _, p := range s.providers {
				if p.ID == id {
					return p.Name
				}
			}
		}
	}
	return "全部供应商"
}

// modelCard is one model of the grid. The display name carries the weight, the
// public id (the string a client sends) sits under it in mono, the
// capabilities and the three prices sit on one band each, and the routing
// verdict closes the card — the order the design reads top to bottom.
func (s *uiState) modelCard(c *gui.Context, index int, m admin.ModelView) {
	t := c.Theme()
	surface(c, func() {
		// Header: the display name and the card's actions.
		gui.Row(c).FillWidth().Padding(10, spM).Gap(spS).
			BorderWidth(0, 0, 1, 0).BorderColor(t.Border).
			AlignItems(gui.Center).Children(func() {
			gui.Column(c).Grow(1).Gap(1).Children(func() {
				gui.Text(c, m.DisplayName).FontSize(fsBody).Bold().SingleLine().
					Tooltip(m.DisplayName)
				gui.Text(c, m.PublicName).FontSize(fsMicro).Font(monoFamily).
					TextColor(t.TextMuted).SingleLine().Tooltip(m.PublicName)
			})
			s.modelActions(c, index, m)
		})

		panelBody(c, func() {
			gui.Row(c).FillWidth().Gap(spXS).AlignItems(gui.Center).Children(func() {
				tag(c, m.ProviderName, textSecondary(t), t.SurfaceHover)
				gui.Text(c, protocolLabel(m.UpstreamProtocol)).FontSize(fsMicro).
					Font(monoFamily).TextColor(t.TextMuted).SingleLine()
			})
			gui.Row(c).FillWidth().Gap(spXS).Wrap().Children(func() {
				capChip(c, m.SupportsStream, "流式")
				capChip(c, m.SupportsTools, "工具")
				capChip(c, m.SupportsVision, "视觉")
			})
			gui.Row(c).FillWidth().Padding(spS, spM).Radius(5).
				Background(t.SurfaceHover).Gap(spL).Children(func() {
				priceCell(c, "输入", m.InputPrice)
				priceCell(c, "输出", m.OutputPrice)
				priceCell(c, "缓存", m.CachedInputPrice)
			})
			context := "上下文未设置"
			if m.ContextWindow > 0 || m.MaxTokens > 0 {
				context = fmt.Sprintf("%s 上下文 · %s 输出",
					fmtTokens(int64(m.ContextWindow)), fmtTokens(int64(m.MaxTokens)))
			}
			if members := s.modelMemberCount(m.ID); members > 0 {
				context += fmt.Sprintf(" · 成员 %d", members)
			}
			gui.Text(c, context).FontSize(fsMicro).TextColor(t.TextMuted).
				SingleLine()
		})

		// The verdict band closes the card under its own rule.
		gui.Row(c).FillWidth().Padding(8, spM).Gap(spS).
			BorderWidth(1, 0, 0, 0).BorderColor(t.Border).
			AlignItems(gui.Center).Children(func() {
			if !m.Enabled {
				statusBadge(c, t.TextMuted, "已停用")
				return
			}
			routablePill(c, m.Routable, m.RoutableReason, false)
			gui.Spacer(c)
			if m.Routable {
				statusBadge(c, t.Success, "可调度")
			}
		})
	})
}

// priceCell is one column of a model card's price band: a quiet label over a
// mono numeral, so three prices read as a strip instead of a sentence.
func priceCell(c *gui.Context, label string, value float64) {
	t := c.Theme()
	gui.Column(c).Grow(1).Gap(0).Children(func() {
		gui.Text(c, label).FontSize(fsMicro).TextColor(t.TextMuted).SingleLine()
		text := "$" + fmtMoney(value)
		if value == 0 {
			text = "—"
		}
		gui.Text(c, text).FontSize(fsBody).Bold().Font(monoFamily).SingleLine()
	})
}

// modelMemberCount counts the route models that include this model.
func (s *uiState) modelMemberCount(modelID int64) int {
	n := 0
	for _, r := range s.routeModels {
		for _, m := range r.Members {
			if m.ModelID == modelID {
				n++
			}
		}
	}
	return n
}

// modelActions is the dropdown of one model card.
func (s *uiState) modelActions(c *gui.Context, index int, m admin.ModelView) {
	rowActions(c, func(menu *components.Menu) {
		if menu.Item("复制对外 ID").Chosen() {
			c.WriteClipboard(m.PublicName)
			s.flash("已复制到剪贴板", false)
		}
		if menu.Item("编辑").Chosen() {
			s.openEditModel(index)
		}
		label := "启用"
		if m.Enabled {
			label = "停用"
		}
		if menu.Item(label).Chosen() {
			s.toggleModel(index, !m.Enabled)
		}
		menu.Separator()
		if menu.Item("删除").Chosen() {
			s.deleteModel(index)
		}
	})
}

// modelDialog is the modal body for adding or editing a model. The public id
// is shown with its own copy button, because that string is exactly what the
// client sends in the model field; editing keeps it stable.
func (s *uiState) modelDialog(c *gui.Context) {
	t := c.Theme()
	title := "添加模型"
	if !s.modelFormIsNew {
		title = "编辑模型"
	}
	gui.Column(c).Width(600).Gap(spM).Children(func() {
		dialogHeader(c, title, "对外模型 ID 与模型能力；客户端在请求的 model 字段原样回传即可路由。")

		if s.modelFormError != "" {
			noticeLine(c, t.Danger, s.modelFormError)
		}

		if len(s.providers) == 0 {
			emptyState(c, "还没有供应商", "先到「供应商」页新建一个，再回来添加模型")
		} else {
			gui.Row(c).Gap(spM).Children(func() {
				gui.Column(c).Grow(1).Children(func() {
					fieldWith(c, "供应商", "模型归属的上游，创建后不可改", func() {
						if s.modelFormIsNew {
							label := s.modelFormProviderName()
							names := make([]string, 0, len(s.providers))
							for _, p := range s.providers {
								names = append(names, p.Name)
							}
							providerSel := selectField(c, "供应商", &label, names)
							providerSel.Trigger.FillWidth()
							if providerSel.Trigger.Changed() {
								for _, p := range s.providers {
									if p.Name == label {
										s.modelFormProviderID = p.ID
										break
									}
								}
							}
							return
						}
						gui.Text(c, s.modelFormProviderName()).FontSize(fsBody).
							TextColor(t.TextMuted).SingleLine()
					})
				})
				gui.Column(c).Width(200).Children(func() {
					fieldWith(c, "上游协议", "创建时由供应商决定，编辑不可改", func() {
						label := protocolLabel(s.modelFormProtocol)
						gui.Text(c, label).FontSize(fsBody).TextColor(t.TextMuted).SingleLine()
					})
				})
			})

			fieldWith(c, "上游模型名", "上游请求里的 model 值", func() {
				textField(c, &s.modelFormUpstream).FillWidth().
					Placeholder("例如 deepseek/deepseek-v4-flash")
			})
			fieldWith(c, "显示名", "仅用于列表展示，留空取上游名", func() {
				textField(c, &s.modelFormDisplay).FillWidth()
			})
			fieldWith(c, "对外模型 ID", "客户端在请求的 model 字段回传这一整串", func() {
				gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
					id := s.modelFormPublicName()
					if strings.TrimSpace(s.modelFormUpstream) == "" && s.modelFormIsNew {
						id = s.modelFormProviderName() + "/…"
					}
					gui.Text(c, id).FontSize(fsLabel).Font(monoFamily).Bold().
						SingleLine().Grow(1).Tooltip(id)
					copyBtn := iconButton(c, iconCopy(), "复制 ID").FontSize(fsMicro).Padding(1, 8)
					if strings.TrimSpace(s.modelFormUpstream) == "" && s.modelFormIsNew {
						copyBtn.Disabled(true)
					}
					if copyBtn.Clicked() {
						c.WriteClipboard(id)
						s.flash("已复制到剪贴板", false)
					}
				})
			})

			gui.Row(c).Gap(spM).Children(func() {
				gui.Column(c).Grow(1).Children(func() {
					fieldWith(c, "上下文", "上下文窗口 token 数", func() {
						textField(c, &s.modelFormContext).FillWidth().
							Placeholder("例如 128000")
					})
				})
				gui.Column(c).Grow(1).Children(func() {
					fieldWith(c, "最大输出", "单次生成上限 token 数", func() {
						textField(c, &s.modelFormMaxTokens).FillWidth().
							Placeholder("例如 64000")
					})
				})
			})

			gui.Row(c).Gap(spM).Children(func() {
				gui.Column(c).Grow(1).Children(func() {
					fieldWith(c, "输入价格", "每百万 token，美元", func() {
						textField(c, &s.modelFormInputPrice).FillWidth().
							Placeholder("例如 0.5")
					})
				})
				gui.Column(c).Grow(1).Children(func() {
					fieldWith(c, "缓存价格", "命中缓存的输入价格，每百万 token", func() {
						textField(c, &s.modelFormCachePrice).FillWidth().
							Placeholder("例如 0.1")
					})
				})
				gui.Column(c).Grow(1).Children(func() {
					fieldWith(c, "输出价格", "每百万 token，美元", func() {
						textField(c, &s.modelFormOutputPrice).FillWidth().
							Placeholder("例如 1.5")
					})
				})
			})

			gui.Row(c).FillWidth().Gap(spL).AlignItems(gui.Center).Children(func() {
				vision := s.modelFormVision
				components.Checkbox(c, &vision, "支持识图（视觉）")
				s.modelFormVision = vision

				tools := s.modelFormTools
				components.Checkbox(c, &tools, "支持工具调用")
				s.modelFormTools = tools

				enabled := s.modelFormEnabled
				components.Switch(c, &enabled, "启用该模型")
				s.modelFormEnabled = enabled
			})
		}

		dialogFooter(c, func() {
			if secondaryButton(c, "取消").Clicked() {
				s.modelFormOpen = false
				s.modelFormError = ""
			}
			save := primaryButton(c, "保存")
			if len(s.providers) == 0 || s.modelFormSaving {
				save.Disabled(true)
			}
			if save.Clicked() {
				s.saveModelForm()
			}
		})
	})
}

// discoverDialog is the modal body of the upstream catalogue import: pick a
// provider, fetch its /models list, check what to create.
func (s *uiState) discoverDialog(c *gui.Context) {
	t := c.Theme()
	gui.Column(c).Width(560).Gap(spM).Children(func() {
		dialogHeader(c, "从上游拉取模型",
			"调用供应商的模型目录接口（OpenAI 兼容即 /v1/models），勾选要导入的模型。")

		options := s.discoverableProviders()
		if len(options) == 0 {
			emptyState(c, "没有支持模型发现的供应商",
				"OpenAI 兼容与 Command Code 适配器支持拉取模型目录")
		} else {
			names := make([]string, 0, len(options))
			current := options[0].Name
			for _, p := range options {
				names = append(names, p.Name)
				if p.ID == s.discoverProviderID {
					current = p.Name
				}
			}
			gui.Row(c).Gap(spS).AlignItems(gui.Center).Children(func() {
				label := current
				discoverSel := selectField(c, "供应商", &label, names)
				discoverSel.Trigger.Width(260)
				if discoverSel.Trigger.Changed() {
					for _, p := range options {
						if p.Name == label {
							s.discoverProviderID = p.ID
							break
						}
					}
					s.discoverRows = nil
					s.discoverChecked = map[string]bool{}
					s.discoverError = ""
					s.discoverSummary = ""
				}
				if iconButton(c, iconDownload(), "拉取模型列表").
					Disabled(s.discoverLoading).Clicked() {
					s.fetchDiscovered()
				}
			})
		}

		if s.discoverLoading {
			gui.Row(c).Gap(spS).AlignItems(gui.Center).Children(func() {
				components.Spinner(c, components.SpinnerRing).Label("加载中")
				gui.Text(c, "正在拉取模型目录…").FontSize(fsLabel).TextColor(t.TextMuted)
			})
		}
		if s.discoverError != "" {
			noticeLine(c, t.Danger, s.discoverError)
		}
		if s.discoverSummary != "" {
			noticeLine(c, t.Success, s.discoverSummary)
		}

		if len(s.discoverRows) > 0 {
			s.discoverList(c)
		}

		dialogFooter(c, func() {
			checked := s.discoverCheckedCount()
			importBtn := primaryIconButton(c, iconDownload(), fmt.Sprintf("导入所选（%d）", checked))
			if checked == 0 || s.discoverImporting {
				importBtn.Disabled(true)
			}
			if importBtn.Clicked() {
				s.importDiscovered()
			}
			if secondaryButton(c, "关闭").Clicked() {
				s.discoverOpen = false
			}
		})
	})
}

// discoverList is the catalogue: one checkbox per upstream model, the ones
// already imported shown disabled.
func (s *uiState) discoverList(c *gui.Context) {
	t := c.Theme()
	all := true
	importable := 0
	for _, r := range s.discoverRows {
		if r.Exists {
			continue
		}
		importable++
		if !s.discoverChecked[r.UpstreamName] {
			all = false
		}
	}
	gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
		if importable > 0 {
			checked := all
			components.Checkbox(c, &checked, "全选")
			if checked != all {
				for _, r := range s.discoverRows {
					if !r.Exists {
						s.discoverChecked[r.UpstreamName] = checked
					}
				}
			}
		}
		gui.Spacer(c)
		tag(c, fmt.Sprintf("%d 个模型", len(s.discoverRows)), t.TextMuted, t.SurfaceHover)
	})
	gui.Column(c).FillWidth().Radius(6).Border(1, t.Border).Clip().Children(func() {
		gui.Scroll(c).Height(280).FillWidth().Children(func() {
			gui.Column(c).FillWidth().Children(func() {
				providerName := s.discoverProviderName()
				for i, r := range s.discoverRows {
					name := r.UpstreamName
					last := i == len(s.discoverRows)-1
					if r.Exists {
						row := dataRow(c, func() {
							checked := false
							components.Checkbox(c, &checked, name).Disabled(true)
							gui.Spacer(c)
							tag(c, "已导入", t.TextMuted, t.SurfaceHover)
						})
						if last {
							row.BorderWidth(0)
						}
						continue
					}
					checked := s.discoverChecked[name]
					row := dataRow(c, func() {
						components.Checkbox(c, &checked, name)
						// 预览导入后的对外名：供应商/上游名。
						gui.Text(c, providerName+"/"+name).FontSize(fsMicro).
							Font(monoFamily).TextColor(t.TextMuted).SingleLine().
							Grow(1)
					})
					if last {
						row.BorderWidth(0)
					}
					if checked != s.discoverChecked[name] {
						s.discoverChecked[name] = checked
					}
				}
			})
		})
	})
}

// discoverCheckedCount counts the checked, not-yet-imported models.
func (s *uiState) discoverCheckedCount() int {
	n := 0
	for _, r := range s.discoverRows {
		if !r.Exists && s.discoverChecked[r.UpstreamName] {
			n++
		}
	}
	return n
}
