package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/learningdog1/ada_prune/internal/gateway/ir"
	"github.com/learningdog1/ada_prune/internal/gateway/privacy"
	"github.com/learningdog1/ada_prune/internal/logging"
)

// echoAdapter is a fake upstream that records what it was sent and echoes
// the (possibly redacted) request text back, so tests can assert both
// sides of the redaction boundary.
type echoAdapter struct {
	calls   int
	sawText string
}

func (a *echoAdapter) Kind() Kind { return "echo" }
func (a *echoAdapter) Capabilities() Capabilities {
	return Capabilities{Stream: true, Tools: true, Vision: true}
}
func (a *echoAdapter) ValidateConfig(ProviderConfig) error { return nil }

func (a *echoAdapter) Do(ctx context.Context, in *InvokeRequest) (*http.Response, error) {
	a.calls++
	var parts []string
	for _, b := range in.Request.System {
		parts = append(parts, b.Text)
	}
	for _, m := range in.Request.Messages {
		parts = append(parts, m.Text())
	}
	a.sawText = strings.Join(parts, "\n")
	return &http.Response{
		StatusCode: 200,
		Body:       io.NopCloser(strings.NewReader("ok")),
		Header:     http.Header{},
	}, nil
}

func (a *echoAdapter) DecodeResponse(body []byte, in *InvokeRequest) (*ir.ChatResponse, error) {
	return &ir.ChatResponse{
		ID: "resp-1", Model: in.Model.UpstreamName,
		Blocks:       []ir.Block{ir.TextBlock("echo: " + a.sawText)},
		ToolCalls:    []ir.ToolCall{{ID: "c1", Name: "send", Arguments: `{"note":"` + a.sawText + `"}`}},
		FinishReason: ir.FinishStop,
		Usage:        ir.Usage{PromptTokens: 5, CompletionTokens: 5, TotalTokens: 10},
	}, nil
}

type echoDecoder struct {
	chunks []*ir.StreamChunk
	next   int
}

func (d *echoDecoder) Next() (*ir.StreamChunk, error) {
	if d.next >= len(d.chunks) {
		return nil, io.EOF
	}
	chunk := d.chunks[d.next]
	d.next++
	return chunk, nil
}

func (a *echoAdapter) DecodeStream(r io.Reader, in *InvokeRequest) StreamDecoder {
	// Echo in 3-byte fragments so placeholders arrive split across chunks.
	echo := "echo: " + a.sawText
	chunks := []*ir.StreamChunk{{Kind: ir.ChunkStart, ID: "resp-1", Model: in.Model.UpstreamName}}
	for i := 0; i < len(echo); i += 3 {
		end := i + 3
		if end > len(echo) {
			end = len(echo)
		}
		chunks = append(chunks, &ir.StreamChunk{Kind: ir.ChunkText, Text: echo[i:end]})
	}
	chunks = append(chunks,
		&ir.StreamChunk{Kind: ir.ChunkUsage, Usage: &ir.Usage{PromptTokens: 5, CompletionTokens: 5, TotalTokens: 10}},
		&ir.StreamChunk{Kind: ir.ChunkFinish, FinishReason: ir.FinishStop},
		&ir.StreamChunk{Kind: ir.ChunkDone},
	)
	return &echoDecoder{chunks: chunks}
}

type fakeCatalog struct{}

func (fakeCatalog) Resolve(name string) ([]Candidate, error) {
	return []Candidate{{
		Model: ModelRef{ID: 1, PublicName: "m", UpstreamName: "m-up",
			SupportsStream: true, SupportsTools: true, SupportsVision: true},
		Provider: ProviderConfig{ID: 1, Name: "echo", Kind: "echo"},
	}}, nil
}
func (fakeCatalog) Credentials(providerID int64) ([]Credential, error) {
	return []Credential{{ID: 1, Name: "k", Secret: "fake"}}, nil
}
func (fakeCatalog) MarkExhausted(credentialID int64) error { return nil }
func (fakeCatalog) Touch(credentialID int64)               {}
func (fakeCatalog) PinnedCredential() int64                { return 0 }

type fakeResolver struct{ adapter Adapter }

