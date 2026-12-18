package ui

import (
	"testing"
	"time"

	"github.com/learningdog1/ada_prune/internal/admin"
)

// The v0.3 design-alignment tests: each pins one contract the redesign
// introduced, in the same headless style as ux_test.

// TestFailureFeedbackIsAToast pins the feedback contract: outcomes surface as
// toasts in the window's overlay stack — a success shows for three seconds and
// clears itself, a failure stays until its close button, and neither takes any
// room from the page header.
func TestFailureFeedbackIsAToast(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)

	state.page = "/providers"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()

	state.flash("探活失败: 401 invalid_api_key", true)
	tt.Frame()
	if state.lastToast.Type != "error" || state.lastToast.Timeout >= 0 {
		t.Fatalf("failure toast = %+v, want an error that stays until closed", state.lastToast)
	}
	if !tt.HasText("探活失败") {
		t.Fatal("the toast stack should render the failure")
	}

	// A success shows as its own toast; it must not clear the failure.
	state.flash("探活成功", false)
	tt.Frame()
	if state.lastToast.Type != "success" || state.lastToast.Timeout != 3*time.Second {
		t.Fatalf("success toast = %+v, want a three-second success", state.lastToast)
	}
	if !tt.HasText("探活成功") {
		t.Fatal("the toast stack should render the success")
	}

	// The close button is the failure's only way out.
	if err := tt.Click("关闭提示"); err != nil {
		t.Fatalf("dismiss the failure toast: %v", err)
	}
	tt.Frame()
	if len(state.toastQueue) != 0 {
		t.Fatalf("queue = %d, want it drained by the view", len(state.toastQueue))
	}
}

// TestDashboardKpiDeltaReadsYesterday pins the KPI band's compare lines: with
// seeded traffic the readings carry a colored delta against yesterday's bucket.
func TestDashboardKpiDeltaReadsYesterday(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)

	state.page = "/"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()

	if !tt.HasText("今日请求") {
		t.Fatal("the KPI band is missing")
	}
	// The seeded rows land today, so the delta reads "yesterday had none".
	if !tt.HasText("昨日无数据") {
		t.Fatalf("the compare line is missing; texts: %v", tt.Texts())
	}
	if !tt.HasText("上游健康") || !tt.HasText("最近请求") {
		t.Fatal("the health and recent cards are missing")
	}
}

// TestKeysPageCreateDialogAndBanner pins the key flow: the header button opens
// the dialog, a create fills the one-time banner, and the接入 block carries
// the env lines with a masked key.
func TestKeysPageCreateDialogAndBanner(t *testing.T) {
	state, tt := newTester(t)

	state.page = "/keys"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()

	if err := tt.Click("新建客户端密钥"); err != nil {
		t.Fatalf("open the create dialog: %v", err)
	}
	tt.Frame()
	if !state.keyFormOpen {
		t.Fatal("the key dialog should be open")
	}
	state.keyFormName = "from-test"
	if err := tt.Click("创建"); err != nil {
		t.Fatalf("create the key: %v", err)
	}
	// The create runs off the main thread; wait for the banner to fill.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && state.createdToken == "" {
		time.Sleep(10 * time.Millisecond)
	}
	tt.Frame()
	if state.createdToken == "" {
		t.Fatalf("a create should fill the one-time banner; error %q", state.keyFormError)
	}
	for _, text := range []string{"新密钥已创建 · 仅显示这一次", "下游接入", "OPENAI_BASE_URL=", "一次性的边界"} {
		if !tt.HasText(text) {
			t.Fatalf("the keys page is missing %q; texts: %v", text, tt.Texts())
		}
	}
}

// TestSettingsLiveValidationAndCategories pins the settings page's six
// categories, their counts, and the port's live field error.
func TestSettingsLiveValidationAndCategories(t *testing.T) {
	state, tt := newTester(t)

	state.page = "/settings"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()

	for _, name := range []string{"服务", "协议", "看门狗", "日志", "上游", "数据"} {
		if !tt.HasText(name) {
			t.Fatalf("the category %q is missing; texts: %v", name, tt.Texts())
		}
	}

	// An out-of-range port reports under the field while typing, before any
	// save is attempted.
	state.portText = "70000"
	tt.Frame()
	if !tt.HasText("端口需在 1–65535 之间") {
		t.Fatalf("the live port error is missing; texts: %v", tt.Texts())
	}
	if err := tt.Click("看门狗"); err != nil {
		t.Fatalf("switch section: %v", err)
	}
	tt.Frame()
	if !tt.HasText("生效方式") {
		t.Fatal("the effect table is missing")
	}
}

