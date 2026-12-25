package ui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	gui "github.com/egoist/mygo/ui"
	components "github.com/oneo-me/onevra/source/components"
)

// settingsPage edits the runtime configuration: the categories in a rail on the
// left, the chosen one's fields on the right. Save, reload and the dirty pill
// live in the page header (chrome.go's pageActions) — a button below the fold is
// a button that never gets pressed.
func (s *uiState) settingsPage(c *gui.Context) {
	t := c.Theme()
	s.pageScroll(c, func() {
		s.errorLine(c)
		// The save-time error (validation or the service refusing the
		// patch) renders beside the fields it belongs to; writing it to
		// state without showing it made 保存 look like a no-op.
		if s.settingsError != "" {
			noticeLine(c, t.Danger, "保存失败: "+s.settingsError)
		}

		gui.Row(c).FillWidth().AlignItems(gui.Stretch).Gap(spM).Children(func() {
			// Left: the categories with their field counts, as a rail of its
			// own on the page ground.
			gui.Column(c).Width(168).Children(func() {
				gui.Column(c).FillWidth().Gap(1).Children(func() {
					for _, section := range s.settingsSections() {
						s.settingsSectionRow(c, section)
					}
				})
			})

			// Right: the chosen section's form plus its effect table and,
			// when something changed, the diff preview.
			gui.Column(c).Grow(1).Gap(spM).Children(func() {
				s.settingsSectionCard(c)
				if s.settingsSection == "隐私脱敏" {
					s.privacyDryRunCard(c)
				}
				s.settingsEffectCard(c)
				s.settingsDiffCard(c)
			})
		})
	})
	_ = t
}

// settingsSection is one category of the settings page: its name and how many
// editable fields it holds.
type settingsSection struct {
	Name  string
	Count int
}

// settingsSections lists the settings page's categories in order; 环境 joins
// only when the environment pins configuration keys.
func (s *uiState) settingsSections() []settingsSection {
	sections := []settingsSection{
		{"服务", 4}, {"协议", 3}, {"路由", 2}, {"隐私脱敏", 10}, {"小窗", 4}, {"看门狗", 2}, {"日志", 3}, {"上游", 3}, {"数据", 4},
	}
	if len(s.settings.EnvPinned) > 0 {
		sections = append(sections, settingsSection{"环境", len(s.settings.EnvPinned)})
	}
	return sections
}

