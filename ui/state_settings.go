package ui

import (
	"context"
	"strconv"
	"strings"
)

// settingsFields returns the page's editable texts keyed by config name, the
// base the dirty count diffs against.
func (s *uiState) settingsFields() map[string]string {
	return map[string]string{
		"host":           strings.TrimSpace(s.hostText),
		"port":           strings.TrimSpace(s.portText),
		"keepAlive":      strings.TrimSpace(s.keepAliveText),
		"maxInflight":    strings.TrimSpace(s.maxInflightTxt),
		"defaultModel":   strings.TrimSpace(s.defaultModel),
		"maxBodyMB":      strings.TrimSpace(s.maxBodyText),
		"modelRefresh":   strings.TrimSpace(s.modelRefreshText),
		"driftCheck":     strings.TrimSpace(s.driftCheckText),
		"logLevel":       s.levelText,
		"logRetention":   strings.TrimSpace(s.retentionText),
		"usageRefresh":   strings.TrimSpace(s.usageRefreshText),
		"idleSweep":      strings.TrimSpace(s.idleSweepText),
		"allowAnonymous": strconv.FormatBool(s.allowAnonymous),
		"logFile":        strings.TrimSpace(s.logFileText),
		"privacy":        s.privacyFieldValue(),
		"routing":        strconv.FormatBool(s.sessionAffinity) + "/" + strings.TrimSpace(s.sessionTTLText),
	}
}

// dirtySettingsCount is how many fields drifted from the loaded values; the
// header's 未保存 N 项 pill reads it.
func (s *uiState) dirtySettingsCount() int {
	if s.settingsBase == nil {
		return 0
	}
	n := 0
	for k, v := range s.settingsFields() {
		if s.settingsBase[k] != v {
			n++
		}
	}
	return n
}

// changedSettings lists the drifted fields as label/old/new rows for the
// 改动预览 card; the order follows the field order, not the map's.
func (s *uiState) changedSettings() []settingsChange {
	if s.settingsBase == nil {
		return nil
	}
	fields := s.settingsFields()
	order := []string{"host", "port", "keepAlive", "maxInflight", "defaultModel",
		"maxBodyMB", "allowAnonymous", "routing", "privacy", "modelRefresh", "usageRefresh", "driftCheck",
		"idleSweep", "logLevel", "logRetention", "logFile"}
	labels := map[string]string{
		"host": "监听地址", "port": "端口", "keepAlive": "keep-alive（秒）",
		"maxInflight": "在途上限", "defaultModel": "默认模型", "maxBodyMB": "请求体上限（MB）",
		"allowAnonymous": "允许匿名", "modelRefresh": "模型刷新间隔（秒）",
		"usageRefresh": "账号用量刷新间隔（秒）", "driftCheck": "漂移检查间隔（秒）",
		"idleSweep": "空闲窗清扫间隔（秒）", "logLevel": "日志级别", "logRetention": "日志保留天数",
		"logFile": "日志文件", "privacy": "隐私脱敏", "routing": "会话粘性",
	}
	var out []settingsChange
	for _, k := range order {
		if fields[k] != s.settingsBase[k] {
			out = append(out, settingsChange{
				Label: labels[k], Field: k, From: s.settingsBase[k], To: fields[k],
			})
		}
	}
	return out
}

// settingsChange is one row of the 改动预览 card.
type settingsChange struct {
	Label string
	Field string
	From  string
	To    string
}

