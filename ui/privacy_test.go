package ui

import (
	"strings"
	"testing"
)

// The privacy section renders at the narrow breakpoint and its switches
// participate in the settings dirty tracking.
func TestPrivacySettingsSectionRenders(t *testing.T) {
	state, tt := newTester(t)
	state.page = "/settings"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh settings: %v", err)
	}
	state.settingsSection = "隐私脱敏"
	tt.SetSize(720, 640)
	tt.Frame()

	for _, want := range []string{"启用隐私脱敏", "响应还原", "命中动作", "检测类别", "试运行", "重置占位符盐"} {
		if !tt.HasText(want) {
			t.Errorf("privacy section missing %q; texts: %v", want, tt.Texts())
		}
	}
	if state.privacyEnabled {
		t.Error("privacy should default to off")
	}
	if dirty := state.dirtySettingsCount(); dirty != 0 {
		t.Errorf("fresh settings dirty = %d, want 0", dirty)
	}
	state.privacyEnabled = true
	if dirty := state.dirtySettingsCount(); dirty != 1 {
		t.Errorf("after enabling privacy dirty = %d, want 1", dirty)
	}
}

// The dry-run preview is local: hits are named, the preview is redacted.
func TestPrivacyDryRunPreview(t *testing.T) {
	state, _ := newTester(t)
	state.privacyDryRunText = "联系 alice@corp.com，电话 13912345678"
	state.runPrivacyDryRun()
	if strings.Contains(state.privacyDryRunPreview, "alice@corp.com") ||
		strings.Contains(state.privacyDryRunPreview, "13912345678") {
		t.Errorf("preview leaks originals: %q", state.privacyDryRunPreview)
	}
	if !strings.Contains(state.privacyDryRunHits, "邮箱") ||
		!strings.Contains(state.privacyDryRunHits, "手机号") {
		t.Errorf("hits line wrong: %q", state.privacyDryRunHits)
	}
}
