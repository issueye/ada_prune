package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	gui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/learningdog1/ada_prune/internal/admin"
	components "github.com/oneo-me/onevra/source/components"
)

// chatPage is the conversation test bench: providers and their models on the
// left, a transcript and a composer on the right. The picker makes the
// gateway's provider → model hierarchy explicit; the transcript reads in a
// centred 760px column, the way a chat app keeps long answers scannable.
//
// The two sides are a split, not a fixed rail: a long provider/model id is
// worth a wider picker, and a narrow window is worth the picker folded away.
// The divider resizes the picker; the collapse toggle in the chat header folds
// it entirely when the transcript needs the room.
func (s *uiState) chatPage(c *gui.Context) {
	gui.Column(c).Grow(1).FillWidth().Padding(spL, spXL, spXL, spXL).Gap(spM).
		Children(func() {
			s.errorLine(c)
			if !s.chatPickerVisible(c) {
				s.chatColumn(c)
				return
			}
			// A gutter either side of the divider keeps the splitter's own
			// hairline from reading as a second border on the picker card.
			gui.Split(c, &s.chatPickerWidth,
				func() {
					gui.Column(c).FillHeight().Padding(0, spM, 0, 0).Children(func() {
						s.chatPicker(c)
					})
				},
				func() {
					gui.Column(c).FillHeight().Padding(0, 0, 0, spM).Children(func() {
						s.chatColumn(c)
					})
				},
			).Grow(1).FillWidth()
		})
}

// chatPickerVisible reports whether the model tree is on screen. An explicit
// fold or unfold wins; otherwise a narrow window folds the picker away, because
// below a thousand DIPs the transcript needs the width more than the tree does.
func (s *uiState) chatPickerVisible(c *gui.Context) bool {
	if s.chatPickerPinned {
		return !s.chatPickerHidden
	}
	width, _ := c.Size()
	return width >= 1000
}

// setChatPickerVisible records the operator's fold choice, which survives a
// later resize in either direction.
func (s *uiState) setChatPickerVisible(shown bool) {
	s.chatPickerPinned = true
	s.chatPickerHidden = !shown
}

// chatCompact reports whether the chat column is narrow enough to drop its
// secondary context (the model id, the keyboard hint, the provider name). The
// window width alone is a poor proxy: an open picker takes ~300 DIPs, so a
// 1200-wide window can leave the transcript less room than a 1000-wide one
// whose picker folded away.
func (s *uiState) chatCompact(c *gui.Context) bool {
	width, _ := c.Size()
	if s.chatPickerVisible(c) {
		return width < 1250
	}
	return width < 1000
}

// chatPicker is the left column: a search box, every provider as a collapsible
// group, every model as a row under it, and the current choice pinned to the
// bottom. The selected model is the only filled row; its provider header keeps
// a fainter tint, so the page never has to say which one the composer uses.
//
// MyGo v0.7.4's ui.Tree was checked first: a TreeItem draws a single-line
// label, with no room for the avatar, the id under the display name or the
// routing dot this picker needs. ui.Outline was checked next: its row choice
// follows the visible rows, so folding the provider that owns the chosen model
// changes the choice to the provider. The model choice here must survive
// folding, so the two levels are built from rows and a collapse set.
func (s *uiState) chatPicker(c *gui.Context) {
	surfaceFill(c, func() {
		panelHeader(c, "供应商与模型", "", func() {
			countBadge(c, fmt.Sprintf("%d", len(s.models)))
		})
		gui.Box(c).FillWidth().Padding(spS, spM).Children(func() {
			gui.SearchField(c, &s.chatQuery).FillWidth().
				Placeholder("搜索模型或供应商").Label("搜索模型或供应商")
		})
		gui.Divider(c)

		gui.Scroll(c).Grow(1).FillWidth().Children(func() {
			gui.Column(c).FillWidth().Padding(spXS, spS, spXS, spS).Gap(1).Children(func() {
				if len(s.providers) == 0 {
					gui.Column(c).FillWidth().Padding(spS).Gap(spS).Children(func() {
						emptyState(c, "还没有供应商", "先接一个上游，再回来测试对话")
						if iconButton(c, iconPlus(), "新建供应商").Clicked() {
							s.openNewProvider()
						}
					})
					return
				}
				shown := 0
				for _, p := range s.providers {
					if s.chatProviderGroup(c, p) {
						shown++
					}
				}
				if shown == 0 {
					emptyState(c, "没有匹配的模型", "换一个关键字，或清空搜索后再选")
				}
			})
		})

		gui.Divider(c)
		s.chatPickerFooter(c)
	})
}

