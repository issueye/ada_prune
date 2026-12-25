package ui

import (
	"fmt"
	"strings"

	gui "github.com/egoist/mygo/ui"
	"github.com/issueye/ada_prune/internal/gateway"
	components "github.com/oneo-me/onevra/source/components"
)

// providerForm creates or edits a provider: name, kind, base URL, upstream key,
// network proxy and custom headers.
// providerDialog is the modal body for creating or editing a provider. The modal
// itself is opened by view, so the dialog works from any page.
func (s *uiState) providerDialog(c *gui.Context) {
	t := c.Theme()
	title := "编辑供应商"
	if s.formIsNew {
		title = "新建供应商"
	}

	gui.Column(c).Width(640).Gap(spM).Children(func() {
		dialogHeader(c, title,
			"先选类型再选协议或适配器；密钥加密存储，出参恒为掩码。")

		if s.formError != "" {
			noticeLine(c, t.Danger, s.formError)
		}

		// 名称与类型同行；其余字段各独占一排，长输入有完整的宽度。
		gui.Row(c).Gap(spL).AlignItems(gui.Start).Children(func() {
			gui.Column(c).Grow(1).Children(func() {
				fieldWith(c, "名称", "唯一，用于列表与模型默认对外名", func() {
					textField(c, &s.formName).FillWidth().Placeholder("例如 Command Code 主号")
				})
			})
			if s.formIsNew {
				// Select 的最小宽度是 140（theme.Space(35)），列宽必须不小于它。
				gui.Column(c).Width(150).Children(func() {
					fieldWith(c, "类型", "接入方式", func() {
						label := accessModeLabel(s.formAccessMode)
						modeSel := selectField(c, "类型", &label, []string{"API", "反代"})
						modeSel.Trigger.FillWidth()
						if modeSel.Trigger.Changed() {
							mode := gateway.AccessAPI
							if label == accessModeLabel(gateway.AccessReverseProxy) {
								mode = gateway.AccessReverseProxy
							}
							s.setFormAccessMode(mode)
						}
					})
				})
			}
		})

		s.providerProtocolField(c)

		fieldWith(c, "BaseURL", "上游服务根地址", func() {
			textField(c, &s.formBaseURL).FillWidth().Placeholder("https://api.commandcode.ai")
		})
		// The proxy URL can carry user:pass@ credentials, so it renders
		// masked like the key below until explicitly revealed.
		fieldWith(c, "网络代理", "http / https / socks5，留空直连；含凭据时默认掩码显示", func() {
			secretField(c, &s.formProxy, &s.formShowProxy, "http://127.0.0.1:7890")
		})

		hint := "加密存储、出参恒为掩码；留空表示不修改"
		placeholder := "user_..."
		if !s.formIsNew && s.formCredentialMask != "" {
			hint = "当前密钥 " + s.formCredentialMask + "；留空或用掩码表示不修改"
			placeholder = "粘贴新密钥以轮换"
		} else if s.formIsNew {
			hint = "新建供应商必须填写；加密存储、出参恒为掩码"
		}
		fieldWith(c, "上游密钥", hint, func() {
			secretField(c, &s.formSecret, &s.formShowSecret, placeholder)
		})

		// Headers can carry Authorization values and a multiline field
		// cannot mask its text, so the block stays hidden behind an
		// explicit reveal instead of rendering in cleartext by default.
		fieldWith(c, "自定义 Header", "每行一个 “Key: Value”，随每次上游请求发送；可能含凭据，默认隐藏", func() {
			if !s.formShowHeaders {
				lines := 0
				for _, line := range strings.Split(s.formHeaders, "\n") {
					if strings.TrimSpace(line) != "" {
						lines++
					}
				}
				gui.Row(c).FillWidth().Padding(spS, spM).Radius(6).Gap(spS).
					Background(t.SurfaceHover).Border(1, t.Border).
					AlignItems(gui.Center).Children(func() {
					gui.Text(c, headerSummary(lines)).FontSize(fsLabel).
						TextColor(t.TextMuted).Grow(1)
					if secondaryButton(c, "显示并编辑").FontSize(fsLabel).Clicked() {
						s.formShowHeaders = true
					}
				})
				return
			}
			textAreaField(c, &s.formHeaders).FillWidth().Height(72).
				Placeholder("x-custom: 1\nx-org: my-team")
			gui.Row(c).FillWidth().Justify(gui.End).Children(func() {
				if ghostButton(c, "隐藏").Clicked() {
					s.formShowHeaders = false
				}
			})
		})

		enabled := s.formEnabled
		gui.Row(c).Gap(spS).AlignItems(gui.Center).Children(func() {
			components.Switch(c, &enabled, "启用该供应商")
			if enabled != s.formEnabled {
				s.formEnabled = enabled
			}
		})
		allowPrivate := s.formAllowPrivate
		gui.Row(c).Gap(spS).AlignItems(gui.Center).Children(func() {
			components.Switch(c, &allowPrivate, "允许本机/LAN 上游（本地模型）")
			if allowPrivate != s.formAllowPrivate {
				s.formAllowPrivate = allowPrivate
			}
		})
		gui.Text(c, "关闭时拒绝回环/私网地址（防 SSRF）；云元数据地址恒拒绝。").
			FontSize(fsLabel).TextColor(t.TextMuted)

		gui.Row(c).FillWidth().Gap(spS).Justify(gui.End).Children(func() {
			if secondaryButton(c, "取消").Clicked() {
				s.closeProviderForm()
			}
			if primaryButton(c, "保存").Clicked() {
				s.saveProviderForm()
			}
		})
	})
}

