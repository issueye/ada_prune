package ui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	gui "github.com/egoist/mygo/ui"
	"github.com/learningdog1/ada_prune/internal/gateway"
	"github.com/learningdog1/ada_prune/internal/store"
)

// TestParseMiniPrefsDefaults: an empty store means the opt-in defaults —
// off, 88% opacity, passthrough on, no dragged position.
func TestParseMiniPrefsDefaults(t *testing.T) {
	p := parseMiniPrefs(func(string) (string, error) { return "", nil })
	if p.Enabled || p.Opacity != 0.88 || !p.Passthrough || p.HasPos {
		t.Fatalf("defaults = %+v, want off/0.88/passthrough/no position", p)
	}
}

// TestParseMiniPrefsStoredAndInvalid: stored values round-trip, opacity is
// clamped into the readable range, and garbage falls back per field.
func TestParseMiniPrefsStoredAndInvalid(t *testing.T) {
	stored := map[string]string{
		settingMiniEnabled:     "1",
		settingMiniOpacity:     "0.05", // below the floor: clamped, not invisible
		settingMiniPassthrough: "0",
		settingMiniX:           "120",
		settingMiniY:           "80",
	}
	p := parseMiniPrefs(func(key string) (string, error) { return stored[key], nil })
	if !p.Enabled || p.Opacity != 0.30 || p.Passthrough || !p.HasPos || p.X != 120 || p.Y != 80 {
		t.Fatalf("stored = %+v, want on/0.30 clamped/no passthrough/(120,80)", p)
	}

	garbage := map[string]string{
		settingMiniOpacity: "banana",
		settingMiniX:       "left",
		settingMiniY:       "80",
	}
	p = parseMiniPrefs(func(key string) (string, error) { return garbage[key], nil })
	if p.Opacity != 0.88 || p.HasPos {
		t.Fatalf("garbage = %+v, want default opacity and no position", p)
	}
}

// TestResolveMiniPosition: a dragged position survives while it lands on a
// connected display; off every work area it falls back to the primary
// display's top-right corner.
func TestResolveMiniPosition(t *testing.T) {
	primary := mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040}
	second := mygo.Rectangle{X: 1920, Y: 0, Width: 1280, Height: 720}
	areas := []mygo.Rectangle{primary, second}

	// No dragged position: default corner.
	if x, y := resolveMiniPosition(defaultMiniPrefs(), areas, primary); x != 1920-miniWidth-miniMargin || y != miniMargin {
		t.Fatalf("default = (%d,%d), want top-right corner", x, y)
	}
	// Dragged onto the second display: kept.
	p := defaultMiniPrefs()
	p.X, p.Y, p.HasPos = 2400, 300, true
	if x, y := resolveMiniPosition(p, areas, primary); x != 2400 || y != 300 {
		t.Fatalf("second display = (%d,%d), want (2400,300)", x, y)
	}
	// That display unplugged: back to the corner, not stranded at 2400.
	if x, y := resolveMiniPosition(p, []mygo.Rectangle{primary}, primary); x != 1920-miniWidth-miniMargin || y != miniMargin {
		t.Fatalf("unplugged = (%d,%d), want default corner", x, y)
	}
	// Negative coordinates (a display left of primary) are a real place.
	left := mygo.Rectangle{X: -1280, Y: 0, Width: 1280, Height: 720}
	p.X, p.Y = -900, 100
	if x, y := resolveMiniPosition(p, []mygo.Rectangle{primary, left}, primary); x != -900 || y != 100 {
		t.Fatalf("left display = (%d,%d), want (-900,100)", x, y)
	}
}

// TestTopModelsByRequests: ordering by requests, token tiebreak, cut to n,
// empty rows dropped, input untouched.
func TestTopModelsByRequests(t *testing.T) {
	rows := []store.UsageRow{
		{Model: "b", Requests: 5, InputTokens: 100},
		{Model: "a", Requests: 9, InputTokens: 10},
		{Model: "c", Requests: 5, InputTokens: 900},
		{Model: "", Requests: 99},
		{Model: "d", Requests: 0},
		{Model: "e", Requests: 1},
	}
	top := topModelsByRequests(rows, 3)
	if len(top) != 3 || top[0].Model != "a" || top[1].Model != "c" || top[2].Model != "b" {
		t.Fatalf("top = %+v, want [a c b]", top)
	}
	if rows[0].Model != "b" {
		t.Fatal("input rows were reordered")
	}
}

// TestMiniPrefsPersistThroughStore: toggling through the state writes the
// gui.mini.* keys a restart reads back. Headless: no window is created.
func TestMiniPrefsPersistThroughStore(t *testing.T) {
	state, _ := newTester(t)
	state.setMiniEnabled(true)
	state.setMiniOpacity(0.6)
	state.setMiniPassthrough(false)

	p := parseMiniPrefs(state.app.Store.GetSetting)
	if !p.Enabled || p.Opacity != 0.60 || p.Passthrough {
		t.Fatalf("persisted = %+v, want on/0.60/no passthrough", p)
	}
	state.toggleMini()
	if p := parseMiniPrefs(state.app.Store.GetSetting); p.Enabled {
		t.Fatal("toggleMini did not persist the off state")
	}
}

