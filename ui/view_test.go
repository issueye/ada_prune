package ui

import (
	"testing"

	gui "github.com/egoist/mygo/ui"

	"github.com/learningdog1/ada_prune/internal/admin"
	"github.com/learningdog1/ada_prune/internal/app"
)

// newTester boots a real app on a temp directory and gives a headless tester for
// its view. No network and no window are involved.
func newTester(t *testing.T) (*uiState, *gui.Tester) {
	t.Helper()
	a, err := app.New(app.Options{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	t.Cleanup(a.Close)

	state := newUIState(a)
	return state, gui.NewTester(state.view, 1280, 860)
}

func TestDashboardRenders(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)

	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()

	if !tt.HasText("总览") {
		t.Fatalf("page title is missing; texts: %v", tt.Texts())
	}
	if !tt.HasText("今日请求") {
		t.Fatalf("KPI label is missing; texts: %v", tt.Texts())
	}
	if !tt.HasText("24 小时流量") {
		t.Fatal("the chart panel is missing")
	}
	if !tt.HasText("上游健康") {
		t.Fatal("the health panel is missing")
	}
	if !tt.HasText("最近请求") {
		t.Fatal("the recent panel is missing")
	}
}

func TestNavigationSwitchesPages(t *testing.T) {
	state, tt := newTester(t)

	for _, tc := range []struct {
		label string
		page  string
	}{
		{"供应商", "/providers"},
		{"模型", "/models"},
		{"凭据", "/credentials"},
		{"客户端密钥", "/keys"},
		{"端点", "/endpoints"},
		{"设置", "/settings"},
		{"关于", "/about"},
		{"总览", "/"},
	} {
		if err := tt.Click(tc.label); err != nil {
			t.Fatalf("click %q: %v", tc.label, err)
		}
		if state.page != tc.page {
			t.Fatalf("after clicking %q page = %q, want %q", tc.label, state.page, tc.page)
		}
		// Rendering the page must not panic with empty data.
		tt.Frame()
	}
}

func TestEmptyStatesGuideTheUser(t *testing.T) {
	state, tt := newTester(t)

	state.page = "/providers"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()
	if !tt.HasText("还没有供应商") {
		t.Fatalf("empty state is missing; texts: %v", tt.Texts())
	}

	state.page = "/keys"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()
	if !tt.HasText("还没有客户端密钥") {
		t.Fatalf("key empty state is missing; texts: %v", tt.Texts())
	}
}

func TestClientKeyCopyToClipboard(t *testing.T) {
	state, tt := newTester(t)

	const token = "sk-prune-0123456789abcdef0123456789abcdef"
	state.createdToken = token
	state.page = "/keys"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()
	if !tt.HasText(token) {
		t.Fatalf("one-time token banner is missing; texts: %v", tt.Texts())
	}
	if err := tt.Click("复制"); err != nil {
		t.Fatalf("click copy: %v", err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != token {
		t.Fatalf("clipboard = %q, want the created token", got)
	}
	if state.lastToast.Title != "已复制到剪贴板" || state.lastToast.Type != "success" {
		t.Fatalf("toast = %+v, want a copy confirmation", state.lastToast)
	}
}

// TestClientKeyRowCopyRevealsStoredPlaintext pins the row dropdown's copy: the
// stored plaintext decrypts onto the clipboard without rotating the key,
// but only after the reveal confirmation.
func TestClientKeyRowCopyRevealsStoredPlaintext(t *testing.T) {
	state, tt := newTester(t)

	created, err := state.app.Admin.CreateClientKey(mustContext(t), admin.ClientKeyInput{Name: "codex-local"})
	if err != nil {
		t.Fatalf("create client key: %v", err)
	}
	state.page = "/keys"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()

	if err := tt.Click("更多"); err != nil {
		t.Fatalf("open row menu: %v", err)
	}
	tt.Frame()
	if err := tt.Click("复制"); err != nil {
		t.Fatalf("click copy: %v", err)
	}
	tt.Frame()
	// Revealing the stored plaintext is confirmed first: nothing reaches
	// the clipboard until the user agrees.
	if got := tt.Clipboard(); got != "" {
		t.Fatalf("clipboard = %q before confirmation, want untouched", got)
	}
	if err := tt.Click("复制明文"); err != nil {
		t.Fatalf("confirm copy: %v", err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != created.Token {
		t.Fatalf("clipboard = %q, want the stored token", got)
	}
	if state.lastToast.Title != "已复制到剪贴板" || state.lastToast.Type != "success" {
		t.Fatalf("toast = %+v, want a copy confirmation", state.lastToast)
	}
}

// TestClientKeyRowCopyLegacyKeyExplainsRotation pins the pre-upgrade path: a
// key without a stored cipher cannot be revealed, and the message says what to
// do instead of surfacing raw English.
func TestClientKeyRowCopyLegacyKeyExplainsRotation(t *testing.T) {
	state, tt := newTester(t)

	created, err := state.app.Admin.CreateClientKey(mustContext(t), admin.ClientKeyInput{Name: "legacy"})
	if err != nil {
		t.Fatalf("create client key: %v", err)
	}
	// Simulate a row minted before encrypted storage.
	if _, err := state.app.Store.DB().Exec(`UPDATE client_keys SET key_encrypted = NULL WHERE id = ?`, created.ID); err != nil {
		t.Fatalf("clear key_encrypted: %v", err)
	}
	state.page = "/keys"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()

	if err := tt.Click("更多"); err != nil {
		t.Fatalf("open row menu: %v", err)
	}
	tt.Frame()
	if err := tt.Click("复制"); err != nil {
		t.Fatalf("click copy: %v", err)
	}
	tt.Frame()
	if err := tt.Click("复制明文"); err != nil {
		t.Fatalf("confirm copy: %v", err)
	}
	tt.Frame()
	if state.lastToast.Title != "该密钥创建于旧版本，无法取回明文；轮换一次即可获得可复制的新密钥" ||
		state.lastToast.Type != "error" {
		t.Fatalf("toast = %+v, want the rotation hint", state.lastToast)
	}
	if got := tt.Clipboard(); got != "" {
		t.Fatalf("clipboard = %q, want it untouched", got)
	}
}

func TestProviderListShowsAccessMode(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state) // an openai_compatible provider: API
	if _, err := state.app.Admin.CreateProvider(mustContext(t), admin.ProviderInput{
		Name:    "CC 反代",
		Kind:    "command_code",
		BaseURL: "https://api.commandcode.ai",
	}); err != nil {
		t.Fatalf("create reverse proxy provider: %v", err)
	}

	state.page = "/providers"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()
	if !tt.HasText("API") {
		t.Fatalf("API badge is missing; texts: %v", tt.Texts())
	}
	if !tt.HasText("反代") {
		t.Fatalf("reverse proxy badge is missing; texts: %v", tt.Texts())
	}

	// The detail panel of the reverse proxy row carries the same badge and
	// the credential warning the design pins on an unusable upstream.
	state.providerSel = len(state.providers) - 1
	tt.Frame()
	if !tt.HasText("凭据为空 · 上游请求会被 400，不落数据面") {
		t.Fatalf("detail panel is missing; texts: %v", tt.Texts())
	}
}

func TestSettingsPageShowsPinnedKeys(t *testing.T) {
	t.Setenv("PRUNE_PORT", "4555")
	state, tt := newTester(t)

	state.page = "/settings"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()

	if !tt.HasText("设置") {
		t.Fatal("settings title is missing")
	}
	// The pinned keys live in their own section; the left column advertises it.
	if !tt.HasText("环境") {
		t.Fatalf("the env section is missing from the category list; texts: %v", tt.Texts())
	}
	if err := tt.Click("环境"); err != nil {
		t.Fatalf("open the env section: %v", err)
	}
	tt.Frame()
	// The port comes from the environment, so the section must say it is pinned.
	if !tt.HasText("由环境变量提供") {
		t.Fatalf("pinned-key notice is missing; texts: %v", tt.Texts())
	}
}

func TestAboutPageListsAdapters(t *testing.T) {
	state, tt := newTester(t)

	state.page = "/about"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()

	if !tt.HasText("已注册适配器") {
		t.Fatal("adapter panel is missing")
	}
	if !tt.HasText("Command Code") {
		t.Fatalf("adapter label is missing; texts: %v", tt.Texts())
	}
}

func TestFormattingHelpers(t *testing.T) {
	if got := fmtInt(1234567); got != "1,234,567" {
		t.Errorf("fmtInt = %q", got)
	}
	if got := fmtTokens(1500); got != "1.5K" {
		t.Errorf("fmtTokens = %q", got)
	}
	if got := fmtDuration(1500); got != "1.5s" {
		t.Errorf("fmtDuration = %q", got)
	}
	if got := mask("user_0123456789abcdef"); got != "user_012…cdef" {
		t.Errorf("mask = %q", got)
	}
}

func TestTitleBarSearchOpensPalette(t *testing.T) {
	state, tt := newTester(t)
	tt.Frame()

	if err := tt.Click("搜索页面、上游或模型"); err != nil {
		t.Fatalf("click palette doorway: %v", err)
	}
	if !state.paletteOpen {
		t.Fatal("the title bar search should open the command palette")
	}
	tt.Frame()
	// The footer's keycaps mark the palette's body: one cap per key.
	if !tt.HasText("Enter") || !tt.HasText("直达页面") {
		t.Fatalf("palette body is missing; texts: %v", tt.Texts())
	}
	if !tt.HasText("个结果") {
		t.Fatalf("the result count is missing; texts: %v", tt.Texts())
	}
}

func TestThemeTogglePersists(t *testing.T) {
	state, tt := newTester(t)
	tt.Frame()

	if err := tt.Click("切换到深色"); err != nil {
		t.Fatalf("click theme toggle: %v", err)
	}
	if !state.dark {
		t.Fatal("theme toggle should select the dark palette")
	}
	v, err := state.app.Store.GetSetting(settingTheme)
	if err != nil {
		t.Fatalf("read theme setting: %v", err)
	}
	if v != "dark" {
		t.Fatalf("stored theme = %q, want dark", v)
	}
}
