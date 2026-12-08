package ui

import (
	"context"
	"strings"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"

	"github.com/learningdog1/ada_prune/internal/admin"
	"github.com/learningdog1/ada_prune/internal/app"
)

// chatTester loads the chat page with the demo provider, its two models and a
// live credential. The page's send hook is replaced per test: no network.
func chatTester(t *testing.T) (*uiState, *gui.Tester) {
	t.Helper()
	state, tt := newTester(t)
	seedDemoData(t, state)
	state.page = "/chat"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh chat: %v", err)
	}
	tt.Frame()
	return state, tt
}

func TestChatPageListsProviderModelTree(t *testing.T) {
	state, tt := chatTester(t)

	for _, want := range []string{
		"对话测试", "供应商与模型", "搜索模型或供应商",
		"OpenAI 主号", "DeepSeek V4 Flash", "GPT-5.6 Luna",
		"直接发一条消息试试", "介绍一下你自己",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q; texts: %v", want, tt.Texts())
		}
	}

	model := state.chatSelectedModel()
	if model == nil {
		t.Fatal("the page should preselect a model")
	}
	if state.chatModel != model.PublicName || state.chatProviderID != model.ProviderID {
		t.Fatalf("selection = %q/%d, want %q/%d",
			state.chatModel, state.chatProviderID, model.PublicName, model.ProviderID)
	}

	// The picker footer repeats the choice with its price and capabilities.
	for _, want := range []string{"每百万", "流式 · 工具 · 视觉"} {
		if !tt.HasText(want) {
			t.Fatalf("picker footer is missing %q; texts: %v", want, tt.Texts())
		}
	}
}

func TestChatPickerChoosesModelAndFoldsProvider(t *testing.T) {
	state, tt := chatTester(t)

	var second admin.ModelView
	for _, m := range state.models {
		if m.DisplayName == "GPT-5.6 Luna" {
			second = m
		}
	}
	if second.ID == 0 {
		t.Fatal("demo model is missing")
	}
	if err := tt.Click("GPT-5.6 Luna"); err != nil {
		t.Fatalf("click model: %v", err)
	}
	tt.Frame()
	if state.chatModel != second.PublicName || state.chatProviderID != second.ProviderID {
		t.Fatalf("selection = %q/%d, want %q/%d",
			state.chatModel, state.chatProviderID, second.PublicName, second.ProviderID)
	}

	// The arrow folds the group without touching the model choice.
	if err := tt.Click("折叠或展开 OpenAI 主号"); err != nil {
		t.Fatalf("click fold arrow: %v", err)
	}
	tt.Frame()
	if !state.chatProviderCollapsed(second.ProviderID) {
		t.Fatal("clicking the arrow should fold the model group")
	}
	if state.chatModel != second.PublicName {
		t.Fatalf("folding must not drop the selection: %q", state.chatModel)
	}

	// Choosing a provider keeps a model already picked under it.
	if err := tt.Click("OpenAI 主号"); err != nil {
		t.Fatalf("click provider: %v", err)
	}
	tt.Frame()
	if state.chatProviderCollapsed(second.ProviderID) {
		t.Fatal("choosing the provider should unfold it")
	}
	if state.chatModel != second.PublicName {
		t.Fatalf("choosing the provider dropped its model: %q", state.chatModel)
	}
}

func TestChatSearchFiltersModels(t *testing.T) {
	state, tt := chatTester(t)

	provider := state.providers[0]
	state.chatQuery = "luna"
	if got := state.chatVisibleModels(provider); len(got) != 1 || got[0].DisplayName != "GPT-5.6 Luna" {
		t.Fatalf("search luna = %+v, want only GPT-5.6 Luna", got)
	}
	state.chatQuery = "zzz-nothing"
	if got := state.chatVisibleModels(provider); len(got) != 0 {
		t.Fatalf("search zzz = %+v, want nothing", got)
	}
	// A provider-name match keeps its whole group.
	state.chatQuery = "OpenAI"
	if got := state.chatVisibleModels(provider); len(got) != len(state.chatModelsFor(provider.ID)) {
		t.Fatalf("search OpenAI = %d models, want the whole group", len(got))
	}

	// A search result unfolds itself: a match hidden behind a fold would read
	// as "nothing found".
	state.chatQuery = "luna"
	state.chatCollapsed = map[int64]bool{provider.ID: true}
	tt.Frame()
	if !tt.HasText("GPT-5.6 Luna") {
		t.Fatal("a matching model should be shown even inside a folded group")
	}
}