// chatProviderGroup draws one provider header and, while unfolded, its models.
// It reports whether the group was drawn, so the picker can say "没有匹配".
func (s *uiState) chatProviderGroup(c *gui.Context, p admin.ProviderView) bool {
	t := c.Theme()
	models := s.chatVisibleModels(p)
	if !s.chatGroupVisible(p, models) {
		return false
	}
	collapsed := s.chatProviderCollapsed(p.ID)
	// A search result unfolds itself: hiding a match behind a fold the operator
	// forgot about would look like the search found nothing.
	if s.chatSearchActive() && len(models) > 0 {
		collapsed = false
	}
	current := p.ID == s.chatProviderID

	row := gui.Row(c).Key(fmt.Sprintf("chat-provider-%d", p.ID)).FillWidth().
		Height(30).Padding(0, 6).Radius(5).Gap(6).AlignItems(gui.Center).
		Focusable().Cursor(gui.CursorPointer)
	if current {
		row.Background(accentWash(t))
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	arrowClicked := false
	row.Children(func() {
		chevron := iconChevronDown()
		if collapsed {
			chevron = iconChevronRight()
		}
		if len(models) > 0 {
			// The arrow is the fold gesture; the name beside it chooses the
			// provider. Keeping them separate stops a choice from folding it.
			fold := components.IconButton(c, chevron, "折叠或展开 "+p.Name, components.IconButtonCompact)
			arrowClicked = fold.Clicked()
			if arrowClicked {
				s.toggleChatFold(p.ID)
			}
		} else {
			gui.Box(c).Size(16, 16)
		}
		chatAvatar(c, p.Kind, 20)
		gui.Text(c, p.Name).FontSize(fsBody).Bold().Grow(1).SingleLine().Tooltip(p.Name)
		gui.Text(c, fmt.Sprintf("%d", len(models))).FontSize(fsLabel).Font(monoFamily).
			TextColor(t.TextMuted)
		chatStatusDot(c, p.Routable, p.RoutableReason)
	})
	if !arrowClicked && (row.Clicked() || row.Shortcut(0, gui.KeyEnter) || row.Shortcut(0, gui.KeySpace)) {
		s.selectChatProvider(p.ID)
	}

	if collapsed {
		return true
	}
	if len(models) == 0 {
		gui.Text(c, "暂无模型").FontSize(fsLabel).TextColor(t.TextMuted).
			Padding(2, 8).PaddingStart(38)
		return true
	}
	for _, m := range models {
		s.chatModelRow(c, m)
	}
	return true
}

// chatModelRow is one selectable model: display name over its public id, with
// the routing state and the declared context window in a fixed right column.
func (s *uiState) chatModelRow(c *gui.Context, m admin.ModelView) {
	t := c.Theme()
	selected := m.PublicName == s.chatModel

	row := gui.Row(c).Key("chat-model-"+m.PublicName).FillWidth().MinHeight(44).
		Padding(3, 6).PaddingStart(26).Radius(5).Gap(spS).AlignItems(gui.Center).
		Focusable().Cursor(gui.CursorPointer)
	if selected {
		row.Background(accentWash(t))
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		if selected {
			gui.Box(c).Size(3, 16).Radius(2).Background(t.Accent)
		}
		nameTone := t.Text
		if selected {
			nameTone = accentInk(t)
		}
		gui.Column(c).Grow(1).Gap(1).Children(func() {
			gui.Text(c, m.DisplayName).FontSize(fsBody).Bold().TextColor(nameTone).
				SingleLine().Tooltip(m.DisplayName)
			gui.Text(c, m.PublicName).FontSize(fsLabel).Font(monoFamily).TextColor(t.TextMuted).
				SingleLine().Tooltip(m.PublicName)
		})
		gui.Column(c).AlignItems(gui.End).Gap(2).Children(func() {
			chatStatusDot(c, m.Routable, m.RoutableReason)
			if label := chatContextLabel(&m); label != "" {
				gui.Text(c, label).FontSize(fsLabel).Font(monoFamily).TextColor(t.TextMuted)
			}
		})
	})
	if row.Clicked() || row.Shortcut(0, gui.KeyEnter) || row.Shortcut(0, gui.KeySpace) {
		s.selectChatModel(m)
	}
}

// chatPickerFooter names the current choice and what it costs, so the operator
// can confirm the pick without reading the tree again.
func (s *uiState) chatPickerFooter(c *gui.Context) {
	t := c.Theme()
	m, ok := s.chatPickerSummary()
	if !ok {
		gui.Column(c).Padding(spM).Gap(spS).Children(func() {
			gui.Text(c, "尚未选择模型").FontSize(fsLabel).TextColor(t.TextMuted)
			if iconButton(c, iconModels(), "前往模型页").FontSize(fsLabel).Padding(2, 8).Clicked() {
				s.navigate("/models")
			}
		})
		return
	}
	gui.Column(c).Padding(spM).Gap(3).Children(func() {
		gui.Row(c).Gap(spS).AlignItems(gui.Center).Children(func() {
			chatStatusDot(c, m.Routable, m.RoutableReason)
			gui.Text(c, m.DisplayName).FontSize(fsLabel).Bold().Grow(1).
				SingleLine().Tooltip(m.DisplayName)
			if label := chatContextLabel(&m); label != "" {
				gui.Text(c, label).FontSize(fsLabel).Font(monoFamily).TextColor(t.TextMuted)
			}
		})
		gui.Text(c, m.PublicName).FontSize(fsLabel).Font(monoFamily).TextColor(t.TextMuted).
			SingleLine().Tooltip(m.PublicName)
		gui.Text(c, chatPriceLine(m)).FontSize(fsLabel).TextColor(t.TextMuted).SingleLine()
		gui.Text(c, chatCapabilityLine(m)).FontSize(fsLabel).TextColor(t.TextMuted).SingleLine()
		if !m.Routable && m.RoutableReason != "" {
			reason := routableReasonLabel(m.RoutableReason)
			gui.Text(c, reason).FontSize(fsLabel).TextColor(t.Warning).SingleLine().Tooltip(reason)
		}
	})
}

