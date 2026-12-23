package ui

import "testing"

// TestLogsShowTokensPerSecond pins the per-request generation speed: the
// log table carries a tok/s column computed from output tokens over the
// post-first-token window.
func TestLogsShowTokensPerSecond(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)

	state.page = "/logs"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()

	// The newest seeded request: 180 output tokens, 1200ms duration,
	// 300ms TTFT, streamed -> 179 / 0.9s = 199 tok/s.
	for _, want := range []string{"tok/s", "199"} {
		if !tt.HasText(want) {
			t.Fatalf("logs page is missing %q; texts: %v", want, tt.Texts())
		}
	}
	if len(state.logs.Rows) == 0 || state.logs.Rows[0].TokensPerSecond <= 0 {
		t.Fatalf("first log row has no derived speed: %+v", state.logs.Rows)
	}
}

// TestFmtTokensPerSecond pins the speed formatting, including the K
// abbreviation for batched-flush outliers.
func TestFmtTokensPerSecond(t *testing.T) {
	for v, want := range map[float64]string{
		0: "-", 4.25: "4.2", 78.07: "78", 999.4: "999", 25000: "25.0K",
	} {
		if got := fmtTokensPerSecond(v); got != want {
			t.Errorf("fmtTokensPerSecond(%v) = %q, want %q", v, got, want)
		}
	}
}