func TestChatSendStreamsAnswerAndKeepsContext(t *testing.T) {
	state, tt := chatTester(t)

	var calls [][]app.ChatMessage
	state.chatSend = func(ctx context.Context, model string, turns []app.ChatMessage,
		stream bool, params app.ChatParams, onDelta func(string)) (app.ChatResult, error) {
		calls = append(calls, append([]app.ChatMessage(nil), turns...))
		if model != state.chatModel {
			t.Errorf("model = %q, want %q", model, state.chatModel)
		}
		if !stream {
			t.Error("stream = false, want the default streaming mode")
		}
		onDelta("你好，")
		onDelta("世界")
		return app.ChatResult{
			Text: "你好，世界", PromptTokens: 12, CompletionTokens: 4,
			CachedTokens: 1, FinishReason: "stop", Duration: 1500 * time.Millisecond,
		}, nil
	}

	state.chatDraft = "ping"
	tt.Frame()
	if err := tt.Click("发送消息"); err != nil {
		t.Fatalf("click send: %v", err)
	}
	tt.Frame()

	if len(state.chatMessages) != 2 {
		t.Fatalf("messages = %d, want user + answer", len(state.chatMessages))
	}
	if state.chatDraft != "" {
		t.Fatalf("draft = %q, want it cleared", state.chatDraft)
	}
	user, answer := state.chatMessages[0], state.chatMessages[1]
	if user.Role != "user" || !user.InContext {
		t.Fatalf("user turn = %+v, want a context turn", user)
	}
	if answer.Pending || answer.Text != "你好，世界" || !answer.InContext {
		t.Fatalf("answer = %+v, want the streamed text in context", answer)
	}
	if answer.PromptTokens != 12 || answer.CompletionTokens != 4 || answer.CachedTokens != 1 {
		t.Fatalf("answer usage = %+v", answer)
	}
	if answer.FinishReason != "stop" || answer.Duration != 1500*time.Millisecond {
		t.Fatalf("answer metadata = %+v", answer)
	}
	if answer.Cost <= 0 {
		t.Fatalf("answer cost = %v, want it priced from the model", answer.Cost)
	}
	if !answer.Stream {
		t.Fatal("the answer should remember it was streamed")
	}
	if len(calls) != 1 || len(calls[0]) != 1 || calls[0][0].Content != "ping" {
		t.Fatalf("first request = %+v, want one user turn", calls)
	}

	tt.Frame()
	for _, want := range []string{"ping", "你好，世界", "输入 12", "输出 4", "finish stop", "复制", "重试"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q; texts: %v", want, tt.Texts())
		}
	}
	if tt.FramePending() {
		t.Fatal("the settled conversation should not ask for another frame")
	}

	// The next turn carries the earlier exchange, not just the new prompt.
	state.chatDraft = "again"
	if !state.sendChat() {
		t.Fatal("second send refused")
	}
	if len(calls) != 2 {
		t.Fatalf("calls = %d, want two", len(calls))
	}
	got := calls[1]
	if len(got) != 3 {
		t.Fatalf("second request = %+v, want user/assistant/user", got)
	}
	if got[0].Role != "user" || got[1].Role != "assistant" || got[2].Role != "user" {
		t.Fatalf("second request roles = %q/%q/%q", got[0].Role, got[1].Role, got[2].Role)
	}
	if got[1].Content != "你好，世界" || got[2].Content != "again" {
		t.Fatalf("second request = %+v", got)
	}
}