// settingsFieldError is a field's live validation: it reports while typing, so
// an invalid value never reaches the save button as a surprise. An empty
// string means the field is fine.
func (s *uiState) settingsFieldError(field string) string {
	text := func(v string) string { return strings.TrimSpace(v) }
	switch field {
	case "port":
		v, err := strconv.Atoi(text(s.portText))
		if err != nil || v < 1 || v > 65535 {
			return "端口需在 1–65535 之间"
		}
	case "host":
		if text(s.hostText) == "" {
			return "监听地址不能为空"
		}
	case "maxInflight":
		v, err := strconv.ParseInt(text(s.maxInflightTxt), 10, 64)
		if err != nil || v < 0 {
			return "在途上限须是不小于 0 的整数；0 表示不限制"
		}
	case "keepAlive":
		v, err := strconv.ParseInt(text(s.keepAliveText), 10, 64)
		if err != nil || v < 1 {
			return "keep-alive 需是不小于 1 的整数（秒）"
		}
	case "maxBodyMB":
		v, err := strconv.ParseInt(text(s.maxBodyText), 10, 64)
		if err != nil || v < 1 {
			return "请求体上限需是不小于 1 的整数（MB）"
		}
	case "streamIdle":
		v, err := strconv.Atoi(text(s.streamIdleText))
		if err != nil || v < 1 || v > 3600 {
			return "流式空闲超时必须是 1–3600 的整数（秒）"
		}
	case "nonStreamIdle":
		v, err := strconv.Atoi(text(s.nonStreamIdleText))
		if err != nil || v < 1 || v > 3600 {
			return "非流式空闲超时必须是 1–3600 的整数（秒）"
		}
	case "sessionTTL":
		v, err := strconv.Atoi(text(s.sessionTTLText))
		if err != nil || v < 1 || v > 1440 {
			return "粘性 TTL 必须是 1–1440 的整数（分钟）"
		}
	case "retention":
		v, err := strconv.Atoi(text(s.retentionText))
		if err != nil || v < 1 {
			return "日志保留天数必须不小于 1"
		}
	case "modelRefresh", "usageRefresh", "driftCheck", "idleSweep":
		var raw string
		switch field {
		case "modelRefresh":
			raw = s.modelRefreshText
		case "usageRefresh":
			raw = s.usageRefreshText
		case "driftCheck":
			raw = s.driftCheckText
		case "idleSweep":
			raw = s.idleSweepText
		}
		if text(raw) == "" {
			return "" // empty reads as "leave at the loaded value" only via base diff
		}
		v, err := strconv.ParseInt(text(raw), 10, 64)
		if err != nil || v < 1 {
			return "间隔需是不小于 1 的整数（秒）"
		}
	}
	return ""
}

