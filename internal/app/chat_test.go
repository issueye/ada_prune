package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/issueye/ada_prune/internal/admin"
)

func TestChatSSECollectsTextUsageAndFinish(t *testing.T) {
	var deltas []string
	stream := &chatSSE{onDelta: func(text string) { deltas = append(deltas, text) }}

	// The first frame is split mid-event on purpose: the writer receives
	// whatever the relay's encoder writes, not event-aligned chunks.
	first := `data: {"choices":[{"delta":{"role":"assistant"},"finish_reason":null}]}` + "\n\n" +
		`data: {"choices":[{"delta":{"content":"你"},"finish_reason":null}]}` + "\n\n"
	second := `data: {"choices":[{"delta":{"content":"好"},"finish_reason":"stop"}]}` + "\n\n" +
		`data: {"choices":[],"usage":{"prompt_tokens":12,"completion_tokens":2,` +
		`"total_tokens":14,"prompt_tokens_details":{"cached_tokens":3}}}` + "\n\n" +
		"data: [DONE]\n\n"
	stream.push([]byte(first + second[:25]))
	stream.push([]byte(second[25:]))
	stream.finishStream()

	if got := stream.text.String(); got != "你好" {
		t.Fatalf("text = %q, want 你好", got)
	}
	if len(deltas) != 2 || deltas[0] != "你" || deltas[1] != "好" {
		t.Fatalf("deltas = %v, want [你 好]", deltas)
	}
	if stream.finishReason != "stop" {
		t.Fatalf("finish = %q, want stop", stream.finishReason)
	}
	if stream.promptTokens != 12 || stream.completionTokens != 2 || stream.cachedTokens != 3 {
		t.Fatalf("usage = %d/%d/%d, want 12/2/3",
			stream.promptTokens, stream.completionTokens, stream.cachedTokens)
	}
}

func TestChatSSEReportsInBandError(t *testing.T) {
	stream := &chatSSE{}
	stream.push([]byte(`event: error` + "\r\n" +
		`data: {"error":{"message":"upstream exploded","type":"upstream_error"}}` + "\r\n\r\n"))
	stream.finishStream()

	if stream.errMessage != "upstream exploded" || stream.errType != "upstream_error" {
		t.Fatalf("error = %q/%q, want upstream exploded/upstream_error", stream.errType, stream.errMessage)
	}
}

func TestChatSSEAcceptsCRLFBetweenEvents(t *testing.T) {
	stream := &chatSSE{}
	stream.push([]byte(`data: {"choices":[{"delta":{"content":"a"},"finish_reason":null}]}` + "\r\n\r\n" +
		`data: {"choices":[{"delta":{"content":"b"},"finish_reason":"stop"}]}` + "\r\n\r\n"))
	stream.finishStream()

	if stream.text.String() != "ab" || stream.finishReason != "stop" {
		t.Fatalf("text/finish = %q/%q, want ab/stop", stream.text.String(), stream.finishReason)
	}
}

func TestChatSSEConsumesTrailingEventWithoutBlankLine(t *testing.T) {
	stream := &chatSSE{}
	stream.push([]byte(`data: {"choices":[{"delta":{"content":"tail"},"finish_reason":"length"}]}`))
	stream.finishStream()

	if stream.text.String() != "tail" || stream.finishReason != "length" {
		t.Fatalf("text/finish = %q/%q, want tail/length", stream.text.String(), stream.finishReason)
	}
}

func TestDecodeChatReply(t *testing.T) {
	body := []byte(`{"choices":[{"message":{"role":"assistant","content":"hello"},` +
		`"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":4,` +
		`"prompt_tokens_details":{"cached_tokens":2}}}`)
	reply, err := decodeChatReply(body)
	if err != nil {
		t.Fatalf("decodeChatReply: %v", err)
	}
	if reply.Text != "hello" || reply.FinishReason != "stop" {
		t.Fatalf("reply = %+v, want hello/stop", reply)
	}
	if reply.PromptTokens != 10 || reply.CompletionTokens != 4 || reply.CachedTokens != 2 {
		t.Fatalf("usage = %d/%d/%d, want 10/4/2", reply.PromptTokens, reply.CompletionTokens, reply.CachedTokens)
	}

	parts := []byte(`{"choices":[{"message":{"content":[{"type":"text","text":"a"},` +
		`{"type":"text","text":"b"}]},"finish_reason":"stop"}]}`)
	reply, err = decodeChatReply(parts)
	if err != nil || reply.Text != "ab" {
		t.Fatalf("parts reply = %+v, %v, want ab", reply, err)
	}
}

