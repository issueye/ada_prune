package ui

import (
	"context"
	"fmt"
	"sort"
	"strings"

	gui "github.com/egoist/mygo/ui"
	components "github.com/oneo-me/onevra/source/components"
)

// privacyKindLabels is the settings page's category list, in display order.
// The keys are the contract vocabulary; the labels say what each catches.
var privacyKindLabels = []struct{ Key, Label, Hint string }{
	{"email", "邮箱", "alice@corp.com 一类地址"},
	{"phone", "手机号", "大陆手机号与国际格式"},
	{"payment_card", "支付卡号", "Luhn 校验通过的卡号"},
	{"common_secret", "常见密钥", "sk- / AKIA / ghp_ / Bearer / 私钥块 / 赋值式密钥"},
	{"ip_address", "IP 地址", "公网与内网 IPv4 / IPv6（回环除外）"},
	{"local_path", "本地路径", "C:\\Users\\…、/home/…、盘符路径"},
	{"cn_id_card", "身份证号", "18 位且校验位正确"},
}

// privacyKindLabel names one kind for the log detail; unknown kinds keep
// their contract name.
func privacyKindLabel(key string) string {
	for _, kind := range privacyKindLabels {
		if kind.Key == key {
			return kind.Label
		}
	}
	return key
}

// privacyActionLabel names one action for display.
func privacyActionLabel(action string) string {
	switch action {
	case "block":
		return "拦截"
	case "warn":
		return "仅提醒"
	default:
		return "脱敏转发"
	}
}

// privacySectionFields renders the 隐私脱敏 category: master switch, action,
// restore switch and the per-kind switches. Rule-based only — the banner
// says plainly what it cannot catch.
func (s *uiState) privacySectionFields(c *gui.Context) {
	t := c.Theme()
	gui.Grid(c).FillWidth().Columns(2).Gap(spM).Children(func() {
		enabled := s.privacyEnabled
		gui.Column(c).FillWidth().Gap(spXS).Children(func() {
			fieldLabel(c, "启用隐私脱敏", "发送给上游前在本机检测并处理敏感内容；默认关闭")
			components.Switch(c, &enabled, "启用隐私脱敏")
			s.privacyEnabled = enabled
			gui.Text(c, "关闭时数据面行为与此前完全一致").FontSize(fsMicro).
				TextColor(t.TextMuted)
		})
		restore := s.privacyRestore
		gui.Column(c).FillWidth().Gap(spXS).Children(func() {
			fieldLabel(c, "响应还原", "把响应文本与工具参数中的占位符换回原文")
			components.Switch(c, &restore, "响应还原")
			s.privacyRestore = restore
			gui.Text(c, "关闭后客户端看到的是占位符").FontSize(fsMicro).
				TextColor(t.TextMuted)
		})
		settingsField(c, "命中动作", "redact 脱敏转发 / block 拦截不打上游 / warn 原文放行仅记审计", func() {
			selectField(c, "命中动作", &s.privacyAction,
				[]string{"redact", "block", "warn"}).Trigger.FillWidth()
		}, "")
	})
	gui.Text(c, "检测类别").FontSize(fsLabel).TextColor(textSecondary(t))
	gui.Grid(c).FillWidth().Columns(2).Gap(spM).Children(func() {
		for _, kind := range privacyKindLabels {
			kind := kind
			on := s.privacyKinds[kind.Key]
			gui.Column(c.Key("privacy-kind-" + kind.Key)).FillWidth().Gap(spXS).Children(func() {
				fieldLabel(c, kind.Label, kind.Hint)
				components.Switch(c, &on, kind.Label)
				if s.privacyKinds == nil {
					s.privacyKinds = map[string]bool{}
				}
				s.privacyKinds[kind.Key] = on
				gui.Text(c, kind.Hint).FontSize(fsMicro).TextColor(t.TextMuted)
			})
		}
	})
	s.fieldBanner(c, "规则版边界：人名、地址等无固定形态的内容检不出；占位符映射只存在于单请求内存，不落盘、不进日志。同一内容的占位符跨请求稳定（保上游缓存）。保存后立即生效。")
	s.privacySaltResetRow(c)
}