// settingsSectionRow is one entry of the category rail: a neutral pill when
// chosen, the field count at the end.
func (s *uiState) settingsSectionRow(c *gui.Context, section settingsSection) {
	t := c.Theme()
	selected := s.settingsSection == section.Name
	row := gui.Row(c.Key("settings-"+section.Name)).FillWidth().Padding(0, 9).
		Height(30).Radius(5).Gap(spS).AlignItems(gui.Center).Focusable().
		Cursor(gui.CursorPointer)
	if selected {
		row.Background(railActive(t))
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	labelColor := textSecondary(t)
	if selected {
		labelColor = t.Text
	}
	row.Children(func() {
		gui.Text(c, section.Name).FontSize(fsBody).TextColor(labelColor).
			SingleLine().Grow(1)
		gui.Text(c, strconv.Itoa(section.Count)).FontSize(fsMicro).Font(monoFamily).
			TextColor(t.TextMuted)
	})
	if row.Clicked() || row.Shortcut(0, gui.KeyEnter) || row.Shortcut(0, gui.KeySpace) {
		s.settingsSection = section.Name
	}
}

// settingsSectionCard renders the chosen category's fields in a two-column
// grid; a field's hint sits under it, its live validation error under that.
func (s *uiState) settingsSectionCard(c *gui.Context) {
	section := s.settingsSection
	if section == "" {
		section = "服务"
	}
	surface(c, func() {
		panelHeader(c, section, s.sectionSubtitle(section), nil)
		panelBody(c, func() {
			switch section {
			case "协议":
				gui.Grid(c).FillWidth().Columns(2).Gap(spM).Children(func() {
					s.fieldDefaultModel(c)
					s.fieldMaxBody(c)
					s.fieldAllowAnonymous(c)
				})
				s.fieldBanner(c, "请求体上限与监听参数在进程启动时读取，保存后需重启网关。")
			case "路由":
				gui.Grid(c).FillWidth().Columns(2).Gap(spM).Children(func() {
					s.fieldSessionAffinity(c)
					s.fieldSessionTTL(c)
				})
				s.fieldBanner(c, "粘性只对带会话线索（x-session-id 等或 prompt_cache_key）的请求生效；无线索请求不受影响。保存后立即生效。")
			case "隐私脱敏":
				s.privacySectionFields(c)
			case "小窗":
				s.miniSettingsFields(c)
			case "看门狗":
				gui.Grid(c).FillWidth().Columns(2).Gap(spM).Children(func() {
					s.fieldStreamIdle(c)
					s.fieldNonStreamIdle(c)
				})
				s.fieldBanner(c, "保存后立即对新的上游请求生效，无需重启。")
			case "日志":
				gui.Grid(c).FillWidth().Columns(2).Gap(spM).Children(func() {
					s.fieldLogLevel(c)
					s.fieldRetention(c)
					s.fieldLogFile(c)
				})
			case "上游":
				gui.Grid(c).FillWidth().Columns(2).Gap(spM).Children(func() {
					s.fieldModelRefresh(c)
					s.fieldUsageRefresh(c)
					s.fieldDriftCheck(c)
				})
				s.fieldBanner(c, "刷新间隔只被实现了对应能力的适配器遵循；保存后立即生效。")
			case "数据":
				s.readOnlyRow(c, "数据目录", s.settings.DataDir)
				s.readOnlyRow(c, "配置文件", s.settings.ConfigPath)
				s.securityRows(c)
			case "环境":
				for _, key := range s.settings.EnvPinned {
					gui.Row(c).FillWidth().Padding(6, 0).Gap(spM).AlignItems(gui.Center).Children(func() {
						gui.Icon(c, iconClose()).FontSize(fsLabel).TextColor(c.Theme().Warning).
							Label("环境变量钉住")
						gui.Text(c, key).FontSize(fsBody).Font(monoFamily)
						gui.Text(c, "由环境变量提供，界面上的修改会被忽略。").
							FontSize(fsLabel).TextColor(c.Theme().TextMuted).Grow(1)
					})
				}
			default:
				gui.Grid(c).FillWidth().Columns(2).Gap(spM).Children(func() {
					s.fieldHost(c)
					s.fieldPort(c)
					s.fieldKeepAlive(c)
					s.fieldMaxInflight(c)
				})
				s.fieldBanner(c, "重启提示：host / port / keep-alive / 在途上限改动需重启网关；保存后页脚地址仍以实际绑定为准。")
			}
		})
	})
}

// sectionSubtitle is the one-line summary a section card opens with.
func (s *uiState) sectionSubtitle(section string) string {
	switch section {
	case "协议":
		return "模型解析、请求体与匿名访问"
	case "路由":
		return "会话粘性与凭据冷却"
	case "隐私脱敏":
		return "发送给上游前在本机检测敏感内容"
	case "小窗":
		return "桌面悬浮窗：透明置顶、鼠标穿透、实时调用"
	case "看门狗":
		return "上游空闲超时"
	case "日志":
		return "级别、保留与文件"
	case "上游":
		return "后台刷新间隔"
	case "数据":
		return "只读：数据与配置的位置"
	default:
		return "监听地址、端口与并发上限"
	}
}

// settingsField is one editable field: label with its hint icon, the control,
// then the hint below and the live error under that.
func settingsField(c *gui.Context, label, hint string, control func(), err string) {
	t := c.Theme()
	gui.Column(c).FillWidth().Gap(spXS).Children(func() {
		fieldLabel(c, label, hint)
		control()
		if err != "" {
			gui.Row(c).Gap(3).AlignItems(gui.Center).Children(func() {
				gui.Icon(c, iconWarning()).FontSize(fsMicro).TextColor(t.Danger).
					Label(label + "错误")
				gui.Text(c, err).FontSize(fsMicro).TextColor(t.Danger).LineHeight(1.4)
			})
			return
		}
		if hint != "" {
			gui.Text(c, hint).FontSize(fsMicro).TextColor(t.TextMuted).LineHeight(1.4)
		}
	})
}

// settingsInput is the text control of a settings field: full width, mono for
// numbers, and a danger border while its live check fails.
func settingsInput(c *gui.Context, value *string, err string) gui.Element {
	in := textField(c, value).FillWidth()
	if err != "" {
		in = in.Border(1, c.Theme().Danger)
	}
	return in.Font(monoFamily)
}

// fieldBanner is the section's footnote: the restart / effect sentence.
func (s *uiState) fieldBanner(c *gui.Context, text string) {
	warnLine(c, c.Theme().Warning, text)
}

// readOnlyRow is one non-editable location row of the 数据 section.
func (s *uiState) readOnlyRow(c *gui.Context, label, value string) {
	t := c.Theme()
	gui.Row(c).FillWidth().Padding(8, spM).Gap(spM).AlignItems(gui.Center).
		Border(1, t.Border).Radius(5).Children(func() {
		gui.Text(c, label).FontSize(fsLabel).TextColor(t.TextMuted).Width(88)
		gui.Text(c, value).FontSize(fsLabel).Font(monoFamily).TextColor(textSecondary(t)).
			SingleLine().Grow(1).Tooltip(value)
	})
}

// settingsEffectRow is one line of the 生效方式 table.
type settingsEffectRow struct {
	Label  string
	Value  string
	Effect string // 重启后生效 / 立即生效
}

// settingsEffectCard is the section's effect table: what each field is now
// and whether a saved change needs a restart.
func (s *uiState) settingsEffectCard(c *gui.Context) {
	var rows []settingsEffectRow
	switch s.settingsSection {
	case "协议":
		rows = []settingsEffectRow{
			{"默认模型", orDash(s.settings.DefaultModel), "立即生效"},
			{"请求体上限", fmtInt(s.settings.MaxBodyMB) + " MB", "重启后生效"},
			{"允许匿名", boolOnOff(s.settings.AllowAnonymous), "立即生效"},
		}
	case "路由":
		rows = []settingsEffectRow{
			{"会话粘性", boolOnOff(s.settings.Routing.SessionAffinity), "立即生效"},
			{"粘性 TTL", fmtInt(int64(s.settings.Routing.SessionTTLMinutes)) + " 分钟", "立即生效"},
		}
	case "隐私脱敏":
		rows = []settingsEffectRow{
			{"隐私脱敏", boolOnOff(s.settings.Privacy.Enabled), "立即生效"},
			{"命中动作", privacyActionLabel(s.settings.Privacy.Action), "立即生效"},
			{"响应还原", boolOnOff(s.settings.Privacy.Restore), "立即生效"},
		}
	case "小窗":
		rows = []settingsEffectRow{
			{"桌面小窗", boolOnOff(s.mini.prefs.Enabled), "立即生效"},
			{"透明度", fmt.Sprintf("%.0f%%", s.mini.prefs.Opacity*100), "立即生效"},
			{"鼠标穿透", boolOnOff(s.mini.prefs.Passthrough), "立即生效"},
		}
	case "看门狗":
		rows = []settingsEffectRow{
			{"流式空闲超时", fmtInt(s.settings.StreamIdleMs/1000) + "s", "立即生效"},
			{"非流式空闲超时", fmtInt(s.settings.NonStreamIdleMs/1000) + "s", "立即生效"},
		}
	case "日志":
		rows = []settingsEffectRow{
			{"级别", s.settings.LogLevel, "立即生效"},
			{"保留天数", fmtInt(int64(s.settings.LogRetentionDays)) + " 天", "立即生效"},
			{"日志文件", orDash(s.settings.LogFile), "立即生效"},
		}
	case "上游":
		rows = []settingsEffectRow{
			{"模型刷新间隔", fmtInt(s.settings.ModelRefreshIntervalMs/1000) + "s", "立即生效"},
			{"账号用量刷新", fmtInt(s.settings.AccountUsageRefreshMs/1000) + "s", "立即生效"},
			{"漂移检查间隔", fmtInt(s.settings.DriftCheckIntervalMs/1000) + "s", "立即生效"},
		}
	case "数据":
		return // nothing to show for read-only locations
	default:
		rows = []settingsEffectRow{
			{"监听地址", s.settings.Host, "重启后生效"},
			{"端口", fmt.Sprintf("%d（当前）", s.settings.Port), "重启后生效"},
			{"keep-alive", fmtInt(s.settings.KeepAliveTimeoutMs/1000) + "s", "重启后生效"},
			{"在途上限", fmtInt(s.settings.MaxInflight), "重启后生效"},
		}
	}

	t := c.Theme()
	surface(c, func() {
		panelHeader(c, "生效方式", "改动何时对数据面生效", nil)
		gui.Column(c).FillWidth().Children(func() {
			for i, row := range rows {
				last := i == len(rows)-1
				r := dataRow(c, func() {
					gui.Text(c, row.Label).FontSize(fsLabel).TextColor(t.TextMuted).Width(120)
					gui.Text(c, row.Value).FontSize(fsBody).Font(monoFamily).
						Grow(1).SingleLine()
					tone := t.Success
					if row.Effect == "重启后生效" {
						tone = t.Warning
					}
					statusBadge(c, tone, row.Effect)
				})
				if last {
					r.BorderWidth(0)
				}
			}
		})
	})
}

// settingsDiffCard previews the pending changes: - old, + new, and marks a
// row red while its field fails the live check — the design's promise that an
// invalid value never writes.
func (s *uiState) settingsDiffCard(c *gui.Context) {
	changes := s.changedSettings()
	if len(changes) == 0 {
		return
	}
	t := c.Theme()
	surface(c, func() {
		panelHeader(c, "改动预览", fmt.Sprintf("%d 项待保存", len(changes)), nil)
		gui.Column(c).FillWidth().Children(func() {
			for i, change := range changes {
				invalid := s.settingsFieldError(change.Field) != ""
				last := i == len(changes)-1
				r := dataRow(c, func() {
					gui.Column(c).Grow(1).Gap(1).Children(func() {
						gui.Text(c, "− "+change.Label+": "+change.From).FontSize(fsMicro).
							Font(monoFamily).TextColor(t.TextMuted).SingleLine()
						plus := "+" + change.To
						if invalid {
							gui.Text(c, plus+" 无效，不会写入").FontSize(fsBody).
								Font(monoFamily).TextColor(t.Danger).SingleLine()
							return
						}
						gui.Text(c, plus).FontSize(fsBody).Font(monoFamily).
							TextColor(t.Success).SingleLine()
					})
				})
				if last {
					r.BorderWidth(0)
				}
			}
		})
	})
}

// ---- fields ----

func (s *uiState) fieldHost(c *gui.Context) {
	err := s.settingsFieldError("host")
	settingsField(c, "监听地址", "非回环地址会把网关暴露到局域网", func() {
		settingsInput(c, &s.hostText, err)
	}, err)
}

func (s *uiState) fieldPort(c *gui.Context) {
	err := s.settingsFieldError("port")
	settingsField(c, "端口", "数据面与管理面共用的监听端口", func() {
		settingsInput(c, &s.portText, err)
	}, err)
}

func (s *uiState) fieldKeepAlive(c *gui.Context) {
	err := s.settingsFieldError("keepAlive")
	settingsField(c, "keep-alive（秒）", "空闲连接复用时长；反代上游的空闲需短于它", func() {
		settingsInput(c, &s.keepAliveText, err)
	}, err)
}

func (s *uiState) fieldMaxInflight(c *gui.Context) {
	err := s.settingsFieldError("maxInflight")
	settingsField(c, "在途上限", "0 表示不限制；超限请求排队", func() {
		settingsInput(c, &s.maxInflightTxt, err)
	}, err)
}

func (s *uiState) fieldDefaultModel(c *gui.Context) {
	settingsField(c, "默认模型", "请求未带 model 时使用；留空则要求显式指定", func() {
		textField(c, &s.defaultModel).FillWidth().
			Placeholder("例如 OpenAI 主号/gpt-5.6-luna")
	}, "")
}

func (s *uiState) fieldMaxBody(c *gui.Context) {
	err := s.settingsFieldError("maxBodyMB")
	settingsField(c, "请求体上限（MB）", "客户端请求体的读取上限", func() {
		settingsInput(c, &s.maxBodyText, err)
	}, err)
}

func (s *uiState) fieldAllowAnonymous(c *gui.Context) {
	checked := s.allowAnonymous
	gui.Column(c).FillWidth().Gap(spXS).Children(func() {
		fieldLabel(c, "允许匿名", "不带客户端密钥也能调用数据面；仅建议回环调试时开启")
		components.Switch(c, &checked, "允许匿名请求")
		s.allowAnonymous = checked
		gui.Text(c, "仅建议回环调试时开启").FontSize(fsMicro).
			TextColor(c.Theme().TextMuted)
	})
}

func (s *uiState) fieldSessionAffinity(c *gui.Context) {
	checked := s.sessionAffinity
	gui.Column(c).FillWidth().Gap(spXS).Children(func() {
		fieldLabel(c, "会话粘性", "同一会话粘同一路由成员与凭据，保住上游提示缓存；目标不可用时自动重选")
		components.Switch(c, &checked, "会话粘性")
		s.sessionAffinity = checked
		gui.Text(c, "默认开启；关闭后按策略逐请求选号").FontSize(fsMicro).
			TextColor(c.Theme().TextMuted)
	})
}

func (s *uiState) fieldSessionTTL(c *gui.Context) {
	err := s.settingsFieldError("sessionTTL")
	settingsField(c, "粘性 TTL（分钟）", "成功请求续期；过期后重新选号。范围 1–1440", func() {
		settingsInput(c, &s.sessionTTLText, err)
	}, err)
}

func (s *uiState) fieldStreamIdle(c *gui.Context) {
	err := s.settingsFieldError("streamIdle")
	settingsField(c, "流式空闲超时（秒）", "上游流连续静默超过该时长即 504 熔断；每个事件都会重置计时", func() {
		settingsInput(c, &s.streamIdleText, err)
	}, err)
}

func (s *uiState) fieldNonStreamIdle(c *gui.Context) {
	err := s.settingsFieldError("nonStreamIdle")
	settingsField(c, "非流式空闲超时（秒）", "非流式上游响应的整体空闲上限", func() {
		settingsInput(c, &s.nonStreamIdleText, err)
	}, err)
}

func (s *uiState) fieldLogLevel(c *gui.Context) {
	settingsField(c, "级别", "debug / info / warn / error", func() {
		levels := []string{"debug", "info", "warn", "error"}
		selectField(c, "级别", &s.levelText, levels).Trigger.FillWidth()
	}, "")
}

func (s *uiState) fieldRetention(c *gui.Context) {
	err := s.settingsFieldError("retention")
	settingsField(c, "保留天数", "超过天数的请求日志会被清理", func() {
		settingsInput(c, &s.retentionText, err)
	}, err)
}

func (s *uiState) fieldLogFile(c *gui.Context) {
	settingsField(c, "日志文件", "留空输出到标准错误；改动立即生效", func() {
		textField(c, &s.logFileText).FillWidth().Placeholder("留空 = stderr")
	}, "")
}

func (s *uiState) fieldModelRefresh(c *gui.Context) {
	err := s.settingsFieldError("modelRefresh")
	settingsField(c, "模型刷新间隔（秒）", "实现了模型发现能力的适配器的后台刷新周期", func() {
		settingsInput(c, &s.modelRefreshText, err)
	}, err)
}

func (s *uiState) fieldUsageRefresh(c *gui.Context) {
	err := s.settingsFieldError("usageRefresh")
	settingsField(c, "账号用量刷新间隔（秒）", "实现了账号用量能力的适配器的后台刷新周期", func() {
		settingsInput(c, &s.usageRefreshText, err)
	}, err)
}

func (s *uiState) fieldDriftCheck(c *gui.Context) {
	err := s.settingsFieldError("driftCheck")
	settingsField(c, "漂移检查间隔（秒）", "上游目录与本地模型的漂移检查周期", func() {
		settingsInput(c, &s.driftCheckText, err)
	}, err)
}

// orDash renders an empty value as a dash.
func orDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "—"
	}
	return v
}

