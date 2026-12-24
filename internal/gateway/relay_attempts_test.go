package gateway

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/learningdog1/ada_prune/internal/gateway/ir"
	"github.com/learningdog1/ada_prune/internal/logging"
)

// scriptedAdapter answers per credential from a script: a status code,
// or a transport error when status is 0. It classifies quota the way a
// real adapter would: 402 credit, 429 throttle, 529 throttle.
type scriptedAdapter struct {
	script map[int64]int
	calls  []int64
}

func (a *scriptedAdapter) Kind() Kind { return "scripted" }
func (a *scriptedAdapter) Capabilities() Capabilities {
	return Capabilities{Stream: true, Tools: true, Vision: true}
}
func (a *scriptedAdapter) ValidateConfig(ProviderConfig) error { return nil }

func (a *scriptedAdapter) Do(ctx context.Context, in *InvokeRequest) (*http.Response, error) {
	a.calls = append(a.calls, in.Credential.ID)
	status := a.script[in.Credential.ID]
	if status == 0 {
		status = 200
	}
	if status < 0 {
		return nil, errors.New("dial tcp: connection refused")
	}
	body := "ok"
	if status >= 300 {
		body = `{"error":{"message":"refused"}}`
	}
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     http.Header{},
	}, nil
}

func (a *scriptedAdapter) DecodeResponse(body []byte, in *InvokeRequest) (*ir.ChatResponse, error) {
	return &ir.ChatResponse{
		ID: "resp-1", Model: in.Model.UpstreamName,
		Blocks:       []ir.Block{ir.TextBlock("hello")},
		FinishReason: ir.FinishStop,
		Usage:        ir.Usage{PromptTokens: 5, CompletionTokens: 5, TotalTokens: 10},
	}, nil
}

func (a *scriptedAdapter) DecodeStream(r io.Reader, in *InvokeRequest) StreamDecoder {
	return &echoDecoder{chunks: []*ir.StreamChunk{
		{Kind: ir.ChunkStart, ID: "resp-1", Model: in.Model.UpstreamName},
		{Kind: ir.ChunkText, Text: "hello"},
		{Kind: ir.ChunkUsage, Usage: &ir.Usage{PromptTokens: 5, CompletionTokens: 5, TotalTokens: 10}},
		{Kind: ir.ChunkFinish, FinishReason: ir.FinishStop},
		{Kind: ir.ChunkDone},
	}}
}

func (a *scriptedAdapter) Classify(status int, body []byte) QuotaVerdict {
	switch status {
	case http.StatusPaymentRequired:
		return QuotaVerdict{Kind: QuotaCredit}
	case http.StatusTooManyRequests, 529:
		return QuotaVerdict{Kind: QuotaRateLimit}
	default:
		return QuotaVerdict{Kind: QuotaNone}
	}
}

func (a *scriptedAdapter) RotateOn(kind QuotaKind) bool { return kind == QuotaCredit }

// attemptsRelay wires a relay over one provider with two credentials.
func attemptsRelay(adapter *scriptedAdapter) (*Relay, *Router, *fakeRecorder, *mapCatalog) {
	catalog := &mapCatalog{
		candidates:  []Candidate{member(1, 1, 1, "")},
		credentials: credsFor(1),
	}
	router := NewRouter(catalog, fakeResolver{adapter: adapter})
	recorder := &fakeRecorder{}
	relay := NewRelay(router, recorder, logging.New("", logging.ParseLevel("error")), DefaultLimits())
	return relay, router, recorder, catalog
}

