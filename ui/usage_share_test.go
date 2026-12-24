package ui

import (
	"fmt"
	"math"
	"testing"

	"github.com/learningdog1/ada_prune/internal/store"
)

// TestUsageSharesTop8PlusOther: ten models rank by tokens, the tail merges
// into 其他 with the same share口径, and the shares sum to 1.
func TestUsageSharesTop8PlusOther(t *testing.T) {
	rows := make([]store.UsageRow, 0, 10)
	for i := 1; i <= 10; i++ {
		rows = append(rows, store.UsageRow{
			Model:        fmt.Sprintf("m%d", i),
			Requests:     int64(i),
			InputTokens:  int64(i * 100),
			OutputTokens: int64(i * 10),
			Cost:         float64(i) / 100,
		})
	}
	shares := usageShares(rows, func(r store.UsageRow) string { return r.Model }, usageShareTopN)
	if len(shares) != 9 {
		t.Fatalf("shares = %d slices, want Top 8 + 其他", len(shares))
	}
	if shares[0].Label != "m10" || shares[7].Label != "m3" {
		t.Fatalf("ranking = %s..%s, want m10..m3", shares[0].Label, shares[7].Label)
	}
	other := shares[8]
	if other.Label != "其他" || !other.Other {
		t.Fatalf("tail = %+v, want merged 其他", other)
	}
	// m1+m2: tokens 110+220, requests 1+2, cost 0.01+0.02.
	if other.Tokens != 330 || other.Requests != 3 || math.Abs(other.Cost-0.03) > 1e-9 {
		t.Fatalf("其他 = %+v, want 330 tokens / 3 requests / $0.03", other)
	}
	sum := 0.0
	for _, share := range shares {
		sum += share.Share
	}
	if math.Abs(sum-1) > 1e-9 {
		t.Fatalf("shares sum to %f, want 1", sum)
	}
	// Total tokens: 110*(1+...+10) = 6050; m10 holds 1100 of them.
	if want := 1100.0 / 6050.0; math.Abs(shares[0].Share-want) > 1e-9 {
		t.Fatalf("m10 share = %f, want %f", shares[0].Share, want)
	}
}

// TestUsageSharesSingleAndEmpty: one model takes the whole bar at 100%,
// and a window with no tokens yields no slices for the empty state.
func TestUsageSharesSingleAndEmpty(t *testing.T) {
	one := usageShares([]store.UsageRow{
		{Model: "only", Requests: 3, InputTokens: 70, OutputTokens: 30},
		{Model: "zero", Requests: 5}, // requests but no tokens: no slice
	}, func(r store.UsageRow) string { return r.Model }, usageShareTopN)
	if len(one) != 1 || one[0].Share != 1 || formatShare(one[0].Share) != "100%" {
		t.Fatalf("single = %+v, want one 100%% slice", one)
	}
	if got := usageShares(nil, func(r store.UsageRow) string { return r.Model }, usageShareTopN); got != nil {
		t.Fatalf("empty window = %+v, want nil", got)
	}
	if got := usageShares([]store.UsageRow{{Model: "z", Requests: 2}},
		func(r store.UsageRow) string { return r.Model }, usageShareTopN); got != nil {
		t.Fatalf("zero-token window = %+v, want nil", got)
	}
	if formatShare(0.004) != "0.4%" || formatShare(0.626) != "63%" {
		t.Fatalf("formatShare: 0.004=%q 0.626=%q", formatShare(0.004), formatShare(0.626))
	}
}

// TestUsageShareCardsAndTrendMetrics renders the statistics page over the
// seeded app: both share cards name their single slice at 100%, and the
// trend card's title and footer follow the metric switch without a refetch.
func TestUsageShareCardsAndTrendMetrics(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)
	state.page = "/usage"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()
	for _, want := range []string{
		"模型用量占比", "供应商用量占比", "OpenAI 主号", "100%",
		"Token 趋势", "合计 9,930 token",
	} {
		if !tt.HasText(want) {
			t.Fatalf("usage page missing %q; texts: %v", want, tt.Texts())
		}
	}
	if len(state.usageByModel.Rows) != 1 || len(state.usageByProvider.Rows) != 1 {
		t.Fatalf("share data: byModel=%d byProvider=%d rows, want 1 each",
			len(state.usageByModel.Rows), len(state.usageByProvider.Rows))
	}
	if name := state.usageByProvider.Rows[0].ProviderName; name != "OpenAI 主号" {
		t.Fatalf("provider name resolved to %q, want OpenAI 主号", name)
	}

	// Metric switch re-renders from the same daily rows: title, caption and
	// footer totals follow, no reload involved.
	state.usageTrendMetric = "requests"
	tt.Frame()
	for _, want := range []string{"请求趋势", "近 30 天 · 每日请求数", "合计 6 次"} {
		if !tt.HasText(want) {
			t.Fatalf("requests trend missing %q; texts: %v", want, tt.Texts())
		}
	}
	state.usageTrendMetric = "cost"
	tt.Frame()
	for _, want := range []string{"费用趋势", "近 30 天 · 每日费用（USD）", "合计 $0.04"} {
		if !tt.HasText(want) {
			t.Fatalf("cost trend missing %q; texts: %v", want, tt.Texts())
		}
	}
	state.usageTrendMetric = "token"
	tt.Frame()
	if !tt.HasText("Token 趋势") || !tt.HasText("合计 9,930 token") {
		t.Fatalf("token trend did not come back; texts: %v", tt.Texts())
	}
}

// TestUsageShareCardsEmptyAndNarrow: with no usage at all both cards show
// their empty state, and at the 720 minimum width the stacked cards keep
// their titles and empty text.
func TestUsageShareCardsEmptyAndNarrow(t *testing.T) {
	state, tt := newTester(t)
	state.page = "/usage"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()
	for _, want := range []string{
		"模型用量占比", "供应商用量占比",
		"这个区间没有模型用量", "这个区间没有供应商用量",
	} {
		if !tt.HasText(want) {
			t.Fatalf("empty usage page missing %q; texts: %v", want, tt.Texts())
		}
	}

	seedDemoData(t, state)
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh seeded: %v", err)
	}
	tt.SetSize(720, 900)
	tt.Frame()
	for _, want := range []string{"模型用量占比", "供应商用量占比", "100%", "Token 趋势"} {
		if !tt.HasText(want) {
			t.Fatalf("720-wide usage page missing %q; texts: %v", want, tt.Texts())
		}
	}
}