// privacySaltResetRow is the inline (popup-free) salt rotation entry:
// arm, then confirm in place. Rotating changes every placeholder, so
// upstream prompt caches go cold once.
func (s *uiState) privacySaltResetRow(c *gui.Context) {
	t := c.Theme()
	gui.Column(c).FillWidth().Gap(spXS).Children(func() {
		fieldLabel(c, "占位符盐", "占位符由本地持久盐派生，跨请求稳定以保上游缓存；重置后全部占位符改变，缓存冷一次")
		if !s.privacySaltResetArmed {
			gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
				if secondaryButton(c, "重置占位符盐").Clicked() {
					s.privacySaltResetArmed = true
					s.privacySaltResetNote = ""
				}
				if s.privacySaltResetNote != "" {
					gui.Text(c, s.privacySaltResetNote).FontSize(fsLabel).
						TextColor(t.TextMuted).Grow(1)
				}
			})
			return
		}
		gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
			gui.Text(c, "确认重置？新请求起占位符全部改变。").FontSize(fsLabel).Grow(1)
			if primaryButton(c, "确认重置").Clicked() {
				s.runPrivacySaltReset()
			}
			if ghostButton(c, "取消").Clicked() {
				s.privacySaltResetArmed = false
			}
		})
	})
}

// runPrivacySaltReset calls the admin service synchronously: a local
// store write, no network involved.
func (s *uiState) runPrivacySaltReset() {
	s.privacySaltResetArmed = false
	if _, err := s.app.Admin.ResetPrivacySalt(context.Background()); err != nil {
		s.privacySaltResetNote = "重置失败: " + err.Error()
		return
	}
	s.privacySaltResetNote = "已重置，新请求起占位符全部改变"
}

// privacyDryRunCard is the local preview under the privacy section: paste
// text, see what would be caught and what the upstream would receive.
func (s *uiState) privacyDryRunCard(c *gui.Context) {
	t := c.Theme()
	surface(c, func() {
		panelHeader(c, "试运行", "纯本地检测，不打上游、不落盘；按当前表单的类别开关", nil)
		panelBody(c, func() {
			textAreaField(c, &s.privacyDryRunText).FillWidth().
				Placeholder("粘贴一段文本，例如：联系 alice@corp.com，电话 13912345678")
			gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
				if primaryButton(c, "检测").Clicked() {
					s.runPrivacyDryRun()
				}
				if s.privacyDryRunHits != "" {
					gui.Text(c, s.privacyDryRunHits).FontSize(fsLabel).
						TextColor(textSecondary(t)).Grow(1)
				}
			})
			if s.privacyDryRunPreview != "" {
				gui.Column(c).FillWidth().Padding(8, spM).Radius(6).
					Background(t.SurfaceHover).Children(func() {
					gui.Text(c, s.privacyDryRunPreview).FontSize(fsLabel).
						Font(monoFamily).LineHeight(1.5)
				})
			}
		})
	})
}

// runPrivacyDryRun calls the admin service synchronously: it is a local
// regex pass over at most a few hundred KB, no network involved.
func (s *uiState) runPrivacyDryRun() {
	result, err := s.app.Admin.PrivacyDryRun(context.Background(), s.privacyDryRunText, s.privacyKindsPatch())
	if err != nil {
		s.privacyDryRunHits = "试运行失败: " + err.Error()
		s.privacyDryRunPreview = ""
		return
	}
	if len(result.Hits) == 0 {
		s.privacyDryRunHits = "未命中任何类别"
	} else {
		keys := make([]string, 0, len(result.Hits))
		for kind := range result.Hits {
			keys = append(keys, kind)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, kind := range keys {
			parts = append(parts, fmt.Sprintf("%s ×%d", privacyKindLabel(kind), result.Hits[kind]))
		}
		s.privacyDryRunHits = "命中：" + strings.Join(parts, "、")
	}
	s.privacyDryRunPreview = result.Preview
}

// privacySummaryText renders one request's audit for the log detail:
// action plus per-kind counts, never content.
func privacySummaryText(action string, hits map[string]int) string {
	keys := make([]string, 0, len(hits))
	for kind := range hits {
		keys = append(keys, kind)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, kind := range keys {
		parts = append(parts, fmt.Sprintf("%s ×%d", privacyKindLabel(kind), hits[kind]))
	}
	return privacyActionLabel(action) + " · " + strings.Join(parts, "、")
}
