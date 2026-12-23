package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/learningdog1/ada_prune/internal/admin"
)

// TestRedactProxyURL pins the detail panel's proxy rendering: the password
// half of user:pass@host never reaches the screen.
func TestRedactProxyURL(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", ""},
		{"http://127.0.0.1:7890", "http://127.0.0.1:7890"},
		{"http://user:secret@127.0.0.1:7890", "http://user:%2A%2A%2A@127.0.0.1:7890"},
		{"socks5://user@127.0.0.1:1080", "socks5://user@127.0.0.1:1080"},
		{"not a url with user:secret@host", "已配置（凭据已隐藏）"},
	} {
		if got := redactProxyURL(tc.in); got != tc.want {
			t.Errorf("redactProxyURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if strings.Contains(redactProxyURL(tc.in), "secret") {
			t.Errorf("redactProxyURL(%q) leaks the password", tc.in)
		}
	}
}

// TestProviderFormSecretsMaskedByDefault pins the form's secret fields: the
// upstream key, the proxy credentials and the header block do not render in
// cleartext until the user explicitly reveals them.
func TestProviderFormSecretsMaskedByDefault(t *testing.T) {
	state, tt := newTester(t)
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	state.openNewProvider()
	state.formSecret = "sk-upstream-secret"
	state.formProxy = "http://user:proxy-pass@127.0.0.1:7890"
	state.formHeaders = "Authorization: Bearer header-secret"
	tt.Frame()

	for _, secret := range []string{"sk-upstream-secret", "proxy-pass", "header-secret"} {
		if tt.HasText(secret) {
			t.Fatalf("the form renders %q in cleartext; texts: %v", secret, tt.Texts())
		}
	}
	if !tt.HasText("已填写 1 行 Header，内容已隐藏") {
		t.Fatalf("the hidden header summary is missing; texts: %v", tt.Texts())
	}

	// Revealing is explicit, and closing the form re-masks everything.
	if err := tt.Click("显示并编辑"); err != nil {
		t.Fatalf("reveal headers: %v", err)
	}
	tt.Frame()
	// The editor's content is not a text element, so the reveal shows up as
	// the toggle state plus the 隐藏 button replacing 显示并编辑.
	if !state.formShowHeaders || !tt.HasText("隐藏") || tt.HasText("显示并编辑") {
		t.Fatalf("revealing headers did not switch to the editor; texts: %v", tt.Texts())
	}
	state.closeProviderForm()
	if state.formShowSecret || state.formShowProxy || state.formShowHeaders {
		t.Fatal("closing the form must reset every reveal toggle")
	}
}

// TestOnboardingGuidePersistsUntilSetupDone pins the setup guide: creating
// the first provider no longer makes steps two and three unreachable.
func TestOnboardingGuidePersistsUntilSetupDone(t *testing.T) {
	state, tt := newTester(t)
	if _, err := state.app.Admin.CreateProvider(mustContext(t), admin.ProviderInput{
		Name:    "first upstream",
		Kind:    "openai_compatible",
		BaseURL: "https://api.example.com",
	}); err != nil {
		t.Fatalf("create provider: %v", err)
	}
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()
	if state.onboardingDone() {
		t.Fatal("setup cannot be done without a routable model and a client key")
	}
	if !tt.HasText("三步把网关接上") {
		t.Fatalf("the setup guide vanished after step one; texts: %v", tt.Texts())
	}
	if !tt.HasText("今日请求") {
		t.Fatal("the dashboard itself should stay usable under the guide")
	}

	if err := tt.Click("稍后再说"); err != nil {
		t.Fatalf("dismiss the guide: %v", err)
	}
	tt.Frame()
	if tt.HasText("三步把网关接上") {
		t.Fatal("the guide should hide for the session after dismissal")
	}
}

// TestCreateKeyFromDashboardLandsOnKeysPage pins the guide's third step:
// the plaintext banner must appear where the user is looking.
func TestCreateKeyFromDashboardLandsOnKeysPage(t *testing.T) {
	state, tt := newTester(t)
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	state.openKeyForm()
	state.keyFormName = "from-guide"
	state.createClientKey()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && state.createdToken == "" {
		time.Sleep(10 * time.Millisecond)
	}
	if state.createdToken == "" {
		t.Fatalf("create did not produce a token; error %q", state.keyFormError)
	}
	if state.page != "/keys" {
		t.Fatalf("page = %q after creating from the dashboard, want /keys", state.page)
	}
	// The navigation's load lands, then the banner is on screen.
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()
	if !tt.HasText("新密钥已创建") || !tt.HasText(state.createdToken) {
		t.Fatalf("the plaintext banner is not visible; texts: %v", tt.Texts())
	}
}

// TestLogsFilterNoMatchKeepsFilters pins the log page's empty result: the
// filters stay reachable and the copy says "no matches", not "no requests".
func TestLogsFilterNoMatchKeepsFilters(t *testing.T) {
	state, tt := newTester(t)
	state.page = "/logs"
	state.logStatus = "5xx"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()
	if !tt.HasText("没有匹配的请求") {
		t.Fatalf("the no-match state is missing; texts: %v", tt.Texts())
	}
	if tt.HasText("还没有请求") {
		t.Fatal("a filtered empty result must not claim there are no requests")
	}
	if err := tt.Click("清除筛选"); err != nil {
		t.Fatalf("clear filters: %v", err)
	}
	if state.logStatus != "全部" || state.logEndpoint != "全部" {
		t.Fatalf("filters = %q/%q after clearing, want 全部/全部",
			state.logEndpoint, state.logStatus)
	}
}

// TestSettingsErrorRenders pins the save-time error banner: a refused save
// must say so on the page, not only in state.
func TestSettingsErrorRenders(t *testing.T) {
	state, tt := newTester(t)
	state.page = "/settings"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	state.settingsError = "端口已被占用"
	tt.Frame()
	if !tt.HasText("保存失败: 端口已被占用") {
		t.Fatalf("the settings error is not rendered; texts: %v", tt.Texts())
	}
}

// TestPageLoadingAndErrorStatesAreNotEmpty pins the tri-state body: before
// the first load lands a page shows loading (or the failure), never its
// empty-state call to action.
func TestPageLoadingAndErrorStatesAreNotEmpty(t *testing.T) {
	state, tt := newTester(t)
	state.page = "/providers"
	tt.Frame()
	if !tt.HasText("正在加载…") {
		t.Fatalf("the loading state is missing; texts: %v", tt.Texts())
	}
	if tt.HasText("还没有供应商") {
		t.Fatal("an unloaded page must not render its empty state")
	}

	state.pageErr = "store unavailable"
	tt.Frame()
	if !tt.HasText("加载失败") || !tt.HasText("重试") {
		t.Fatalf("the load-error state is missing; texts: %v", tt.Texts())
	}
	if tt.HasText("还没有供应商") {
		t.Fatal("a failed load must not render the empty state")
	}

	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()
	if !tt.HasText("还没有供应商") {
		t.Fatalf("the true empty state should render after loading; texts: %v", tt.Texts())
	}
}
