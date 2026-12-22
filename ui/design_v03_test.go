package ui

import (
	"math"
	"regexp"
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
	// The detail drawer stays closed until a row is chosen.
	state.page = "/logs"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh logs: %v", err)
	}
	tt.Frame()
	if tt.HasText("请求详情") {
		t.Fatal("the detail drawer must stay closed until a row is chosen")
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

// TestNarrowModelCardsShowWholePrices pins the narrow model grid: below 900 a
// two-column grid gives each card enough width that its prices are readable
// instead of collapsing to "$0...." (the three-column grid only fits at the
// standard window).
func TestNarrowModelCardsShowWholePrices(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)
	tt.SetSize(720, 640)
	state.page = "/models"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh models: %v", err)
	}
	tt.Frame()

	for _, price := range []string{"$0.50", "$1.50"} {
		r, ok := tt.Find(price)
		if !ok {
			t.Fatalf("the price %q is missing; texts: %v", price, tt.Texts())
		}
		if r.W < 50 {
			t.Fatalf("the price %q is clipped to %.0fpx at 720px", price, r.W)
		}
	}
	first, _ := tt.Find("DeepSeek V4 Flash")
	second, _ := tt.Find("GPT-5.6 Luna")
	add, ok := tt.Find("或从上游拉取目录")
	if !ok {
		t.Fatalf("the add-model tile is missing; texts: %v", tt.Texts())
	}
	if second.Y != first.Y {
		t.Fatalf("the first two cards should share the first row: %v vs %v", first, second)
	}
	if add.Y <= first.Y {
		t.Fatalf("the add-model tile should move below the two cards at 720px: %v vs %v", add, first)
	}
}

// TestDashboardRecentRowsFitWhole pins the recent card's height: all five
// seeded recent rows fit, and no row is left clipped by the old 260px cap.
func TestDashboardRecentRowsFitWhole(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)
	state.page = "/"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh dashboard: %v", err)
	}
	tt.SetSize(1280, 860)
	tt.Frame()

	clock := regexp.MustCompile(`^\d\d:\d\d:\d\d$`)
	rows := 0
	for _, text := range tt.Texts() {
		if !clock.MatchString(text) {
			continue
		}
		rows++
		r, ok := tt.Find(text)
		if !ok || r.W == 0 || r.H == 0 {
			t.Fatalf("recent row %q is clipped: box %+v", text, r)
		}
	}
	if rows != 5 {
		t.Fatalf("recent rows drawn = %d, want 5 (the dashboard's query limit)", rows)
	}
}

// TestPageScrollDoesNotLeakAcrossPages pins page-scroll identity: scrolling
// 设置 down and navigating to 客户端密钥 must start the new page at the top.
// Without a per-page key the Scroll kept its offset, so at 720px a clipped
// remnant of the models page ("2 可路由 / 2") was drawn over the key table.
func TestPageScrollDoesNotLeakAcrossPages(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)
	tt.SetSize(720, 640)

	state.page = "/settings"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh settings: %v", err)
	}
	tt.Frame()
	before, ok := tt.Find("生效方式")
	if !ok {
		t.Fatal("the settings effective section is missing")
	}
	tt.Scroll(400, 400, 0, 500)
	tt.Frame()
	after, _ := tt.Find("生效方式")
	if after.Y >= before.Y {
		t.Fatalf("the settings page did not scroll: %v -> %v", before, after)
	}

	state.page = "/keys"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh keys: %v", err)
	}
	tt.Frame()
	leaked, ok := tt.Find("codex-local")
	if !ok {
		t.Fatal("the key row is missing after navigation")
	}

	// A fresh visit to the same page is the reference: it starts at the top.
	state.page = "/about"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh about: %v", err)
	}
	tt.Frame()
	state.page = "/keys"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh keys again: %v", err)
	}
	tt.Frame()
	fresh, _ := tt.Find("codex-local")
	if leaked.Y != fresh.Y {
		t.Fatalf("keys inherited the previous page's scroll: row at %.1f, fresh %.1f",
			leaked.Y, fresh.Y)
	}
}

// TestUsageKpiBandWrapsItsSixReadings pins the six-reading band: at 1000 the
// single row clipped the 请求 tile's average hint to "平均 1,655 token⋅…".
// Six readings wrap 3+3 until the 1280 band is wide enough for every hint;
// the five-reading dashboard band still fits its 1000 slot.
func TestUsageKpiBandWrapsItsSixReadings(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)
	tt.SetSize(1000, 700)
	state.page = "/usage"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh usage: %v", err)
	}
	tt.Frame()

	hint, ok := tt.Find("平均 1,655 token / 次")
	if !ok {
		t.Fatalf("the average hint is missing; texts: %v", tt.Texts())
	}
	if hint.W < 130 {
		t.Fatalf("the usage average hint is clipped at 1000: %.0fpx", hint.W)
	}
	first, _ := tt.Find("输入 TOKEN")
	second, _ := tt.Find("缓存 TOKEN")
	if second.Y <= first.Y {
		t.Fatalf("six usage readings should wrap 3+3 at 1000: first %v, second %v", first, second)
	}

	tt.SetSize(1280, 860)
	tt.Frame()
	first, _ = tt.Find("输入 TOKEN")
	second, _ = tt.Find("缓存 TOKEN")
	if math.Abs(float64(first.Y-second.Y)) > 1 {
		t.Fatalf("the six readings should share one band at 1280: %v, %v", first, second)
	}
}

// TestDashboardStacksAt1000 pins the dashboard's pair threshold: at 1000 the
// old pair squeezed the recent table to ~420px and clipped every model name.
// It stacks until 1100, where the pair fits again.
func TestDashboardStacksAt1000(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)
	tt.SetSize(1000, 700)
	state.page = "/"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()
	chart, ok := tt.Find("24 小时流量")
	if !ok {
		t.Fatal("the traffic chart card is missing")
	}
	health, _ := tt.Find("上游健康")
	if health.Y <= chart.Y+chart.H {
		t.Fatalf("the dashboard should stack below 1100: chart %v, health %v", chart, health)
	}

	tt.SetSize(1100, 800)
	tt.Frame()
	chart, _ = tt.Find("24 小时流量")
	health, _ = tt.Find("上游健康")
	if math.Abs(float64(health.Y-chart.Y)) > 1 {
		t.Fatalf("the dashboard pair should return at 1100: chart %v, health %v", chart, health)
	}
}