// chatColumn is the right side: session controls, the transcript and the
// composer.
func (s *uiState) chatColumn(c *gui.Context) {
	gui.Column(c).Grow(1).FillHeight().Gap(spS).Children(func() {
		s.chatHead(c)
		s.chatTranscript(c)
		s.chatJumpToLatest(c)
		s.chatComposer(c)
	})
}

// chatHead carries the session-level controls: the whole conversation, not a
// single turn. The model itself is named in the composer. A narrow window drops
// the id and the keyboard hint: they are context, not controls, and wrapping
// them would push the toggles off the row.
func (s *uiState) chatHead(c *gui.Context) {
	t := c.Theme()
	compact := s.chatCompact(c)
	gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Padding(0, 2).Children(func() {
		if s.chatPickerVisible(c) {
			if glyphButton(c, iconChevronLeft(), "收起模型选择器", "收起模型选择器").Clicked() {
				s.setChatPickerVisible(false)
			}
		} else if iconButton(c, iconChevronRight(), "选择模型").FontSize(fsLabel).
			Padding(1, 6).Clicked() {
			// The way back has to be visible: the picker's own header is gone.
			s.setChatPickerVisible(true)
		}
		if !compact {
			gui.Text(c, "会话").FontSize(fsCard).Bold().SingleLine()
		}
		if n := s.chatTurnsCount(); n > 0 {
			tag(c, fmt.Sprintf("%d 轮", n), t.TextMuted, t.SurfaceHover)
		}
		if m := s.chatSelectedModel(); m != nil && !compact {
			gui.Text(c, "·").FontSize(fsLabel).TextColor(t.TextMuted)
			// The id is context, not a control: cap it so a long
			// provider-namespaced name cannot squeeze the toggles beside it.
			gui.Text(c, m.PublicName).FontSize(fsLabel).Font(monoFamily).TextColor(t.TextMuted).
				MaxWidth(220).SingleLine().Tooltip(m.PublicName)
		}
		if s.chatSending {
			components.Spinner(c, components.SpinnerRing).Label("加载中")
			if !compact {
				gui.Text(c, "等待上游").FontSize(fsLabel).TextColor(t.TextMuted).SingleLine()
			}
		}
		gui.Spacer(c)

		model := s.chatSelectedModel()
		stream := s.chatEffectiveStream(model)
		toggle := components.Switch(c, &stream, "流式", components.SwitchOptions{Compact: true})
		if !s.chatCanStream(model) {
			toggle.Disabled(true)
		}
		if toggle.Changed() {
			s.chatStreamOn = stream
		}
		// While a turn runs the head already carries a spinner and the
		// waiting label; the keyboard hint yields that room rather than
		// squeezing the controls into ellipses.
		if !compact && !s.chatSending {
			gui.Text(c, "Enter 发送 · Shift+Enter 换行").FontSize(fsLabel).
				TextColor(t.TextMuted).SingleLine()
		}
		if len(s.chatMessages) > 0 {
			if compact {
				clear := components.IconButton(c, iconTrash(), "清空", components.IconButtonCompact)
				if clear.Clicked() {
					s.clearChat()
				}
			} else {
				clear := components.Button(c, "", components.ButtonGhost).Label("清空").
					Gap(t.Space(1.5))
				clear.Children(func() {
					buttonIcon(c, iconTrash())
					components.Text(c, "清空").SingleLine()
				})
				if clear.Clicked() {
					s.clearChat()
				}
			}
		}
	})
}

// chatTranscript is the message area. Empty, it explains what to do next; with
// messages it follows the newest turn and keeps every row inside one centred
// reading column.
func (s *uiState) chatTranscript(c *gui.Context) {
	if len(s.chatMessages) == 0 {
		s.chatEmpty(c)
		return
	}
	s.chatList.FollowEnd = true
	s.chatList.Key = func(i int) any {
		if i >= 0 && i < len(s.chatMessages) {
			return s.chatMessages[i].ID
		}
		return i
	}
	gui.List(c, &s.chatList, len(s.chatMessages), func(i int) {
		if i >= 0 && i < len(s.chatMessages) {
			s.chatMessageRow(c, i, s.chatMessages[i])
		}
	}).Grow(1).FillWidth().Padding(spS, spL, spS, spL).Gap(spM).Justify(gui.End)
}