// TestChatCopyAndRetry pins the two actions on a settled answer: copy writes the
// answer, retry sends the same prompt again.
func TestChatCopyAndRetry(t *testing.T) {
	state, tt := chatTester(t)

	sends := 0
	state.chatSend = func(ctx context.Context, model string, turns []app.ChatMessage,
		stream bool, params app.ChatParams, onDelta func(string)) (app.ChatResult, error) {
		sends++
		onDelta("answer")
		return app.ChatResult{Text: "answer", FinishReason: "stop"}, nil
	}
	state.startChat("original prompt")
	tt.Frame()

	if err := tt.Click("复制"); err != nil {
		t.Fatalf("click copy: %v", err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != "answer" {
		t.Fatalf("clipboard = %q, want the answer text", got)
	}

	if err := tt.Click("重试"); err != nil {
		t.Fatalf("click retry: %v", err)
	}
	tt.Frame()
	if sends != 2 {
		t.Fatalf("sends = %d, want a retry turn", sends)
	}
	if len(state.chatMessages) != 4 {
		t.Fatalf("messages = %d, want the original pair plus the retry pair", len(state.chatMessages))
	}
	if last := state.chatMessages[3]; last.Text != "answer" || !last.InContext {
		t.Fatalf("retry answer = %+v", last)
	}
}

func TestChatFailureStaysOutOfContextAndRetries(t *testing.T) {
	state, tt := chatTester(t)

	calls := 0
	fail := true
	state.chatSend = func(ctx context.Context, model string, turns []app.ChatMessage,
		stream bool, params app.ChatParams, onDelta func(string)) (app.ChatResult, error) {
		calls++
		if fail {
			return app.ChatResult{}, &app.ChatError{
				Status: 502, Type: "upstream_error", Message: "upstream failed",
			}
		}
		onDelta("recovered")
		return app.ChatResult{Text: "recovered", FinishReason: "stop"}, nil
	}

	state.chatDraft = "retry me"
	if !state.sendChat() {
		t.Fatal("send refused")
	}
	if len(state.chatMessages) != 2 {
		t.Fatalf("messages = %d, want user + failed answer", len(state.chatMessages))
	}
	failed := state.chatMessages[1]
	if failed.ErrText != "upstream failed" || failed.ErrStatus != 502 || failed.ErrType != "upstream_error" {
		t.Fatalf("failed answer = %+v", failed)
	}
	if failed.InContext || state.chatMessages[0].InContext {
		t.Fatal("a failed exchange must stay out of the next request's context")
	}
	if state.lastToast.Type != "error" {
		t.Fatalf("toast = %+v, want an error", state.lastToast)
	}

	tt.Frame()
	for _, want := range []string{"upstream failed", "502", "重试", "不会进入"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q; texts: %v", want, tt.Texts())
		}
	}

	fail = false
	if err := tt.Click("重试"); err != nil {
		t.Fatalf("click retry: %v", err)
	}
	tt.Frame()
	if calls != 2 {
		t.Fatalf("calls = %d, want a retry", calls)
	}
	if got := state.chatMessages[3]; got.Text != "recovered" || !got.InContext {
		t.Fatalf("retry answer = %+v", got)
	}
	if !tt.HasText("upstream failed") {
		t.Fatal("the failed exchange should stay visible after a retry")
	}
}

func TestChatNonStreamingTurn(t *testing.T) {
	state, tt := chatTester(t)
	state.chatStreamOn = false

	state.chatSend = func(ctx context.Context, model string, turns []app.ChatMessage,
		stream bool, params app.ChatParams, onDelta func(string)) (app.ChatResult, error) {
		if stream {
			t.Error("stream = true after the toggle was switched off")
		}
		return app.ChatResult{
			Text: "whole answer", PromptTokens: 3, CompletionTokens: 2,
			FinishReason: "stop", Duration: 900 * time.Millisecond,
		}, nil
	}
	state.chatDraft = "ping"
	tt.Frame()
	if err := tt.Click("发送消息"); err != nil {
		t.Fatalf("click send: %v", err)
	}
	tt.Frame()
	if answer := state.chatMessages[1]; answer.Text != "whole answer" {
		t.Fatalf("answer = %+v, want the buffered text", answer)
	}
	if !tt.HasText("whole answer") || !tt.HasText("非流式") {
		t.Fatalf("missing buffered answer or mode chip; texts: %v", tt.Texts())
	}
}

// TestChatStreamingShowsStop pins the live state: a pending answer shows the
// wait line, the composer turns its send button into stop, and stopping marks
// the turn instead of failing it.
func TestChatStreamingShowsStop(t *testing.T) {
	state, tt := chatTester(t)

	stopped := false
	state.chatCancel = func() { stopped = true }
	state.chatSending = true
	state.chatMessages = []chatMessage{
		{ID: 1, Role: "user", Text: "慢一点回答", Started: time.Now()},
		{
			ID: 2, Role: "assistant", Pending: true, Stream: true,
			Provider: "OpenAI 主号", ProviderKind: "openai_compatible",
			Model: state.chatModel, DisplayName: "DeepSeek V4 Flash",
			Started: time.Now(),
		},
	}
	tt.Frame()

	if !tt.HasText("等待上游首个字节…") {
		t.Fatalf("the pending line is missing; texts: %v", tt.Texts())
	}
	if err := tt.Click("停止生成"); err != nil {
		t.Fatalf("click stop: %v", err)
	}
	if !stopped {
		t.Fatal("the stop button should cancel the live turn")
	}

	state.chatFinish(2, app.ChatResult{}, context.Canceled)
	tt.Frame()
	stoppedMsg := state.chatMessages[1]
	if stoppedMsg.Pending || !stoppedMsg.Stopped || stoppedMsg.ErrText != "" {
		t.Fatalf("stopped turn = %+v", stoppedMsg)
	}
	if stoppedMsg.InContext {
		t.Fatal("a stopped turn must stay out of the context")
	}
	if !tt.HasText("已停止") || !tt.HasText("不会进入后续上下文") {
		t.Fatalf("stopped labels are missing; texts: %v", tt.Texts())
	}
}

func TestChatPageWithoutProvidersGuidesSetup(t *testing.T) {
	state, tt := newTester(t)
	state.page = "/chat"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()

	if !tt.HasText("还没有供应商") {
		t.Fatalf("empty state is missing; texts: %v", tt.Texts())
	}
	if !tt.HasText("未选择模型") {
		t.Fatalf("the composer should name the missing model; texts: %v", tt.Texts())
	}
	state.chatDraft = "hello"
	if state.sendChat() {
		t.Fatal("sendChat should refuse without a model")
	}
	if len(state.chatMessages) != 0 {
		t.Fatal("a refused send must not append a turn")
	}
}

// TestChatWithoutModelsPointsAtTheModelPage covers the second empty state: a
// provider exists but has nothing callable, so the page offers the way out
// instead of a dead composer.
func TestChatWithoutModelsPointsAtTheModelPage(t *testing.T) {
	state, tt := newTester(t)
	ctx := context.Background()
	if _, err := state.app.Admin.CreateProvider(ctx, admin.ProviderInput{
		Name: "空供应商", Kind: "openai_compatible", BaseURL: "https://api.example.com",
	}); err != nil {
		t.Fatalf("create provider: %v", err)
	}
	state.page = "/chat"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()

	if !tt.HasText("左侧还没有可用的模型") {
		t.Fatalf("empty state is missing; texts: %v", tt.Texts())
	}
	if err := tt.Click("前往模型页"); err != nil {
		t.Fatalf("click model page: %v", err)
	}
	if state.page != "/models" {
		t.Fatalf("page = %q, want /models", state.page)
	}
}

func TestChatNarrowWindowKeepsComposerVisible(t *testing.T) {
	_, tt := chatTester(t)
	tt.SetSize(760, 640)
	tt.Frame()

	for _, label := range []string{"供应商与模型", "发送消息"} {
		box, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q at the minimum width; texts: %v", label, tt.Texts())
		}
		if box.X < 0 || box.Y < 0 || box.X+box.W > 760 || box.Y+box.H > 640 {
			t.Fatalf("%q at %+v is outside the 760x640 window", label, box)
		}
	}
}