// saveSettings validates every editable field, then patches the config. The
// patch speaks the config's JSON key names; seconds fields convert back to
// milliseconds.
func (s *uiState) saveSettings() {
	s.settingsError = ""
	if err := s.validateSettings(); err != "" {
		s.settingsError = err
		return
	}
	port, _ := strconv.Atoi(strings.TrimSpace(s.portText))
	inflight, _ := strconv.ParseInt(strings.TrimSpace(s.maxInflightTxt), 10, 64)
	keepAlive, _ := strconv.ParseInt(strings.TrimSpace(s.keepAliveText), 10, 64)
	streamIdle, _ := strconv.Atoi(strings.TrimSpace(s.streamIdleText))
	nonStreamIdle, _ := strconv.Atoi(strings.TrimSpace(s.nonStreamIdleText))
	retention, _ := strconv.Atoi(strings.TrimSpace(s.retentionText))
	sessionTTL, _ := strconv.Atoi(strings.TrimSpace(s.sessionTTLText))
	maxBody, _ := strconv.ParseInt(strings.TrimSpace(s.maxBodyText), 10, 64)
	// A cleared interval field means "keep the loaded value": an accidental
	// 0 would read as an instant loop, not as "off".
	modelRefresh := s.secondsOrLoaded(s.modelRefreshText, s.settings.ModelRefreshIntervalMs)
	usageRefresh := s.secondsOrLoaded(s.usageRefreshText, s.settings.AccountUsageRefreshMs)
	driftCheck := s.secondsOrLoaded(s.driftCheckText, s.settings.DriftCheckIntervalMs)
	idleSweep := s.secondsOrLoaded(s.idleSweepText, s.settings.IdleWindowSweepInterval)
	patch := map[string]any{
		"host":        strings.TrimSpace(s.hostText),
		"port":        port,
		"maxInflight": inflight,
		// Restart-required keys: the listener and the caps are read once at
		// boot, so the result's RestartRequired says so.
		"keepAliveTimeoutMs": keepAlive * 1000,
		"maxBodyMB":          maxBody,
		"allowAnonymous":     s.allowAnonymous,
		"logLevel":           s.levelText,
		"logRetentionDays":   retention,
		"logFile":            strings.TrimSpace(s.logFileText),
		"defaultModel":       strings.TrimSpace(s.defaultModel),
		// The watchdogs and refresh intervals apply to new work immediately.
		"streamIdleMs":              streamIdle * 1000,
		"nonStreamIdleMs":           nonStreamIdle * 1000,
		"modelRefreshIntervalMs":    modelRefresh * 1000,
		"accountUsageRefreshMs":     usageRefresh * 1000,
		"driftCheckIntervalMs":      driftCheck * 1000,
		"idleWindowSweepIntervalMs": idleSweep * 1000,
		"routing": map[string]any{
			"sessionAffinity":   s.sessionAffinity,
			"sessionTtlMinutes": sessionTTL,
		},
		"privacy": map[string]any{
			"enabled": s.privacyEnabled,
			"action":  s.privacyAction,
			"restore": s.privacyRestore,
			"kinds":   s.privacyKindsPatch(),
		},
	}
	go func() {
		result, err := s.app.Admin.SaveSettings(context.Background(), patch)
		if s.win == nil {
			return
		}
		s.win.Update(func() {
			if err != nil {
				// The settings page carries its own error banner beside the
				// fields; a toast would say the same thing twice.
				s.settingsError = err.Error()
				return
			}
			if len(result.RestartRequired) > 0 {
				s.flash("已保存，需重启生效: "+strings.Join(result.RestartRequired, ", "), false)
				s.reloadQuiet()
				return
			}
			s.flash("设置已保存", false)
			s.reloadQuiet()
		})
	}()
}

// secondsOrLoaded parses a seconds field, falling back to the loaded
// milliseconds when the field was cleared.
func (s *uiState) secondsOrLoaded(text string, loadedMs int64) int64 {
	if strings.TrimSpace(text) == "" {
		return loadedMs / 1000
	}
	v, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	if err != nil {
		return loadedMs / 1000
	}
	return v
}

// validateSettings runs every field's live check; the first failure becomes
// the save error. The field banners keep pointing at their own fields.
func (s *uiState) validateSettings() string {
	for _, field := range []string{"host", "port", "maxInflight", "keepAlive",
		"maxBodyMB", "sessionTTL", "streamIdle", "nonStreamIdle", "retention",
		"modelRefresh", "usageRefresh", "driftCheck", "idleSweep"} {
		if msg := s.settingsFieldError(field); msg != "" {
			return msg
		}
	}
	switch s.levelText {
	case "debug", "info", "warn", "error":
	default:
		return "日志级别必须是 debug / info / warn / error 之一"
	}
	return ""
}

// privacyFieldValue is the privacy form flattened for dirty diffing.
func (s *uiState) privacyFieldValue() string {
	parts := []string{
		strconv.FormatBool(s.privacyEnabled), s.privacyAction,
		strconv.FormatBool(s.privacyRestore),
	}
	for _, kind := range privacyKindLabels {
		parts = append(parts, kind.Key+"="+strconv.FormatBool(s.privacyKinds[kind.Key]))
	}
	return strings.Join(parts, "/")
}

// privacyKindsPatch is the kinds object sent on save: every known kind,
// explicitly on or off. Before settings load it is nil, which the dry-run
// reads as "the saved switches".
func (s *uiState) privacyKindsPatch() map[string]bool {
	if s.privacyKinds == nil {
		return nil
	}
	out := make(map[string]bool, len(privacyKindLabels))
	for _, kind := range privacyKindLabels {
		out[kind.Key] = s.privacyKinds[kind.Key]
	}
	return out
}
