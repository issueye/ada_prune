package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/learningdog1/ada_prune/internal/gateway"
	"github.com/learningdog1/ada_prune/internal/gateway/ir"
)

// ChatMessage is one turn of the desktop's test conversation.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatResult is one completed test turn: the answer text plus the accounting
// the request log shows for a data-plane call.
type ChatResult struct {
	Text             string
	PromptTokens     int
	CompletionTokens int
	CachedTokens     int
	FinishReason     string
	Duration         time.Duration
}

// ChatError is a failure the gateway rendered for a test turn. The desktop
// shows the status and type beside the message; Error() is the readable text.
type ChatError struct {
	Status  int
	Type    string
	Message string
}

// Error implements error.
func (e *ChatError) Error() string { return e.Message }

// ChatParams are the per-turn sampling settings the test bench sends. A nil
// field is omitted from the request, so the upstream keeps its own default for
// it; the desktop's chips only send what the operator chose.
type ChatParams struct {
	Temperature *float64
	MaxTokens   *int
}

// TestChat sends one conversation turn through the same relay the data plane
// uses. The desktop has no client key, so it enters the relay directly with an
// in-memory response writer instead of calling the HTTP endpoint: routing,
// capability checks, credential rotation, request logging and usage accounting
// all stay identical to a real client call.
//
// onDelta, when set, receives streamed text as it arrives on the calling
// goroutine. stream false buffers the answer and returns it in one piece.
func (a *App) TestChat(ctx context.Context, model string, turns []ChatMessage, stream bool,
	params ChatParams, onDelta func(string)) (ChatResult, error) {
	started := time.Now()
	if a.Relay == nil {
		return ChatResult{}, fmt.Errorf("chat test: the relay is not wired")
	}
	if strings.TrimSpace(model) == "" {
		return ChatResult{}, &ChatError{Status: http.StatusBadRequest, Type: "invalid_request_error",
			Message: "model is required"}
	}
	if len(turns) == 0 {
		return ChatResult{}, &ChatError{Status: http.StatusBadRequest, Type: "invalid_request_error",
			Message: "messages are required"}
	}

	body, err := json.Marshal(struct {
		Model       string        `json:"model"`
		Messages    []ChatMessage `json:"messages"`
		Stream      bool          `json:"stream"`
		Temperature *float64      `json:"temperature,omitempty"`
		MaxTokens   *int          `json:"max_tokens,omitempty"`
	}{
		Model:       model,
		Messages:    turns,
		Stream:      stream,
		Temperature: params.Temperature,
		MaxTokens:   params.MaxTokens,
	})
	if err != nil {
		return ChatResult{}, fmt.Errorf("chat test: encode request: %w", err)
	}
	// The data plane caps request bodies; the in-process path must too, or a
	// pasted conversation could reach an adapter with no bound at all.
	if limit := a.Cfg.Get().MaxBodyMB << 20; limit > 0 && int64(len(body)) > limit {
		return ChatResult{}, &ChatError{
			Status: http.StatusRequestEntityTooLarge, Type: "invalid_request_error",
			Message: "request body is too large",
		}
	}

	writer := newChatWriter(stream, onDelta)
	a.Relay.Call(ctx, gateway.CallRequest{
		Inbound: ir.ProtoOpenAIChat,
		Body:    body,
		// A distinct endpoint keeps desktop tests identifiable in the request
		// log; they are real upstream calls and are accounted like any other.
		Endpoint:      "/ui/chat-test",
		ModelOverride: model,
		Writer:        writer,
	})

	// A cancelled call is the operator stopping the turn, not an upstream
	// failure: report the context error so the UI can label it "stopped".
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ChatResult{Duration: time.Since(started)}, ctxErr
	}

	if writer.status == 0 {
		return ChatResult{Duration: time.Since(started)},
			fmt.Errorf("chat test: the gateway wrote no response")
	}
	if writer.status < 200 || writer.status >= 300 {
		return ChatResult{Duration: time.Since(started)},
			chatFailure(writer.status, writer.body.Bytes())
	}

	if stream {
		writer.events.finishStream()
		if writer.events.errMessage != "" {
			return ChatResult{Duration: time.Since(started)}, &ChatError{
				Status:  statusForType(writer.events.errType),
				Type:    writer.events.errType,
				Message: writer.events.errMessage,
			}
		}
		return ChatResult{
			Text:             writer.events.text.String(),
			PromptTokens:     writer.events.promptTokens,
			CompletionTokens: writer.events.completionTokens,
			CachedTokens:     writer.events.cachedTokens,
			FinishReason:     writer.events.finishReason,
			Duration:         time.Since(started),
		}, nil
	}

	result, err := decodeChatReply(writer.body.Bytes())
	if err != nil {
		return ChatResult{Duration: time.Since(started)}, err
	}
	result.Duration = time.Since(started)
	return result, nil
}