// TestChatParamsChipsAndDateDivider pins the composer's two sampling chips and
// the dated divider: picking a temperature and a cap writes them into the next
// request, and a conversation opens with the day it started.
func TestChatParamsChipsAndDateDivider(t *testing.T) {
	state, tt := chatTester(t)

	if state.chatTemperature != 0.7 {
		t.Fatalf("default temperature = %v, want 0.7", state.chatTemperature)
	}

	var got app.ChatParams
	state.chatSend = func(ctx context.Context, model string, turns []app.ChatMessage,
		stream bool, params app.ChatParams, onDelta func(string)) (app.ChatResult, error) {
		got = params
		return app.ChatResult{Text: "ok", FinishReason: "stop"}, nil
	}

	if err := tt.Click("温度 0.7"); err != nil {
		t.Fatalf("open temperature chip: %v", err)
	}
	tt.Frame()
	if err := tt.Click("温度 0.3"); err != nil {
		t.Fatalf("choose temperature: %v", err)
	}
	tt.Frame()
	if state.chatTemperature != 0.3 {
		t.Fatalf("temperature = %v, want 0.3", state.chatTemperature)
	}

	if err := tt.Click("最大 模型默认"); err != nil {
		t.Fatalf("open max token chip: %v", err)
	}
	tt.Frame()
	if err := tt.Click("最大 4,096"); err != nil {
		t.Fatalf("choose max tokens: %v", err)
	}
	tt.Frame()
	if state.chatMaxTokens != 4096 {
		t.Fatalf("max tokens = %d, want 4096", state.chatMaxTokens)
	}

	state.chatDraft = "hi"
	tt.Frame()
	if err := tt.Click("发送消息"); err != nil {
		t.Fatalf("click send: %v", err)
	}
	tt.Frame()
	if got.Temperature == nil || *got.Temperature != 0.3 {
		t.Fatalf("request temperature = %v, want 0.3", got.Temperature)
	}
	if got.MaxTokens == nil || *got.MaxTokens != 4096 {
		t.Fatalf("request max tokens = %v, want 4096", got.MaxTokens)
	}

	joined := strings.Join(tt.Texts(), " ")
	if !strings.Contains(joined, "新会话") || !strings.Contains(joined, "今天") {
		t.Fatalf("the dated divider is missing; texts: %v", tt.Texts())
	}
}