// TestSettingsDiffPreviewListsChanges pins the 改动预览 card: a changed field
// shows its old and new values and the effect table names the restart rule.
func TestSettingsDiffPreviewListsChanges(t *testing.T) {
	state, tt := newTester(t)

	state.page = "/settings"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	state.hostText = "0.0.0.0"
	tt.Frame()

	if !tt.HasText("改动预览") {
		t.Fatal("the diff preview card is missing")
	}
	if !tt.HasText("0.0.0.0") {
		t.Fatal("the new value is missing from the preview")
	}
	if state.dirtySettingsCount() != 1 {
		t.Fatalf("dirty count = %d, want 1", state.dirtySettingsCount())
	}
}

// TestPortraitWidthFoldsTheRail pins the 768 behavior: at a portrait width the
// KPI band wraps (one surface, three then two readings) while the sidebar
// keeps every page reachable folded.
func TestPortraitWidthFoldsTheRail(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)

	tt.SetSize(768, 1024)
	state.page = "/"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()

	// The band is one surface; the wrap shows the same five labels.
	for _, label := range []string{"今日请求", "成功率", "费用 · USD"} {
		if !tt.HasText(label) {
			t.Fatalf("the wrapped KPI band is missing %q; texts: %v", label, tt.Texts())
		}
	}
	// The log drawer never claims its wide column at this width.
	state.page = "/logs"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh logs: %v", err)
	}
	tt.Frame()
	if tt.HasText("请求详情") {
		t.Fatal("the wide drawer must stay closed until a row is chosen")
	}
}

// TestProviderPageCarriesMeters pins the provider page's instrument strip and
// the water-level meters in its list rows.
func TestProviderPageCarriesMeters(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)

	state.page = "/providers"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()

	for _, text := range []string{"上游", "可用", "凭据", "可路由模型"} {
		if !tt.HasText(text) {
			t.Fatalf("the provider KPI band is missing %q; texts: %v", text, tt.Texts())
		}
	}
	if !tt.HasText("凭据 1/1") || !tt.HasText("模型 2/2") {
		t.Fatalf("the list row meters are missing; texts: %v", tt.Texts())
	}
}

// TestKeyExpiryShowsAsExpired pins the derived status: a key whose expiry has
// passed reads 已过期 regardless of its enabled flag.
func TestKeyExpiryShowsAsExpired(t *testing.T) {
	state, tt := newTester(t)

	state.page = "/keys"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	past := time.Now().Add(-24 * time.Hour).UnixMilli()
	if _, err := state.app.Admin.CreateClientKey(mustContext(t), admin.ClientKeyInput{Name: "stale"}); err != nil {
		t.Fatalf("create key: %v", err)
	}
	if _, err := state.app.Store.DB().Exec(
		`UPDATE client_keys SET expires_at = ? WHERE name = ?`, past, "stale"); err != nil {
		t.Fatalf("backdate expiry: %v", err)
	}
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()
	if !tt.HasText("已过期") {
		t.Fatalf("the expired status is missing; texts: %v", tt.Texts())
	}
}

// TestNarrowWindowCompactsTables pins the narrow-window contract: below their
// breakpoints the tables drop secondary columns instead of clipping their
// fixed action column off the right edge.
func TestNarrowWindowCompactsTables(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)

	tt.SetSize(720, 900)

	state.page = "/logs"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh logs: %v", err)
	}
	tt.Frame()
	if tt.HasText("TTFT") {
		t.Fatalf("the compact log table should drop its secondary columns; texts: %v", tt.Texts())
	}
	if !tt.HasText("费用") {
		t.Fatal("the compact log table should keep its cost column")
	}

	state.page = "/keys"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh keys: %v", err)
	}
	tt.Frame()
	if tt.HasText("允许模型") {
		t.Fatalf("the compact key table should drop its secondary columns; texts: %v", tt.Texts())
	}
	if !tt.HasText("额度（已用 / 上限）") {
		t.Fatal("the compact key table should keep its quota column")
	}
}

// TestNarrowModelFiltersWrap pins the narrow model filter layout: at the
// minimum window the search field and the provider select can no longer stay
// on one line with the capability facets, so the row splits in two and every
// facet keeps its full clickable width instead of collapsing to an ellipsis.
func TestNarrowModelFiltersWrap(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)
	tt.SetSize(720, 640)
	state.page = "/models"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh models: %v", err)
	}
	tt.Frame()

	for _, label := range []string{"全部 2", "流式 2", "工具 2", "视觉 1"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("model filter facet %q is missing at 720px; texts: %v", label, tt.Texts())
		}
		if r.W < 24 {
			t.Fatalf("model filter facet %q collapsed to %.0fpx at 720px", label, r.W)
		}
	}
	if _, ok := tt.Find("全部供应商"); !ok {
		t.Fatal("the provider scope select is missing at 720px")
	}
	if _, ok := tt.Find("2 可路由 / 2"); !ok {
		t.Fatal("the routable count is missing at 720px")
	}
}