// providerProtocolField renders the protocol or adapter choice as its own
// full-width row: new reverse-proxy providers pick a registered adapter, new
// API providers pick a protocol, and editing is limited to what the adapter
// allows.
func (s *uiState) providerProtocolField(c *gui.Context) {
	if s.formIsNew {
		if s.formAccessMode == gateway.AccessReverseProxy {
			fieldWith(c, "适配器", "反代适配器，由注册表提供", func() {
				s.reverseProxySelect(c)
			})
			return
		}
		fieldWith(c, "协议", "决定适配器与上游请求格式", func() {
			label := protocolLabel(s.formProtocol)
			protocolSel := selectField(c, "协议", &label, protocolLabels(providerProtocols))
			protocolSel.Trigger.FillWidth()
			if protocolSel.Trigger.Changed() {
				s.formProtocol = protocolForLabel(label)
			}
		})
		return
	}
	p := s.formProviderView()
	if p == nil {
		// The list can refresh while the form is open; the dialog must not
		// dereference a provider that is gone.
		fieldWith(c, "协议", "供应商已不在列表中", func() {
			gui.Text(c, "无法显示协议，请关闭后重新打开").FontSize(fsLabel).TextColor(c.Theme().TextMuted)
		})
		return
	}
	if editableProtocol(*p) {
		fieldWith(c, "协议", "可在 OpenAI Chat / Responses 之间切换", func() {
			options := []string{protocolOpenAIChat, protocolOpenAIResponses}
			label := protocolLabel(s.formProtocol)
			protocolSel := selectField(c, "协议", &label, protocolLabels(options))
			protocolSel.Trigger.FillWidth()
			if protocolSel.Trigger.Changed() {
				s.formProtocol = protocolForLabel(label)
			}
		})
		return
	}
	fieldWith(c, "协议", "由该供应商的适配器决定，不可修改", func() {
		gui.Text(c, s.providerProtocolLabel(*p)).FontSize(fsLabel).TextColor(c.Theme().TextMuted)
	})
}

// adapterKinds lists the registered kinds for the form's select.
func (s *uiState) adapterKinds() []string {
	kinds := make([]string, 0, len(s.adapters))
	for _, d := range s.adapters {
		kinds = append(kinds, string(d.Kind))
	}
	return kinds
}

// adapterChoices names each kind for the operator.
func (s *uiState) adapterChoices() string {
	if len(s.adapters) == 0 {
		return ""
	}
	parts := make([]string, 0, len(s.adapters))
	for _, d := range s.adapters {
		parts = append(parts, string(d.Kind)+" = "+d.Label)
	}
	return strings.Join(parts, " · ")
}

// reverseProxySelect is the form's adapter choice inside the reverse-proxy
// group: the options come from the registry, never a hardcoded vendor list.
func (s *uiState) reverseProxySelect(c *gui.Context) {
	adapters := s.reverseProxyAdapters()
	if len(adapters) == 0 {
		gui.Text(c, "没有已注册的反代适配器").FontSize(fsLabel).TextColor(c.Theme().TextMuted)
		return
	}
	labels := make([]string, 0, len(adapters))
	current := ""
	for _, d := range adapters {
		labels = append(labels, d.Label)
		if string(d.Kind) == s.formKind {
			current = d.Label
		}
	}
	adapterSel := selectField(c, "适配器", &current, labels)
	adapterSel.Trigger.FillWidth()
	if adapterSel.Trigger.Changed() {
		for _, d := range adapters {
			if d.Label == current {
				s.formKind = string(d.Kind)
			}
		}
	}
}

// headerSummary describes the hidden header block without showing it.
func headerSummary(lines int) string {
	if lines == 0 {
		return "尚未填写 Header（内容默认隐藏）"
	}
	return fmt.Sprintf("已填写 %d 行 Header，内容已隐藏", lines)
}