// chatJumpToLatest appears only while the reader is away from the end: a long
// answer should never trap the operator above the newest turn, and scrolling
// back restores the list's own follow behaviour.
func (s *uiState) chatJumpToLatest(c *gui.Context) {
	if len(s.chatMessages) == 0 || s.chatList.AtEnd() {
		return
	}
	gui.Row(c).FillWidth().Justify(gui.Center).Children(func() {
		if iconButton(c, iconChevronDown(), "回到最新").FontSize(fsLabel).
			Padding(1, 8).Clicked() {
			s.chatList.ScrollToEnd()
		}
	})
}

// chatMessageRow draws one turn inside the centred reading column: the
// operator's message is a right-aligned bubble, the answer an open block with
// its model, actions and usage. A day boundary opens a dated divider, the way
// a long session keeps its place.
func (s *uiState) chatMessageRow(c *gui.Context, i int, m chatMessage) {
	if m.Started.IsZero() {
		if m.Role == "user" {
			s.chatUserMessage(c, m)
		} else {
			s.chatAnswer(c, m)
		}
		return
	}
	switch {
	case i == 0:
		chatDayDivider(c, chatDayLabel(m.Started)+" · 新会话")
	case !sameChatDay(s.chatMessages[i-1].Started, m.Started):
		chatDayDivider(c, chatDayLabel(m.Started))
	}
	if m.Role == "user" {
		s.chatUserMessage(c, m)
		return
	}
	s.chatAnswer(c, m)
}

// chatDayDivider separates two readings of the same conversation: a hairline
// either side of the day and time, inside the reading column.
func chatDayDivider(c *gui.Context, label string) {
	t := c.Theme()
	gui.Row(c).FillWidth().Justify(gui.Center).Children(func() {
		gui.Row(c).MaxWidth(760).FillWidth().Gap(spM).AlignItems(gui.Center).Children(func() {
			gui.Box(c).Grow(1).Height(1).Background(t.Border)
			gui.Text(c, label).FontSize(fsLabel).TextColor(t.TextMuted).SingleLine()
			gui.Box(c).Grow(1).Height(1).Background(t.Border)
		})
	})
}

// chatDayLabel is the divider's caption: 今天 and 昨天 by name, the date
// otherwise, always with the clock time.
func chatDayLabel(when time.Time) string {
	now := time.Now()
	switch {
	case sameChatDay(when, now):
		return "今天 " + when.Format("15:04")
	case sameChatDay(when, now.AddDate(0, 0, -1)):
		return "昨天 " + when.Format("15:04")
	default:
		return when.Format("01-02 15:04")
	}
}

// sameChatDay compares two instants by local calendar day.
func sameChatDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// chatEmpty is the empty state: with a model it invites the first message and
// offers three prompts; without one it says where to get one. Every empty state
// carries the action that fills it.
func (s *uiState) chatEmpty(c *gui.Context) {
	t := c.Theme()
	model := s.chatSelectedModel()
	gui.Column(c).Grow(1).FillWidth().Center().Gap(spM).Children(func() {
		tone := t.Accent
		title := "直接发一条消息试试"
		hint := "消息经网关转发给上游，并写入请求日志。"
		if len(s.providers) == 0 {
			tone = t.Warning
			title = "还没有供应商"
			hint = "先接一个上游，再回来测试对话。"
		} else if model == nil {
			tone = t.Warning
			// The picker folds away on narrow windows, so the empty state
			// must not point at a column that may not be there.
			title = "还没有可用的模型"
			hint = "在「模型」页添加模型，或从上游目录拉取后再回来。"
		}
		gui.Box(c).Size(48, 48).Radius(12).Center().Background(accentWash(t)).
			Children(func() {
				gui.Icon(c, iconChat()).FontSize(fsKPI).TextColor(tone)
			})
		gui.Text(c, title).FontSize(fsSection).Bold()
		gui.Text(c, hint).FontSize(fsLabel).TextColor(t.TextMuted)
		if model != nil {
			gui.Row(c).Gap(6).AlignItems(gui.Center).Children(func() {
				chatAvatar(c, model.ProviderKind, 18)
				gui.Text(c, model.DisplayName).FontSize(fsLabel).TextColor(t.TextMuted)
				if label := chatContextLabel(model); label != "" {
					tag(c, label+" 上下文", t.TextMuted, t.SurfaceHover)
				}
				if s.chatEffectiveStream(model) {
					pill(c, "流式", infoTone(t), infoTone(t).Alpha(0.12))
				}
			})
			gui.Row(c).Gap(spS).Wrap().Justify(gui.Center).Padding(spXS, 0).
				Children(func() {
					for _, prompt := range chatPrompts {
						if outlineButton(c, prompt).FontSize(fsBody).Clicked() {
							s.chatDraft = prompt
						}
					}
				})
			chatKeycap(c, "Enter", "发送")
			return
		}
		gui.Row(c).Gap(spS).Padding(spXS, 0).Children(func() {
			if len(s.providers) == 0 {
				if primaryIconButton(c, iconPlus(), "新建供应商").Clicked() {
					s.openNewProvider()
				}
				return
			}
			if primaryIconButton(c, iconModels(), "前往模型页").Clicked() {
				s.navigate("/models")
			}
			if iconButton(c, iconPlus(), "新建供应商").Clicked() {
				s.openNewProvider()
			}
		})
	})
}

