package ui

import (
	"testing"
	"time"
)

// TestUsageTokenStats pins the token module: the summary leads with the
// instrument strip (mono numerals, hairline separators), the daily trend
// stacks input under output, and the table adds the input+output total column
// with the window's totals in its footer.
func TestUsageTokenStats(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)

	state.page = "/usage"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()

	for _, want := range []string{
		"请求", "输入 TOKEN", "输出 TOKEN", "缓存 TOKEN", "合计 TOKEN", "费用 · USD",
		"Token 趋势", "近 30 天", "合计 9,930 token",
	} {
		if !tt.HasText(want) {
			t.Fatalf("usage page is missing %q; texts: %v", want, tt.Texts())
		}
	}

	// The strip shows compact values with the exact token counts as hints, so
	// a client key with a token quota can be compared without mental arithmetic.
	for _, want := range []string{"8,700", "1,230", "4.8K", "9,930", "平均 1,655 token / 次", "占输入 55%"} {
		if !tt.HasText(want) {
			t.Fatalf("token summary is missing %q; texts: %v", want, tt.Texts())
		}
	}

	// The default window is 30 days, and the range select carries the label.
	if state.usageRange != "30d" {
		t.Fatalf("default range = %q, want 30d", state.usageRange)
	}

	// Picking another range re-fetches: the trend caption follows the window.
	state.usageRange = "7d"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()
	if !tt.HasText("近 7 天 · 每日输入与输出堆叠") {
		t.Fatalf("the trend caption should follow the range; texts: %v", tt.Texts())
	}
}

// TestUsageTableTotalColumn pins the table's 合计 column: it shows each row's
// input+output tokens, distinct from either side alone.
func TestUsageTableTotalColumn(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)

	// A second model with a small, exact total so the row is unambiguous.
	if err := state.app.Store.RecordUsage(time.Now().UnixMilli(), 0, "gpt-5.6-luna", 0, 300, 200, 0, 0.001); err != nil {
		t.Fatalf("seed second model usage: %v", err)
	}

	state.page = "/usage"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()
	if err := tt.Click("按模型"); err != nil {
		t.Fatalf("group by model: %v", err)
	}
	tt.Frame()
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()

	if !tt.HasText("500") {
		t.Fatalf("the 合计 column should show the row's input+output; texts: %v", tt.Texts())
	}
	rows := state.usage.Rows
	for _, row := range rows {
		if row.Model == "gpt-5.6-luna" && row.InputTokens+row.OutputTokens != 500 {
			t.Fatalf("row tokens = %d+%d, want 500 total", row.InputTokens, row.OutputTokens)
		}
	}
}

// TestUsageRangeWindow checks that the range selector actually bounds the
// numbers and the trend: usage older than the window is hidden until 全部.
func TestUsageRangeWindow(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)

	old := time.Now().AddDate(0, 0, -40)
	if err := state.app.Store.RecordUsage(old.UnixMilli(), 0, "old-model", 0, 100, 50, 0, 0.01); err != nil {
		t.Fatalf("seed old usage: %v", err)
	}

	state.page = "/usage"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()
	if got := state.usage.Summary.InputTokens; got != 8700 {
		t.Fatalf("30-day input tokens = %d, want the seeded 8700 without the old row", got)
	}
	if tt.HasText(old.Format("2006-01-02")) {
		t.Fatalf("the 40-day-old row should be outside the 30-day window; texts: %v", tt.Texts())
	}

	// The range select's option "全部" is rendered open-only, so the test
	// drives the state the way the select's Changed() would.
	state.usageRange = "all"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()
	if state.usageRange != "all" {
		t.Fatalf("range = %q, want all", state.usageRange)
	}
	if got := state.usage.Summary.InputTokens; got != 8800 {
		t.Fatalf("all-time input tokens = %d, want 8800 with the old row", got)
	}
	if !tt.HasText(old.Format("2006-01-02")) {
		t.Fatalf("the old day should show under 全部; texts: %v", tt.Texts())
	}
}

// TestUsageDayModelBreakdown pins the 每日模型 grouping: one row per
// (day, model) with both label columns, so a day's consumption is
// attributable per model instead of only in aggregate.
func TestUsageDayModelBreakdown(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)

	// A second model today and the same model yesterday: three rows total
	// for these two models across the two days (plus the seeded demo rows).
	today := time.Now()
	yesterday := today.AddDate(0, 0, -1)
	for _, seed := range []struct {
		ts    time.Time
		model string
	}{
		{today, "daily-model-a"},
		{today, "daily-model-b"},
		{yesterday, "daily-model-a"},
	} {
		if err := state.app.Store.RecordUsage(seed.ts.UnixMilli(), 0, seed.model, 0, 111, 22, 0, 0.001); err != nil {
			t.Fatalf("seed %s: %v", seed.model, err)
		}
	}

	state.page = "/usage"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()
	if err := tt.Click("每日模型"); err != nil {
		t.Fatalf("group by dayModel: %v", err)
	}
	tt.Frame()
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()

	if state.usageGroup != "dayModel" {
		t.Fatalf("group = %q, want dayModel", state.usageGroup)
	}
	for _, want := range []string{
		"每日模型", "日期", "模型",
		"daily-model-a", "daily-model-b",
		today.Format("2006-01-02"), yesterday.Format("2006-01-02"),
	} {
		if !tt.HasText(want) {
			t.Fatalf("dayModel table is missing %q; texts: %v", want, tt.Texts())
		}
	}
	// Rows carry both dimensions and stay newest-day first.
	var seeded []int
	for i, row := range state.usage.Rows {
		if row.Day == "" || row.Model == "" {
			t.Fatalf("row %d lacks a dimension: %+v", i, row)
		}
		if row.Model == "daily-model-a" || row.Model == "daily-model-b" {
			seeded = append(seeded, i)
		}
	}
	if len(seeded) != 3 {
		t.Fatalf("seeded dayModel rows = %d, want 3; rows: %+v", len(seeded), state.usage.Rows)
	}
	if state.usage.Rows[seeded[2]].Day != yesterday.Format("2006-01-02") {
		t.Fatalf("oldest seeded row should be yesterday's: %+v", state.usage.Rows[seeded[2]])
	}
}

// TestUsageDayModelFitsMinimumWidth pins the 720px minimum window: the
// dayModel table's fee column (rows and totals strip) must stay inside the
// window instead of being clipped by the fixed columns.
func TestUsageDayModelFitsMinimumWidth(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)
	tt.SetSize(720, 640)
	state.page = "/usage"
	state.usageGroup = "dayModel"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()

	fees := 0
	for _, text := range tt.Texts() {
		if len(text) == 0 || text[0] != '$' {
			continue
		}
		fees++
		rect, ok := tt.Find(text)
		if !ok {
			continue
		}
		if rect.X+rect.W > 720 {
			t.Fatalf("fee %q ends at %.0fpx, past the 720 minimum width", text, rect.X+rect.W)
		}
	}
	if fees == 0 {
		t.Fatalf("no fee values rendered at 720; texts: %v", tt.Texts())
	}
	if rect, ok := tt.Find("费用"); ok && rect.X+rect.W > 720 {
		t.Fatalf("the 费用 header ends at %.0fpx, past the 720 minimum width", rect.X+rect.W)
	}
}