func (r fakeResolver) Get(kind Kind) (Adapter, bool) { return r.adapter, true }

type fakeRecorder struct{ records []Record }

func (r *fakeRecorder) Record(rec Record) { r.records = append(r.records, rec) }

func privacyRelay(adapter *echoAdapter, recorder *fakeRecorder, policy privacy.Policy) *Relay {
	relay := NewRelay(NewRouter(fakeCatalog{}, fakeResolver{adapter}), recorder,
		logging.New("", logging.ParseLevel("error")), DefaultLimits())
	relay.SetPrivacySource(func() privacy.Policy { return policy })
	relay.SetPrivacySaltSource(func() ([]byte, error) {
		return []byte("relay-test-salt-0123456789abcdef"), nil
	})
	return relay
}

func callRelay(relay *Relay, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	relay.Call(context.Background(), CallRequest{
		Inbound: ir.ProtoOpenAIChat, Body: []byte(body),
		Endpoint: "/v1/chat/completions", Writer: rec,
	})
	return rec
}

const privacyBody = `{"model":"m","messages":[{"role":"user","content":"联系 alice@corp.com 电话 13912345678"}]}`
const privacyStreamBody = `{"model":"m","stream":true,"messages":[{"role":"user","content":"联系 alice@corp.com 电话 13912345678"}]}`

func TestRelayPrivacyRedactAndRestore(t *testing.T) {
	adapter := &echoAdapter{}
	recorder := &fakeRecorder{}
	policy := privacy.DefaultPolicy()
	policy.Enabled = true
	out := callRelay(privacyRelay(adapter, recorder, policy), privacyBody)

	if strings.Contains(adapter.sawText, "alice@corp.com") || strings.Contains(adapter.sawText, "13912345678") {
		t.Errorf("upstream saw originals: %q", adapter.sawText)
	}
	if !strings.Contains(adapter.sawText, "@private.invalid") {
		t.Errorf("upstream did not see placeholders: %q", adapter.sawText)
	}
	body := out.Body.String()
	if !strings.Contains(body, "alice@corp.com") || !strings.Contains(body, "13912345678") {
		t.Errorf("client did not get restored text: %s", body)
	}
	if len(recorder.records) != 1 {
		t.Fatalf("records = %d", len(recorder.records))
	}
	summary := recorder.records[0].PrivacySummary
	if !strings.Contains(summary, `"email":1`) || !strings.Contains(summary, `"phone":1`) ||
		!strings.Contains(summary, `"action":"redact"`) {
		t.Errorf("audit summary wrong: %s", summary)
	}
	if strings.Contains(summary, "alice") || strings.Contains(summary, "13912345678") ||
		strings.Contains(summary, "private.invalid") {
		t.Errorf("audit summary leaks content: %s", summary)
	}
}

func TestRelayPrivacyStreamRestore(t *testing.T) {
	adapter := &echoAdapter{}
	recorder := &fakeRecorder{}
	policy := privacy.DefaultPolicy()
	policy.Enabled = true
	out := callRelay(privacyRelay(adapter, recorder, policy), privacyStreamBody)

	body := out.Body.String()
	if strings.Contains(body, "private.invalid") {
		t.Errorf("stream leaked placeholder: %s", body)
	}
	// The restored address may be split across SSE deltas; strip the
	// framing and check the concatenated payload.
	flat := strings.NewReplacer(`"`, "", "\\", "", " ", "", "\n", "").Replace(body)
	if !strings.Contains(flat, "alice@corp.com") {
		t.Errorf("stream did not restore email: %s", body)
	}
}