// chatPrompts are the example prompts the empty state offers: short, distinct
// shapes (answer, summarise, structured output) rather than three variants of
// one.
var chatPrompts = []string{"介绍一下你自己", "用 20 字总结这段话", "返回一段 JSON"}

// chatKeycap is one key and what it does, the palette's keyboard signature.
func chatKeycap(c *gui.Context, key, action string) {
	t := c.Theme()
	gui.Row(c).Gap(5).AlignItems(gui.Center).Children(func() {
		gui.Box(c).Height(20).Padding(0, 6).Radius(4).Center().
			Background(t.TextMuted.Alpha(0.08)).Border(1, t.Border).Children(func() {
			gui.Text(c, key).FontSize(fsLabel).Font(monoFamily).TextColor(t.TextMuted)
		})
		gui.Text(c, action).FontSize(fsLabel).TextColor(t.TextMuted)
	})
}

// chatUserMessage is the operator's turn: a compact bubble at the end of the
// column, so the conversation reads as a dialogue without tinting the row.
func (s *uiState) chatUserMessage(c *gui.Context, m chatMessage) {
	t := c.Theme()
	gui.Row(c).FillWidth().Justify(gui.Center).Children(func() {
		gui.Column(c).MaxWidth(760).FillWidth().Children(func() {
			gui.Row(c).FillWidth().Justify(gui.End).Children(func() {
				gui.Column(c).MaxWidthPercent(78).Padding(7, 11).Gap(2).Radius(8).
					Background(accentWash(t)).Children(func() {
					gui.Text(c, m.Text).FontSize(fsBody).LineHeight(1.45).Selectable()
					if stamp := chatMessageTime(m.Started); stamp != "" {
						gui.Text(c, stamp).FontSize(fsMicro).Font(monoFamily).TextColor(t.TextMuted).
							TextAlign(gui.End).FillWidth()
					}
				})
			})
		})
	})
}