// chatWriter is the relay's response writer when the desktop calls it in
// process. A stream is decoded as it is written; a buffered answer is kept for
// the caller to decode after the call.
type chatWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
	events *chatSSE
}

func newChatWriter(stream bool, onDelta func(string)) *chatWriter {
	w := &chatWriter{header: http.Header{}}
	if stream {
		w.events = &chatSSE{onDelta: onDelta}
	}
	return w
}

// Header implements http.ResponseWriter.
func (w *chatWriter) Header() http.Header { return w.header }

// WriteHeader implements http.ResponseWriter. Only the first status counts.
func (w *chatWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}

// Write implements http.ResponseWriter. A 200 stream goes through the SSE
// decoder as it is written; everything else is buffered for the caller.
func (w *chatWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.events != nil && w.status == http.StatusOK {
		w.events.push(p)
		return len(p), nil
	}
	return w.body.Write(p)
}

// Flush implements http.Flusher: the relay flushes per chunk, but the desktop
// has no transport to flush to.
func (w *chatWriter) Flush() {}

// chatSSE decodes the OpenAI chat SSE frames the relay's encoder writes. It
// keeps the text, usage and finish reason, and remembers an in-band error so a
// truncated turn is reported as a failure instead of a completed answer.
type chatSSE struct {
	buf  []byte
	text strings.Builder

	promptTokens     int
	completionTokens int
	cachedTokens     int

	finishReason string
	errType      string
	errMessage   string
	onDelta      func(string)
	// signaledFirst records that the first-output signal (an empty delta
	// for a thinking/tool chunk, or the first text) already went out, so
	// later thinking chunks do not queue empty UI updates.
	signaledFirst bool
}

// push appends encoded bytes and consumes every complete event. CRLF streams
// are normalised first, so an event boundary split across writes still parses.
func (s *chatSSE) push(p []byte) {
	s.buf = append(s.buf, p...)
	s.buf = bytes.ReplaceAll(s.buf, []byte("\r\n"), []byte("\n"))
	for {
		idx := bytes.Index(s.buf, []byte("\n\n"))
		if idx < 0 {
			return
		}
		block := string(s.buf[:idx])
		s.buf = s.buf[idx+2:]
		s.event(block)
	}
}

// finishStream consumes a final event the writer may have ended without a
// trailing blank line.
func (s *chatSSE) finishStream() {
	if len(bytes.TrimSpace(s.buf)) == 0 {
		return
	}
	block := string(s.buf)
	s.buf = nil
	s.event(block)
}