func callAttempts(relay *Relay, session SessionHints) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	relay.Call(context.Background(), CallRequest{
		Inbound:  ir.ProtoOpenAIChat,
		Body:     []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`),
		Endpoint: "/v1/chat/completions", Writer: rec, Session: session,
	})
	return rec
}

// TestAttemptsQuotaRotation: a credit refusal rotates, and the log
// carries both tries with their outcomes, credentials and the rotation
// mark — and no content.
func TestAttemptsQuotaRotation(t *testing.T) {
	adapter := &scriptedAdapter{script: map[int64]int{11: 402, 12: 200}}
	relay, _, recorder, catalog := attemptsRelay(adapter)

	out := callAttempts(relay, SessionHints{})
	if out.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", out.Code, out.Body.String())
	}
	if len(recorder.records) != 1 {
		t.Fatalf("records = %d", len(recorder.records))
	}
	attempts := recorder.records[0].Attempts
	if len(attempts) != 2 {
		t.Fatalf("attempts = %+v, want 2", attempts)
	}
	first, second := attempts[0], attempts[1]
	if first.Seq != 1 || first.CredentialID != 11 || first.Outcome != AttemptQuotaCredit ||
		first.StatusCode != 402 || !first.Rotated {
		t.Fatalf("first attempt = %+v", first)
	}
	if second.Seq != 2 || second.CredentialID != 12 || second.Outcome != AttemptSuccess ||
		second.StatusCode != 200 || second.Rotated {
		t.Fatalf("second attempt = %+v", second)
	}
	if len(catalog.exhausted) != 1 || catalog.exhausted[0] != 11 {
		t.Fatalf("exhausted = %v, want [11]", catalog.exhausted)
	}
}

// TestAttemptsRateLimitCoolsWithoutRetry: a throttle ends the request
// on the first credential (no in-request retry), benches it, and the
// next request lands on the other credential.
func TestAttemptsRateLimitCoolsWithoutRetry(t *testing.T) {
	adapter := &scriptedAdapter{script: map[int64]int{11: 429, 12: 200}}
	relay, router, recorder, _ := attemptsRelay(adapter)

	out := callAttempts(relay, SessionHints{})
	if out.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429: %s", out.Code, out.Body.String())
	}
	if len(adapter.calls) != 1 {
		t.Fatalf("throttled request retried in-request: calls = %v", adapter.calls)
	}
	attempts := recorder.records[0].Attempts
	if len(attempts) != 1 || attempts[0].Outcome != AttemptRateLimited || attempts[0].Rotated {
		t.Fatalf("attempts = %+v", attempts)
	}
	if cooling, _ := router.Cooldowns().Cooling(11); !cooling {
		t.Fatal("throttled credential is not cooling")
	}

	out = callAttempts(relay, SessionHints{})
	if out.Code != http.StatusOK {
		t.Fatalf("second status = %d: %s", out.Code, out.Body.String())
	}
	if adapter.calls[len(adapter.calls)-1] != 12 {
		t.Fatalf("second request calls = %v, want credential 12 last", adapter.calls)
	}
}

// TestAttemptsNetworkErrorNoRetry: a transport failure is one attempt,
// no retry, and only repeated failures bench the credential.
func TestAttemptsNetworkErrorNoRetry(t *testing.T) {
	adapter := &scriptedAdapter{script: map[int64]int{11: -1, 12: 200}}
	relay, router, recorder, _ := attemptsRelay(adapter)

	for i := 0; i < CooldownNetworkThreshold; i++ {
		out := callAttempts(relay, SessionHints{})
		if out.Code != http.StatusBadGateway {
			t.Fatalf("call %d status = %d, want 502", i, out.Code)
		}
	}
	if len(adapter.calls) != CooldownNetworkThreshold {
		t.Fatalf("network failures retried in-request: calls = %v", adapter.calls)
	}
	attempts := recorder.records[0].Attempts
	if len(attempts) != 1 || attempts[0].Outcome != AttemptNetworkError || attempts[0].StatusCode != 0 {
		t.Fatalf("attempts = %+v", attempts)
	}
	if cooling, _ := router.Cooldowns().Cooling(11); !cooling {
		t.Fatal("repeated network failures did not bench the credential")
	}
	out := callAttempts(relay, SessionHints{})
	if out.Code != http.StatusOK || adapter.calls[len(adapter.calls)-1] != 12 {
		t.Fatalf("after benching: status %d calls %v", out.Code, adapter.calls)
	}
}

// TestStickyBindsOnlyOnSuccess: a failed first request leaves no
// binding; a successful one binds, and the next request is a hit even
// after the other credential becomes the routing favourite.
func TestStickyBindsOnlyOnSuccess(t *testing.T) {
	adapter := &scriptedAdapter{script: map[int64]int{11: 429, 12: 200}}
	relay, router, recorder, catalog := attemptsRelay(adapter)
	hints := SessionHints{SessionID: "sess-1", ClientKeyID: 3}

	out := callAttempts(relay, hints)
	if out.Code != http.StatusTooManyRequests {
		t.Fatalf("first status = %d", out.Code)
	}
	if router.AffinityBindings() != 0 {
		t.Fatal("failed request bound the session")
	}

	// Credential 11 is cooling, so this succeeds on 12 and binds there.
	out = callAttempts(relay, hints)
	if out.Code != http.StatusOK {
		t.Fatalf("second status = %d: %s", out.Code, out.Body.String())
	}
	if router.AffinityBindings() != 1 {
		t.Fatalf("bindings = %d, want 1", router.AffinityBindings())
	}

	// Even with 11 back and pinned first, the session stays on 12.
	router.Cooldowns().Clear(11)
	catalog.pinned = 11
	out = callAttempts(relay, hints)
	if out.Code != http.StatusOK {
		t.Fatalf("third status = %d", out.Code)
	}
	if adapter.calls[len(adapter.calls)-1] != 12 {
		t.Fatalf("sticky hit used calls %v, want credential 12 last", adapter.calls)
	}
	attempts := recorder.records[len(recorder.records)-1].Attempts
	if len(attempts) != 1 || attempts[0].Sticky != StickyHit {
		t.Fatalf("hit attempt = %+v", attempts)
	}
}

// TestSuccessClearsCooldownStrikes: after a credential recovers and
// serves, its next throttle starts from the base cooldown again.
func TestSuccessClearsCooldownStrikes(t *testing.T) {
	adapter := &scriptedAdapter{script: map[int64]int{11: 429, 12: 200}}
	relay, router, _, _ := attemptsRelay(adapter)

	callAttempts(relay, SessionHints{}) // 11 throttled, cooling 30s
	router.Cooldowns().Clear(11)        // simulate the cooldown ending
	adapter.script[11] = 200
	if out := callAttempts(relay, SessionHints{}); out.Code != http.StatusOK {
		t.Fatalf("recovery status = %d", out.Code)
	}
	adapter.script[11] = 429
	callAttempts(relay, SessionHints{})
	cooling, until := router.Cooldowns().Cooling(11)
	if !cooling {
		t.Fatal("credential not cooling after second throttle")
	}
	if remaining := until - router.now().UnixMilli(); remaining > CooldownBase.Milliseconds() {
		t.Fatalf("cooldown remaining %dms exceeds base; strikes were not cleared", remaining)
	}
}