// chatAnswer is one assistant turn: who answered, how it is going, what it
// said, and the actions that make the turn reusable (copy, retry).
func (s *uiState) chatAnswer(c *gui.Context, m chatMessage) {
	t := c.Theme()
	compact := s.chatCompact(c)
	// Markdown's default link color is the accent fill, which is too heavy on
	// the night ground; accentInk is the readable sibling of the same hue.
	s.chatMD.Theme = &markdown.Theme{Link: accentInk(t)}
	gui.Row(c).FillWidth().Justify(gui.Center).Children(func() {
		gui.Column(c).MaxWidth(760).FillWidth().Gap(3).Children(func() {
			gui.Row(c).FillWidth().Gap(6).AlignItems(gui.Center).Children(func() {
				chatAvatar(c, m.ProviderKind, 18)
				if !compact {
					gui.Text(c, m.Provider).FontSize(fsLabel).Bold().TextColor(t.TextMuted).
						MaxWidth(140).SingleLine()
					gui.Text(c, "/").FontSize(fsLabel).TextColor(t.TextMuted)
				}
				name := m.DisplayName
				if name == "" {
					name = m.Model
				}
				nameWidth := float32(240)
				if compact {
					nameWidth = 120
				}
				gui.Text(c, name).FontSize(fsLabel).Bold().
					TextColor(textSecondary(t)).MaxWidth(nameWidth).
					SingleLine().Tooltip(m.Model)
				if stamp := chatMessageTime(m.Started); stamp != "" {
					gui.Text(c, stamp).FontSize(fsLabel).Font(monoFamily).TextColor(t.TextMuted).
						SingleLine()
				}
				switch {
				case m.Pending:
					// A live turn says so even before its first byte: the
					// spinner above is the global signal, this one is this
					// answer's, with how much has actually arrived.
					pill(c, "生成中", infoTone(t), infoTone(t).Alpha(0.12))
					if !compact {
						if n := len([]rune(m.Text)); n > 0 {
							gui.Text(c, fmt.Sprintf("已接收 %d 字", n)).FontSize(fsLabel).
								TextColor(t.TextMuted).SingleLine()
						}
						if elapsed := chatElapsed(m); elapsed != "" {
							gui.Text(c, elapsed).FontSize(fsLabel).Font(monoFamily).
								TextColor(t.TextMuted).SingleLine()
						}
					}
				case m.Stopped:
					pill(c, "已停止", t.Warning, t.Warning.Alpha(0.12))
				case m.ErrText != "":
					if m.ErrStatus > 0 {
						statusPillCode(c, int64(m.ErrStatus), false)
					}
					if m.ErrType != "" {
						pill(c, m.ErrType, t.Danger, t.Danger.Alpha(0.12))
					}
				case m.Stream:
					// A settled streamed answer keeps the mode it was sent
					// with, so flipping the toggle does not relabel history.
					pill(c, "流式", infoTone(t), infoTone(t).Alpha(0.12))
				}
				gui.Spacer(c)
				if !m.Pending && m.Text != "" {
					// A narrow answer head is already carrying a name, a time
					// and a mode pill; the two actions stay reachable as glyphs
					// whose labels are still their accessible names.
					var copyBtn gui.Element
					if compact {
						copyBtn = glyphButton(c, iconCopy(), "复制", "复制回答")
					} else {
						copyBtn = iconButton(c, iconCopy(), "复制").FontSize(fsLabel).Padding(1, 6)
					}
					if copyBtn.Clicked() {
						c.WriteClipboard(m.Text)
						s.flash("已复制到剪贴板", false)
					}
				}
				if !m.Pending {
					var retry gui.Element
					if compact {
						retry = glyphButton(c, iconUndo(), "重试", "重新发送同一个提问")
					} else {
						retry = iconButton(c, iconUndo(), "重试").FontSize(fsLabel).Padding(1, 6)
					}
					if s.chatSending {
						retry.Disabled(true)
					}
					if retry.Clicked() {
						s.retryChat(m.ID)
					}
				}
			})

			// The body is indented under the name, so an answer reads as that
			// model's text rather than as a new page section.
			gui.Column(c).FillWidth().Padding(0, 0, 0, 26).Gap(4).Children(func() {
				// Partial text stays readable when a stream fails: it is often
				// the only clue about where the upstream stopped. Answers are
				// Markdown, so fences, tables and links read as themselves;
				// Stream gives a live turn the same treatment with a smooth
				// reveal instead of plain text that repaints whole.
				if m.Text != "" {
					if m.Pending {
						markdown.Stream(c, m.Text, &s.chatMD)
					} else {
						markdown.View(c, m.Text, &s.chatMD)
					}
				}
				if m.ErrText != "" {
					s.chatErrorBlock(c, m)
				} else if m.Text == "" {
					if m.Pending {
						gui.Text(c, "等待上游首个字节…").FontSize(fsBody).TextColor(t.TextMuted)
					} else {
						gui.Text(c, "上游返回了空文本").FontSize(fsBody).TextColor(t.TextMuted)
					}
				}
				if !m.Pending && m.Stopped {
					gui.Text(c, "已停止生成；本轮不会进入后续上下文。").
						FontSize(fsLabel).TextColor(t.TextMuted)
				}
			})
			if !m.Pending {
				gui.Column(c).FillWidth().Padding(0, 0, 0, 26).Children(func() {
					s.chatUsageLine(c, m)
				})
			}
		})
	})
}

// chatErrorBlock reports a failed turn with the gateway's status and type, and
// offers the same prompt again.
func (s *uiState) chatErrorBlock(c *gui.Context, m chatMessage) {
	t := c.Theme()
	gui.Column(c).FillWidth().Padding(8, spM).Gap(spXS).Radius(6).
		Background(washTone(t.Danger)).Border(1, t.Danger.Alpha(0.28)).
		Children(func() {
			gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
				gui.Icon(c, iconWarning()).FontSize(fsLabel).TextColor(t.Danger).Label("失败")
				gui.Text(c, m.ErrText).FontSize(fsBody).TextColor(t.Danger).Grow(1).
					LineHeight(1.4)
			})
			gui.Text(c, "失败的一轮保留在界面上，但不会进入下一次请求的上下文。").
				FontSize(fsMicro).TextColor(t.TextMuted).LineHeight(1.4)
		})
}

// chatUsageLine is the accounting of one successful turn: what it cost and how
// long the upstream took, read off the same numbers the request log stores.
func (s *uiState) chatUsageLine(c *gui.Context, m chatMessage) {
	t := c.Theme()
	var parts []string
	if m.PromptTokens > 0 {
		parts = append(parts, "输入 "+fmtInt(int64(m.PromptTokens)))
	}
	if m.CompletionTokens > 0 {
		parts = append(parts, "输出 "+fmtInt(int64(m.CompletionTokens)))
	}
	if m.CachedTokens > 0 {
		parts = append(parts, "缓存 "+fmtInt(int64(m.CachedTokens)))
	}
	if m.Cost > 0 {
		parts = append(parts, "费用 $"+fmtMoney(m.Cost))
	}
	if m.TTFT > 0 {
		parts = append(parts, "首字 "+fmtDuration(m.TTFT.Milliseconds()))
	}
	if m.Duration > 0 {
		parts = append(parts, "耗时 "+fmtDuration(m.Duration.Milliseconds()))
	}
	if m.FinishReason != "" {
		parts = append(parts, "finish "+m.FinishReason)
	}
	if len(parts) == 0 {
		return
	}
	gui.Row(c).Gap(spM).Wrap().Children(func() {
		for _, part := range parts {
			gui.Text(c, part).FontSize(fsLabel).Font(monoFamily).TextColor(t.TextMuted)
		}
	})
}