// event decodes one event block.
func (s *chatSSE) event(block string) {
	var data strings.Builder
	for _, line := range strings.Split(block, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		field, value, found := strings.Cut(line, ":")
		if !found {
			field, value = line, ""
		}
		if field != "data" {
			continue
		}
		value = strings.TrimPrefix(value, " ")
		if data.Len() > 0 {
			data.WriteByte('\n')
		}
		data.WriteString(value)
	}
	payload := data.String()
	if payload == "" || payload == "[DONE]" {
		return
	}

	var event struct {
		Choices []struct {
			Delta struct {
				Content          json.RawMessage `json:"content"`
				ReasoningContent string          `json:"reasoning_content"`
				Reasoning        string          `json:"reasoning"`
				ToolCalls        json.RawMessage `json:"tool_calls"`
			} `json:"delta"`
			FinishReason *string `json:"finish_reason"`
		} `json:"choices"`
		Usage *chatUsageWire `json:"usage"`
		Error *struct {
			Message string `json:"message"`
			Type    string `json:"type"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(payload), &event); err != nil {
		// The relay only forwards frames its own codec wrote; a malformed one
		// is a bug, not something the operator can act on. Keep reading so the
		// stream still ends with whatever usage and finish it carries.
		return
	}
	if event.Error != nil && event.Error.Message != "" {
		s.errMessage = event.Error.Message
		s.errType = event.Error.Type
		return
	}
	for _, choice := range event.Choices {
		// A thinking or tool delta is first output too: signal it with an
		// empty delta so the UI stamps TTFT then, matching the relay's
		// request-log definition. The thinking text itself is not shown,
		// and only the first such chunk signals — the rest would queue
		// empty UI updates that change nothing.
		if !s.signaledFirst && (choice.Delta.ReasoningContent != "" ||
			choice.Delta.Reasoning != "" || len(choice.Delta.ToolCalls) > 0) &&
			s.onDelta != nil {
			s.signaledFirst = true
			s.onDelta("")
		}
		if text := chatContent(choice.Delta.Content); text != "" {
			s.text.WriteString(text)
			s.signaledFirst = true
			if s.onDelta != nil {
				s.onDelta(text)
			}
		}
		if choice.FinishReason != nil && *choice.FinishReason != "" {
			s.finishReason = *choice.FinishReason
		}
	}
	if event.Usage != nil {
		s.promptTokens = event.Usage.PromptTokens
		s.completionTokens = event.Usage.CompletionTokens
		s.cachedTokens = event.Usage.cachedTokens()
	}
}

// chatUsageWire is the usage object shared by streamed and buffered replies.
type chatUsageWire struct {
	PromptTokens        int `json:"prompt_tokens"`
	CompletionTokens    int `json:"completion_tokens"`
	TotalTokens         int `json:"total_tokens"`
	PromptTokensDetails *struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
}

func (u *chatUsageWire) cachedTokens() int {
	if u == nil || u.PromptTokensDetails == nil {
		return 0
	}
	return u.PromptTokensDetails.CachedTokens
}

// chatContent reads a message content field, which an answer carries as a
// string and some gateways carry as an array of text parts.
func chatContent(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err != nil {
		return ""
	}
	var b strings.Builder
	for _, part := range parts {
		if part.Type == "text" {
			b.WriteString(part.Text)
		}
	}
	return b.String()
}

// decodeChatReply reads the non-streaming OpenAI chat response the relay
// encoded for the in-process writer.
func decodeChatReply(body []byte) (ChatResult, error) {
	var reply struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage *chatUsageWire `json:"usage"`
	}
	if err := json.Unmarshal(body, &reply); err != nil {
		return ChatResult{}, fmt.Errorf("chat test: decode response: %w", err)
	}
	if len(reply.Choices) == 0 {
		return ChatResult{}, fmt.Errorf("chat test: response carried no choices")
	}
	result := ChatResult{
		Text:         chatContent(reply.Choices[0].Message.Content),
		FinishReason: reply.Choices[0].FinishReason,
	}
	if reply.Usage != nil {
		result.PromptTokens = reply.Usage.PromptTokens
		result.CompletionTokens = reply.Usage.CompletionTokens
		result.CachedTokens = reply.Usage.cachedTokens()
	}
	return result, nil
}

// chatFailure reads the gateway's error body into a ChatError.
func chatFailure(status int, body []byte) error {
	var failure struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
			Code    string `json:"code"`
		} `json:"error"`
	}
	message, kind := "", ""
	if err := json.Unmarshal(body, &failure); err == nil {
		message, kind = failure.Error.Message, failure.Error.Type
	}
	if message == "" {
		message = strings.TrimSpace(string(body))
	}
	if message == "" {
		message = http.StatusText(status)
	}
	if kind == "" {
		kind = typeForStatus(status)
	}
	return &ChatError{Status: status, Type: kind, Message: message}
}

// statusForType maps an in-band stream error's type back onto the status a
// client would have received before the status line was sent.
func statusForType(kind string) int {
	switch kind {
	case "invalid_request_error":
		return http.StatusBadRequest
	case "authentication_error":
		return http.StatusUnauthorized
	case "permission_error":
		return http.StatusForbidden
	case "not_found_error":
		return http.StatusNotFound
	case "rate_limit_error":
		return http.StatusTooManyRequests
	case "overloaded_error":
		return http.StatusServiceUnavailable
	default:
		return http.StatusBadGateway
	}
}

// typeForStatus is the OpenAI error type of a status, matching the gateway's
// vocabulary for an error frame that carries no type.
func typeForStatus(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "invalid_request_error"
	case http.StatusUnauthorized:
		return "authentication_error"
	case http.StatusForbidden:
		return "permission_error"
	case http.StatusNotFound:
		return "not_found_error"
	case http.StatusTooManyRequests:
		return "rate_limit_error"
	case http.StatusServiceUnavailable:
		return "overloaded_error"
	default:
		return "upstream_error"
	}
}