// boolOnOff renders a boolean as 启用 / 停用.
func boolOnOff(v bool) string {
	if v {
		return "启用"
	}
	return "停用"
}

// securityRows renders the P36 key-protection controls in the 数据 section:
// master-key rotation and the client-key reveal switch. Both act immediately
// (not part of the settings patch) with inline confirmation, no popups.
func (s *uiState) securityRows(c *gui.Context) {
	t := c.Theme()
	gui.Column(c).FillWidth().Gap(spXS).Children(func() {
		fieldLabel(c, "主密钥", "加密全部上游密钥与客户端密钥副本；Windows 上由 DPAPI 绑定当前用户。轮换生成新钥并重加密全部密文，失败自动回滚")
		if !s.masterKeyRotateArmed {
			gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
				if secondaryButton(c, "轮换主密钥").Clicked() {
					s.masterKeyRotateArmed = true
					s.masterKeyRotateNote = ""
				}
				if s.masterKeyRotateNote != "" {
					gui.Text(c, s.masterKeyRotateNote).FontSize(fsLabel).
						TextColor(t.TextMuted).Grow(1)
				}
			})
		} else {
			gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
				gui.Text(c, "确认轮换？全部密文将用新主密钥重加密。").FontSize(fsLabel).Grow(1)
				if primaryButton(c, "确认轮换").Clicked() {
					s.runMasterKeyRotate()
				}
				if ghostButton(c, "取消").Clicked() {
					s.masterKeyRotateArmed = false
				}
			})
		}
	})

	if !s.clientKeyRevealKnown {
		if view, err := s.app.Admin.ClientKeyReveal(context.Background()); err == nil {
			s.clientKeyReveal = view.Enabled
			s.clientKeyRevealKnown = true
		}
	}
	gui.Column(c).FillWidth().Gap(spXS).Children(func() {
		fieldLabel(c, "客户端密钥可再次复制", "开启时保存加密副本以便在密钥页复制；关闭立即擦除全部副本，之后只存哈希，密钥只能轮换不能找回（不可逆）")
		if s.clientKeyRevealArmed {
			gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
				gui.Text(c, "确认关闭？已保存的密钥副本将被擦除且不可恢复。").FontSize(fsLabel).Grow(1)
				if primaryButton(c, "确认关闭").Clicked() {
					s.runClientKeyReveal(false)
				}
				if ghostButton(c, "取消").Clicked() {
					s.clientKeyRevealArmed = false
				}
			})
			return
		}
		checked := s.clientKeyReveal
		components.Switch(c, &checked, "允许再次复制客户端密钥")
		if checked != s.clientKeyReveal {
			if checked {
				s.runClientKeyReveal(true)
			} else {
				s.clientKeyRevealArmed = true
				s.clientKeyRevealNote = ""
			}
		}
		if s.clientKeyRevealNote != "" {
			gui.Text(c, s.clientKeyRevealNote).FontSize(fsLabel).TextColor(t.TextMuted)
		}
	})
}

func (s *uiState) runMasterKeyRotate() {
	s.masterKeyRotateArmed = false
	result, err := s.app.Admin.RotateMasterKey(context.Background())
	if err != nil {
		s.masterKeyRotateNote = "轮换失败: " + err.Error()
		return
	}
	s.masterKeyRotateNote = fmt.Sprintf("已轮换，重加密凭据 %d 条、客户端密钥 %d 条", result.Credentials, result.ClientKeys)
}

func (s *uiState) runClientKeyReveal(enabled bool) {
	s.clientKeyRevealArmed = false
	view, err := s.app.Admin.SetClientKeyReveal(context.Background(), enabled)
	if err != nil {
		s.clientKeyRevealNote = "保存失败: " + err.Error()
		return
	}
	s.clientKeyReveal = view.Enabled
	s.clientKeyRevealKnown = true
	if enabled {
		s.clientKeyRevealNote = "已开启，仅对之后新建/轮换的密钥保存副本"
	} else {
		s.clientKeyRevealNote = "已关闭，全部密钥副本已擦除"
	}
}