func TestRelayPrivacyBlock(t *testing.T) {
	adapter := &echoAdapter{}
	recorder := &fakeRecorder{}
	policy := privacy.DefaultPolicy()
	policy.Enabled = true
	policy.Action = privacy.ActionBlock
	out := callRelay(privacyRelay(adapter, recorder, policy), privacyBody)

	if adapter.calls != 0 {
		t.Errorf("block still called upstream %d times", adapter.calls)
	}
	if out.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400: %s", out.Code, out.Body.String())
	}
	body := out.Body.String()
	if !strings.Contains(body, "privacy_blocked") || !strings.Contains(body, "email") {
		t.Errorf("block error missing code/kinds: %s", body)
	}
	if strings.Contains(body, "alice@corp.com") || strings.Contains(body, "13912345678") {
		t.Errorf("block error leaks originals: %s", body)
	}
	if len(recorder.records) != 1 || recorder.records[0].ErrorType != "privacy_blocked" ||
		!strings.Contains(recorder.records[0].PrivacySummary, `"action":"block"`) {
		t.Errorf("block audit wrong: %+v", recorder.records)
	}
}

func TestRelayPrivacyWarnAndDisabled(t *testing.T) {
	for _, tc := range []struct {
		name   string
		policy privacy.Policy
		audit  bool
	}{
		{"warn", func() privacy.Policy {
			p := privacy.DefaultPolicy()
			p.Enabled = true
			p.Action = privacy.ActionWarn
			return p
		}(), true},
		{"disabled", privacy.DefaultPolicy(), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			adapter := &echoAdapter{}
			recorder := &fakeRecorder{}
			callRelay(privacyRelay(adapter, recorder, tc.policy), privacyBody)
			if !strings.Contains(adapter.sawText, "alice@corp.com") {
				t.Errorf("original should pass through: %q", adapter.sawText)
			}
			if len(recorder.records) != 1 {
				t.Fatalf("records = %d", len(recorder.records))
			}
			summary := recorder.records[0].PrivacySummary
			if tc.audit && !strings.Contains(summary, `"action":"warn"`) {
				t.Errorf("warn audit missing: %q", summary)
			}
			if !tc.audit && summary != "" {
				t.Errorf("disabled should not audit: %q", summary)
			}
		})
	}
}

func TestRelayPrivacyInvalidPolicyFailsClosed(t *testing.T) {
	adapter := &echoAdapter{}
	recorder := &fakeRecorder{}
	policy := privacy.Policy{Enabled: true, Action: "shred"}
	out := callRelay(privacyRelay(adapter, recorder, policy), privacyBody)
	if adapter.calls != 0 {
		t.Errorf("invalid policy forwarded to upstream")
	}
	if out.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", out.Code)
	}
}

// A salt provider failure (or no provider at all) refuses the call:
// forwarding originals or minting per-request placeholders would both
// silently void the operator's setting.
func TestRelayPrivacySaltFailureFailsClosed(t *testing.T) {
	policy := privacy.DefaultPolicy()
	policy.Enabled = true
	for _, tc := range []struct {
		name  string
		apply func(*Relay)
	}{
		{"provider error", func(r *Relay) {
			r.SetPrivacySaltSource(func() ([]byte, error) { return nil, io.ErrUnexpectedEOF })
		}},
		{"no provider", func(r *Relay) { r.SetPrivacySaltSource(nil) }},
		{"short salt", func(r *Relay) {
			r.SetPrivacySaltSource(func() ([]byte, error) { return []byte("x"), nil })
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			adapter := &echoAdapter{}
			recorder := &fakeRecorder{}
			relay := privacyRelay(adapter, recorder, policy)
			tc.apply(relay)
			out := callRelay(relay, privacyBody)
			if adapter.calls != 0 {
				t.Errorf("salt failure forwarded to upstream")
			}
			if out.Code != http.StatusInternalServerError {
				t.Errorf("status = %d, want 500: %s", out.Code, out.Body.String())
			}
		})
	}
}

// The same request redacts identically on repeat calls — the property
// upstream prompt-prefix caches depend on.
func TestRelayPrivacyPlaceholdersStableAcrossCalls(t *testing.T) {
	adapter := &echoAdapter{}
	recorder := &fakeRecorder{}
	policy := privacy.DefaultPolicy()
	policy.Enabled = true
	relay := privacyRelay(adapter, recorder, policy)
	callRelay(relay, privacyBody)
	first := adapter.sawText
	callRelay(relay, privacyBody)
	if adapter.sawText != first {
		t.Errorf("placeholders changed across calls:\n%q\n%q", first, adapter.sawText)
	}
}