// chatComposer is the input card: the model it will send to, a growing text
// area, the context it carries, and one round button that becomes stop while a
// turn is live.
func (s *uiState) chatComposer(c *gui.Context) {
	t := c.Theme()
	model := s.chatSelectedModel()
	compact := s.chatCompact(c)
	gui.Row(c).FillWidth().Justify(gui.Center).Children(func() {
		gui.Column(c).MaxWidth(760).FillWidth().Padding(spM).Gap(spS).Radius(cardRadius).
			Shrink(0).Background(t.Surface).Border(1, t.Border).
			Shadow(0, 2, 10, 0, gui.RGBA(16, 24, 40, 0.05)).Children(func() {
			gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
				s.chatComposerModel(c, model)
				s.chatParamChips(c)
				gui.Spacer(c)
				if !compact {
					s.chatContextMeter(c, model)
				}
			})

			// The field and its one action share a row: the button sits at the
			// field's right edge, bottom-aligned so it stays put while the
			// textarea grows, rather than under the hint line.
			gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.End).Children(func() {
				// The input keeps its own hairline box: the composer's card
				// holds the controls, the box holds what is being typed.
				gui.Column(c).Grow(1).Shrink(1).Padding(6, 10).Radius(8).
					Border(1, t.Border).Background(t.Surface).Children(func() {
					input := gui.TextAreaBase(c, &s.chatDraft).FillWidth().Lines(1, 6).
						Padding(0, 0).Placeholder("输入一条测试消息…").Label("测试消息").AutoFocus()
					input.OnTextKey(func(k gui.TextKey) bool {
						if k.Key == gui.KeyEnter && k.Mods == 0 {
							if s.sendChat() {
								k.SetText("")
							}
							return true
						}
						return false
					})
				})
				s.chatSendControl(c, model)
			})

			gui.Row(c).FillWidth().Height(30).Gap(spS).AlignItems(gui.Center).Children(func() {
				hint := "发送会写入 /ui/chat-test · 失败或停止的一轮不进上下文"
				if compact {
					hint = "会写入请求日志 · 失败 / 停止不进上下文"
				}
				gui.Icon(c, iconLogs()).FontSize(fsLabel).TextColor(t.TextMuted)
				gui.Text(c, hint).FontSize(fsLabel).TextColor(t.TextMuted).Grow(1).SingleLine().
					Tooltip("发送会写入 /ui/chat-test · 失败或停止的一轮不进上下文")
				if n := s.chatDraftTokens(); n > 0 {
					gui.Text(c, fmt.Sprintf("草稿约 %d tokens", n)).
						FontSize(fsLabel).Font(monoFamily).TextColor(t.TextMuted).SingleLine()
				}
			})
		})
	})
}

// chatSendControl is the round action beside the input: send while the draft
// can go, stop while a turn is live. The button's own padding is cleared so the
// glyph centres in the circle instead of riding the theme's text padding; the
// send arrow is drawn a step larger and bolder than a label-sized icon because
// it is the only thing on the button.
func (s *uiState) chatSendControl(c *gui.Context, model *admin.ModelView) {
	t := c.Theme()
	b := gui.Button(c, "").Size(32, 32).Radius(16).Padding(0).Center().Shrink(0)

	if s.chatSending {
		b.Background(t.Danger.Alpha(0.14)).Border(1, t.Danger.Alpha(0.30))
		if b.Hovered() {
			b.Background(t.Danger.Alpha(0.22))
		}
		b.Children(func() {
			gui.Box(c).Size(11, 11).Radius(2.5).Background(t.Danger)
		})
		b.Label("停止生成").Tooltip("停止生成")
		if b.Clicked() {
			s.stopChat()
		}
		return
	}

	ready := model != nil && strings.TrimSpace(s.chatDraft) != ""
	if ready {
		bg := t.Accent
		switch {
		case b.Pressed():
			bg = t.AccentPressed
		case b.Hovered():
			bg = t.AccentHover
		}
		b.Background(bg)
	} else {
		// Disabled buttons draw at half opacity, so the source colors are a
		// step stronger than the result: a faint surface and a legible glyph.
		b.Background(t.Border).Border(1, t.Border)
	}
	tone := t.AccentText
	if !ready {
		tone = t.Text
	}
	b.Children(func() {
		gui.Icon(c, iconSend()).FontSize(16).TextColor(tone)
	})
	b.Label("发送消息").Tooltip("发送 (Enter)")
	b.Disabled(!ready)
	if b.Clicked() {
		s.sendChat()
	}
}

