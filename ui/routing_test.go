package ui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/learningdog1/ada_prune/internal/admin"
	"github.com/learningdog1/ada_prune/internal/store"
)

// TestLogDrawerShowsAttemptsNarrow: the request detail at 720 wide
// lists each upstream attempt with its verdict, rotation and sticky
// marks.
func TestLogDrawerShowsAttemptsNarrow(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh dashboard: %v", err)
	}
	providerID := state.providers[0].ID
	if err := state.app.Store.InsertRequest(store.RequestRecord{
		TS: time.Now().UnixMilli(), Endpoint: "/v1/chat/completions",
		InboundProtocol: "openai_chat", ProviderID: &providerID,
		ProviderKind: "openai_compatible", Model: "OpenAI 主号/deepseek/deepseek-v4-flash",
		StatusCode: 200, DurationMs: 900, InputTokens: 10, OutputTokens: 5,
		FinishReason: "stop",
		Attempts: []store.RequestAttempt{
			{Seq: 1, ProviderID: providerID, ProviderName: "OpenAI 主号",
				Model: "OpenAI 主号/deepseek/deepseek-v4-flash", CredentialID: 1,
				Outcome: "quota_credit", ErrorType: "credit", StatusCode: 402,
				DurationMs: 120, Rotated: true},
			{Seq: 2, ProviderID: providerID, ProviderName: "OpenAI 主号",
				Model: "OpenAI 主号/deepseek/deepseek-v4-flash", CredentialID: 2,
				Outcome: "success", StatusCode: 200, DurationMs: 780, Sticky: "reselected"},
		},
	}); err != nil {
		t.Fatalf("seed request with attempts: %v", err)
	}

	tt.SetSize(720, 900)
	state.page = "/logs"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh logs: %v", err)
	}
	state.logSel = 0 // newest first: the seeded attempt row
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	for _, want := range []string{"上游尝试 · 2", "信用耗尽", "额度轮转", "粘性重选", "凭据 #2"} {
		if !tt.HasText(want) {
			t.Fatalf("log drawer missing %q; texts: %v", want, tt.Texts())
		}
	}
}

// TestCredentialsShowCooldownNarrow: a cooling credential reads as
// cooling in the KPI strip, its pill and its detail, at 720 wide.
func TestCredentialsShowCooldownNarrow(t *testing.T) {
	state, tt := newTester(t)
	seedDemoData(t, state)
	if len(state.credentials) == 0 {
		// seedDemoData fills providers; credentials load per page.
		state.page = "/credentials"
		if err := state.refresh(); err != nil {
			t.Fatalf("refresh credentials: %v", err)
		}
	}
	if len(state.credentials) == 0 {
		t.Fatal("seed produced no credentials")
	}
	state.app.Router.StrikeRateLimit(state.credentials[0].ID)

	tt.SetSize(720, 900)
	state.page = "/credentials"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh credentials: %v", err)
	}
	state.credSel = 0
	tt.Frame()
	joined := strings.Join(tt.Texts(), " ")
	for _, want := range []string{"冷却中", "冷却 3", "剩余"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("credentials page missing %q; texts: %v", want, tt.Texts())
		}
	}
}

// TestRouteCardWeightedAndForm: the card reads effective weights, and
// the edit form carries the strategy and member weights, refusing an
// invalid weight instead of saving it.
func TestRouteCardWeightedAndForm(t *testing.T) {
	state, tt := newTester(t)
	ctx := context.Background()
	weight := 2
	provider, err := state.app.Admin.CreateProvider(ctx, admin.ProviderInput{
		Name: "Weighted Provider", Kind: "openai_compatible",
		BaseURL: "https://api.example.com", Weight: &weight,
		AdapterConfig: map[string]any{"protocol": protocolOpenAIChat},
	})
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}
	if _, err := state.app.Admin.CreateCredential(ctx, admin.CredentialInput{
		ProviderID: provider.ID, Name: "main", Secret: "sk-test-weighted",
	}); err != nil {
		t.Fatalf("create credential: %v", err)
	}
	model, err := state.app.Admin.CreateModel(ctx, admin.ModelInput{
		ProviderID: provider.ID, DisplayName: "Weighted Model",
		UpstreamName: "weighted-model", UpstreamProtocol: protocolOpenAIChat,
	})
	if err != nil {
		t.Fatalf("create model: %v", err)
	}
	other := createRouteTestModel(t, state, "Other Provider", "other-model")
	if _, err := state.app.Admin.CreateRouteModel(ctx, admin.RouteModelInput{
		Name: "weighted-ui", Strategy: store.StrategyWeighted,
		Members: []admin.RouteMemberInput{
			{ModelID: model.ID, Priority: 2, Weight: 3},
			{ModelID: other.ID, Priority: 1, Weight: 1},
		},
	}); err != nil {
		t.Fatalf("create route model: %v", err)
	}

	state.page = "/route-models"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh routes: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"加权轮询", "W3×2", "W1"} {
		if !tt.HasText(want) {
			t.Fatalf("route card missing %q; texts: %v", want, tt.Texts())
		}
	}

	state.openEditRoute(0)
	if state.routeFormStrategy != store.StrategyWeighted {
		t.Fatalf("form strategy = %q, want weighted", state.routeFormStrategy)
	}
	draft := state.routeFormMembers[model.ID]
	if draft == nil || draft.WeightText != "3" {
		t.Fatalf("form weight text = %+v, want 3", draft)
	}
	tt.Frame()
	if !tt.HasText("按成员权重平滑轮询（确定性交错，不是随机）；有效权重 = 成员权重 × 供应商权重。不可用成员不参与本轮。") {
		t.Fatalf("weighted hint missing; texts: %v", tt.Texts())
	}
	draft.WeightText = "0"
	state.saveRouteForm()
	if state.routeFormError == "" {
		t.Fatal("invalid member weight saved without an error")
	}
}

// TestSettingsRoutingSection: the 路由 section renders the affinity
// switch and TTL at narrow width.
func TestSettingsRoutingSection(t *testing.T) {
	state, tt := newTester(t)
	tt.SetSize(720, 900)
	state.page = "/settings"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh settings: %v", err)
	}
	state.settingsSection = "路由"
	tt.Frame()
	for _, want := range []string{"会话粘性", "粘性 TTL（分钟）"} {
		if !tt.HasText(want) {
			t.Fatalf("settings routing section missing %q; texts: %v", want, tt.Texts())
		}
	}
	if !state.sessionAffinity || state.sessionTTLText != "60" {
		t.Fatalf("routing form = %v/%q, want on/60", state.sessionAffinity, state.sessionTTLText)
	}
}