// TestTestChatRunsThroughRelay proves the desktop path is a real data-plane
// call: a local upstream is routed to by public model id, streams through the
// relay and comes back with text and usage.
func TestTestChatRunsThroughRelay(t *testing.T) {
	var gotAuth, gotBody string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w,
			`data: {"id":"c1","choices":[{"index":0,"delta":{"role":"assistant"},"finish_reason":null}]}`+"\n\n"+
				`data: {"id":"c1","choices":[{"index":0,"delta":{"content":"ok"},"finish_reason":null}]}`+"\n\n"+
				`data: {"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`+"\n\n"+
				`data: {"id":"c1","choices":[],"usage":{"prompt_tokens":2,"completion_tokens":1,`+
				`"total_tokens":3,"prompt_tokens_details":{"cached_tokens":0}}}`+"\n\n"+
				"data: [DONE]\n\n")
	}))
	defer upstream.Close()

	a, err := New(Options{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	defer a.Close()

	ctx := context.Background()
	allowPrivate := true
	prov, err := a.Admin.CreateProvider(ctx, admin.ProviderInput{
		Name: "mock", Kind: "openai_compatible", BaseURL: upstream.URL,
		AllowPrivateUpstream: &allowPrivate,
		AdapterConfig:        map[string]any{"protocol": "openai_chat"},
	})
	if err != nil {
		t.Fatalf("CreateProvider: %v", err)
	}
	if _, err := a.Admin.CreateCredential(ctx, admin.CredentialInput{
		ProviderID: prov.ID, Name: "key", Secret: "sk-test-0123456789",
	}); err != nil {
		t.Fatalf("CreateCredential: %v", err)
	}
	stream := true
	model, err := a.Admin.CreateModel(ctx, admin.ModelInput{
		ProviderID: prov.ID, DisplayName: "Mock", UpstreamName: "mock-1",
		UpstreamProtocol: "openai_chat", SupportsStream: &stream,
	})
	if err != nil {
		t.Fatalf("CreateModel: %v", err)
	}

	var deltas []string
	temp, maxTokens := 0.3, 512
	result, err := a.TestChat(ctx, model.PublicName,
		[]ChatMessage{{Role: "user", Content: "hello"}}, true,
		ChatParams{Temperature: &temp, MaxTokens: &maxTokens},
		func(text string) { deltas = append(deltas, text) })
	if err != nil {
		t.Fatalf("TestChat: %v", err)
	}
	if result.Text != "ok" || result.FinishReason != "stop" {
		t.Fatalf("result = %+v, want ok/stop", result)
	}
	if result.PromptTokens != 2 || result.CompletionTokens != 1 {
		t.Fatalf("usage = %d/%d, want 2/1", result.PromptTokens, result.CompletionTokens)
	}
	if len(deltas) != 1 || deltas[0] != "ok" {
		t.Fatalf("deltas = %v, want [ok]", deltas)
	}
	if gotAuth != "Bearer sk-test-0123456789" {
		t.Fatalf("upstream authorization = %q", gotAuth)
	}
	if !strings.Contains(gotBody, `"model":"mock-1"`) || !strings.Contains(gotBody, `"stream":true`) {
		t.Fatalf("upstream body = %s", gotBody)
	}
	// The sampling chips travel as ordinary request fields; an unset one is
	// omitted rather than sent as zero.
	if !strings.Contains(gotBody, `"temperature":0.3`) || !strings.Contains(gotBody, `"max_tokens":512`) {
		t.Fatalf("upstream body = %s, want the temperature and max_tokens", gotBody)
	}
}

func TestChatFailureKeepsStatusAndMessage(t *testing.T) {
	body := []byte(`{"error":{"message":"upstream stream ended without a completion signal","type":"upstream_error"}}`)
	err := chatFailure(http.StatusBadGateway, body)
	var chatErr *ChatError
	if !errors.As(err, &chatErr) {
		t.Fatalf("error = %T, want *ChatError", err)
	}
	if chatErr.Status != http.StatusBadGateway || chatErr.Type != "upstream_error" ||
		!strings.Contains(chatErr.Message, "without a completion signal") {
		t.Fatalf("chat error = %+v", chatErr)
	}
	if got := statusForType(chatErr.Type); got != http.StatusBadGateway {
		t.Fatalf("statusForType(upstream_error) = %d, want 502", got)
	}
}

// TestChatSSESignalsFirstThinkingChunkOnly pins the TTFT signal: the first
// thinking chunk sends one empty delta, later thinking chunks send nothing
// (they would queue empty UI updates), and text still streams after them.
func TestChatSSESignalsFirstThinkingChunkOnly(t *testing.T) {
	var deltas []string
	stream := &chatSSE{onDelta: func(text string) { deltas = append(deltas, text) }}
	for _, frame := range []string{
		`data: {"choices":[{"delta":{"reasoning_content":"想"},"finish_reason":null}]}`,
		`data: {"choices":[{"delta":{"reasoning_content":"一想"},"finish_reason":null}]}`,
		`data: {"choices":[{"delta":{"reasoning":"再想"},"finish_reason":null}]}`,
		`data: {"choices":[{"delta":{"content":"答案"},"finish_reason":"stop"}]}`,
	} {
		stream.push([]byte(frame + "\n\n"))
	}
	stream.finishStream()
	if len(deltas) != 2 || deltas[0] != "" || deltas[1] != "答案" {
		t.Fatalf("deltas = %q, want one empty TTFT signal then the text", deltas)
	}
}