// TestMiniViewRendersLiveAndTop renders the card at its real 320 width with
// an in-flight call and today's model volume.
func TestMiniViewRendersLiveAndTop(t *testing.T) {
	state, _ := newTester(t)
	state.mini.data = miniData{
		Live: []gateway.LiveCall{{
			Model:     "OpenAI 主号/gpt-5.6-luna",
			Provider:  "OpenAI 主号",
			StartedAt: time.Now().Add(-12 * time.Second),
			Stream:    true,
		}},
		Today: store.UsageSummary{
			Requests: 42, Errors: 2, SuccessRate: 0.95,
			InputTokens: 120000, OutputTokens: 8000, Cost: 1.25,
		},
		Top: []store.UsageRow{
			{Model: "OpenAI 主号/gpt-5.6-luna", Requests: 30, InputTokens: 90000, OutputTokens: 6000},
			{Model: "a-very-long-provider-name/deepseek-v4-flash-experimental", Requests: 12, InputTokens: 30000, OutputTokens: 2000},
		},
		Loaded: true,
	}
	tt := gui.NewTester(state.miniView, miniWidth, miniHeight)
	tt.Frame()
	for _, want := range []string{
		"AdaPrune", "鼠标穿透", "正在调用", "OpenAI 主号/gpt-5.6-luna",
		"今日请求", "42", "成功率", "95%", "今日模型调用量", "30 次", "12 次",
	} {
		if !tt.HasText(want) {
			t.Fatalf("mini view missing %q; texts: %v", want, tt.Texts())
		}
	}
}

// TestMiniViewEmptyStates: idle with a recent model, and a day with no
// calls yet.
func TestMiniViewEmptyStates(t *testing.T) {
	state, _ := newTester(t)
	state.mini.data = miniData{Loaded: true, RecentModel: "OpenAI 主号/gpt-5.6-luna"}
	tt := gui.NewTester(state.miniView, miniWidth, miniHeight)
	tt.Frame()
	for _, want := range []string{"空闲", "今日暂无调用"} {
		if !tt.HasText(want) {
			t.Fatalf("idle mini view missing %q; texts: %v", want, tt.Texts())
		}
	}
	if !tt.HasText("最近 OpenAI 主号/gpt-5.6-luna") {
		t.Fatalf("recent model missing; texts: %v", tt.Texts())
	}
}

// TestFetchMiniDataFromSeededApp: one poll frame against a real app picks
// up today's summary, the per-model top list and the recent model.
func TestFetchMiniDataFromSeededApp(t *testing.T) {
	state, _ := newTester(t)
	seedDemoData(t, state)
	data := state.fetchMiniData(miniData{})
	if !data.Loaded {
		t.Fatal("fetchMiniData did not load")
	}
	if data.Today.Requests != 6 {
		t.Fatalf("today requests = %d, want 6 seeded", data.Today.Requests)
	}
	if len(data.Top) != 1 || data.Top[0].Requests != 6 {
		t.Fatalf("top = %+v, want the one seeded model with 6 calls", data.Top)
	}
	if data.RecentModel == "" || data.RecentModel != data.Top[0].Model {
		t.Fatalf("recent = %q, top model = %q", data.RecentModel, data.Top[0].Model)
	}
	if len(data.Live) != 0 {
		t.Fatalf("live = %+v, want none", data.Live)
	}
}

// TestMiniSettingsSectionAndTitleBarToggle: the settings 小窗 section
// renders its four controls, and the title-bar button flips the preference.
func TestMiniSettingsSectionAndTitleBarToggle(t *testing.T) {
	state, tt := newTester(t)
	state.page = "/settings"
	state.settingsSection = "小窗"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"启用小窗", "鼠标穿透", "透明度", "重置位置"} {
		if !tt.HasText(want) {
			t.Fatalf("settings 小窗 section missing %q; texts: %v", want, tt.Texts())
		}
	}

	if err := tt.Click("显示桌面小窗"); err != nil {
		t.Fatalf("click title-bar mini toggle: %v", err)
	}
	if !state.mini.prefs.Enabled {
		t.Fatal("title-bar toggle did not enable the mini window")
	}
	tt.Frame()
	if err := tt.Click("隐藏桌面小窗"); err != nil {
		t.Fatalf("click title-bar mini toggle off: %v", err)
	}
	if state.mini.prefs.Enabled {
		t.Fatal("title-bar toggle did not disable the mini window")
	}
}

// TestRenderMiniWindow writes the card's PNG beside the page renders when
// RENDER_UI=1, so its layout can be inspected without a desktop.
func TestRenderMiniWindow(t *testing.T) {
	if os.Getenv("RENDER_UI") == "" {
		t.Skip("set RENDER_UI=1 to render the mini window screenshot")
	}
	state, _ := newTester(t)
	state.mini.data = miniData{
		Live: []gateway.LiveCall{{
			Model:     "OpenAI 主号/gpt-5.6-luna",
			Provider:  "OpenAI 主号",
			StartedAt: time.Now().Add(-12 * time.Second),
			Stream:    true,
		}},
		Today: store.UsageSummary{
			Requests: 42, Errors: 2, SuccessRate: 0.95,
			InputTokens: 120000, OutputTokens: 8000, Cost: 1.25,
		},
		Top: []store.UsageRow{
			{Model: "OpenAI 主号/gpt-5.6-luna", Requests: 30, InputTokens: 90000, OutputTokens: 6000},
			{Model: "DeepSeek 主号/deepseek-v4-flash", Requests: 12, InputTokens: 30000, OutputTokens: 2000},
		},
		Loaded: true,
	}
	tt := gui.NewTester(state.miniView, miniWidth, miniHeight)
	tt.Frame()
	out := filepath.Join("..", "build", "ui")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatalf("create output: %v", err)
	}
	file, err := os.Create(filepath.Join(out, "mini.png"))
	if err != nil {
		t.Fatalf("create mini.png: %v", err)
	}
	defer func() { _ = file.Close() }()
	if err := png.Encode(file, tt.Image()); err != nil {
		t.Fatalf("encode mini.png: %v", err)
	}
}