// chatParamChips are the two sampling knobs above the input: temperature and
// the output cap. Each opens a short list of named presets rather than a free
// number, so a test turn stays one click and the value always reads the same.
func (s *uiState) chatParamChips(c *gui.Context) {
	tempLabel := "温度 " + chatTemperatureLabel(s.chatTemperature)
	components.MenuButton(c, components.Button(c, tempLabel, components.ButtonGhost).
		FontSize(fsLabel), func(menu *components.Menu) {
		for _, v := range []float64{0, 0.3, 0.7, 1} {
			label := "温度 " + chatTemperatureLabel(v)
			if menu.Item(label).Chosen() {
				s.chatTemperature = v
			}
		}
	})

	maxLabel := "最大 模型默认"
	if s.chatMaxTokens > 0 {
		maxLabel = "最大 " + fmtInt(int64(s.chatMaxTokens))
	}
	components.MenuButton(c, components.Button(c, maxLabel, components.ButtonGhost).
		FontSize(fsLabel), func(menu *components.Menu) {
		if menu.Item("最大 模型默认").Chosen() {
			s.chatMaxTokens = 0
		}
		for _, v := range []int{1024, 2048, 4096, 8192} {
			if menu.Item("最大 " + fmtInt(int64(v))).Chosen() {
				s.chatMaxTokens = v
			}
		}
	})
}

// chatContextMeter is what the next request will carry: how many messages and
// how much of the model's window they are estimated to fill, so a long test
// session shows its cost before the upstream rejects it. The reading is an
// estimate (the newest measured prompt plus what came after), so it is labelled
// as one and explained on hover.
func (s *uiState) chatContextMeter(c *gui.Context, model *admin.ModelView) {
	n := s.chatContextMessages()
	if n == 0 {
		return
	}
	t := c.Theme()
	used := s.chatContextTokens()
	total := 0
	if model != nil {
		total = model.ContextWindow
	}
	label := fmt.Sprintf("上下文 %d 条 · 约 %s tokens", n, fmtInt(int64(used)))
	if total > 0 {
		label = fmt.Sprintf("上下文 %d 条 · 约 %s / %s tokens", n,
			fmtInt(int64(used)), chatContextLabel(model))
	}
	row := gui.Row(c).Gap(spS).AlignItems(gui.Center).
		Tooltip("按最近一次响应实测的输入 + 输出估算，包含此前成功完成的所有轮次")
	row.Children(func() {
		if total > 0 {
			meter(c, float64(used), float64(total), 56)
		}
		gui.Text(c, label).FontSize(fsLabel).TextColor(t.TextMuted).SingleLine()
	})
}

// chatTemperatureLabel renders a temperature without trailing zeros: 0.7, 1,
// 0.3 — the same string the chip and its menu use.
func chatTemperatureLabel(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// chatComposerModel is the provider/model chip above the input: the one control
// that says where the next message goes.
func (s *uiState) chatComposerModel(c *gui.Context, model *admin.ModelView) {
	t := c.Theme()
	chip := gui.Row(c).Height(26).Padding(0, 8).Radius(6).Gap(6).
		AlignItems(gui.Center).Background(t.SurfaceHover).Border(1, t.Border)
	chip.Children(func() {
		if model == nil {
			gui.Text(c, "未选择模型").FontSize(fsLabel).TextColor(t.Warning)
			return
		}
		chatAvatar(c, model.ProviderKind, 18)
		name := model.DisplayName
		if name == "" {
			name = model.PublicName
		}
		compact := s.chatCompact(c)
		nameWidth := float32(140)
		if compact {
			nameWidth = 96
		}
		gui.Text(c, name).FontSize(fsLabel).Bold().SingleLine().MaxWidth(nameWidth)
		if label := chatContextLabel(model); label != "" && !compact {
			gui.Text(c, label).FontSize(fsLabel).Font(monoFamily).TextColor(t.TextMuted)
		}
		if !s.chatEffectiveStream(model) {
			tag(c, "非流式", t.TextMuted, t.SurfaceHover)
		}
	})
	if model != nil {
		chip.Tooltip(model.PublicName)
	}
}

// chatAvatar is the compact provider mark used by the picker and the answers.
func chatAvatar(c *gui.Context, kind string, size float32) {
	t := c.Theme()
	gui.Box(c).Size(size, size).Radius(size * 0.28).Center().
		Background(t.Accent.Alpha(0.12)).Children(func() {
		gui.Text(c, kindInitials(kind)).FontSize(size * 0.42).Bold().TextColor(t.Accent)
	})
}

// chatStatusDot is the quiet routing state: green when a request can be
// served, amber with the reason as a tooltip when it cannot.
func chatStatusDot(c *gui.Context, routable bool, reason string) {
	t := c.Theme()
	tone := t.Success
	if !routable {
		tone = t.Warning
	}
	dot := gui.Box(c).Size(6, 6).Radius(3).Background(tone)
	if !routable && reason != "" {
		dot.Tooltip(routableReasonLabel(reason))
	}
}
