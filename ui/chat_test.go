package ui

import (
	"context"
	"fmt"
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
	for _, want := range []string{"输入 $0.50 / 输出 $1.50 · 每百万", "流式 · 工具 · 视觉"} {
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
	for _, want := range []string{
		"ping", "你好，世界", "输入 12", "输出 4", "finish stop", "复制", "重试",
		// The composer's context ring names what it reports.
		"上下文用量",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q; texts: %v", want, tt.Texts())
		}
	}
	// The ring's popover is where the reading lives: click it to see how many
	// messages the next request carries and how much of the window they fill.
	if err := tt.Click("上下文用量"); err != nil {
		t.Fatalf("open context meter: %v", err)
	}
	tt.Frame()
	if !tt.HasText("约 16 / 128K tokens · 2 条 · 0%") {
		t.Fatalf("the context reading is missing; texts: %v", tt.Texts())
	}
	tt.Key(0, gui.KeyEscape)
	tt.Frame()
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

// TestChatAnswerRendersMarkdown pins the reading side of the test bench: a
// model answer that is Markdown reads as Markdown — bold prose, a fenced code
// block with its own copy button — instead of a wall of raw punctuation.
func TestChatAnswerRendersMarkdown(t *testing.T) {
	state, tt := chatTester(t)

	answer := "**编译通过**\n\n```go\nfmt.Println(\"hi\")\n```\n"
	state.chatSend = func(ctx context.Context, model string, turns []app.ChatMessage,
		stream bool, params app.ChatParams, onDelta func(string)) (app.ChatResult, error) {
		onDelta(answer)
		return app.ChatResult{Text: answer, FinishReason: "stop"}, nil
	}
	state.chatDraft = "给我一段代码"
	tt.Frame()
	if err := tt.Click("发送消息"); err != nil {
		t.Fatalf("click send: %v", err)
	}
	tt.Frame()

	for _, want := range []string{"编译通过", "fmt.Println", "Copy code"} {
		if !tt.HasText(want) {
			t.Fatalf("markdown answer is missing %q; texts: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("Copy code"); err != nil {
		t.Fatalf("copy code: %v", err)
	}
	tt.Frame()
	if got := tt.Clipboard(); !strings.Contains(got, "fmt.Println") {
		t.Fatalf("clipboard = %q, want the code block", got)
	}
}

// TestChatComposerUsesOnevraActionRow pins the Onevra composer geometry: the
// editor is the card's top block and the send pill belongs to the bottom action
// row, beside the accessory chips — not over the editor's right edge.
func TestChatComposerUsesOnevraActionRow(t *testing.T) {
	state, tt := chatTester(t)
	state.chatDraft = "ping"
	tt.Frame()

	input, ok := tt.Find("测试消息")
	if !ok {
		t.Fatalf("missing the message field; texts: %v", tt.Texts())
	}
	send, ok := tt.Find("发送消息")
	if !ok {
		t.Fatalf("missing the send pill; texts: %v", tt.Texts())
	}
	if send.Y < input.Y+input.H {
		t.Fatalf("the send pill at %+v should sit below the editor at %+v", send, input)
	}
	if send.X <= input.X {
		t.Fatalf("the send pill at %+v should sit at the trailing edge of the action row", send)
	}
	if send.H < 24 || send.W < 48 {
		t.Fatalf("send pill = %vx%v, want a 24+ DIP labeled target", send.W, send.H)
	}
	temp, ok := tt.Find("温度 0.7")
	if !ok {
		t.Fatalf("the temperature chip is missing; texts: %v", tt.Texts())
	}
	if temp.Y > send.Y+send.H || temp.Y+temp.H < send.Y {
		t.Fatalf("the accessory chip at %+v should share the send row at %+v", temp, send)
	}
}

// TestChatComposerEnterSendsShiftEnterNewlines pins the keyboard contract the
// Onevra composer owns: plain Enter sends, Shift+Enter keeps editing with a
// newline, and a settled send clears the draft.
func TestChatComposerEnterSendsShiftEnterNewlines(t *testing.T) {
	state, tt := chatTester(t)
	sent := 0
	state.chatSend = func(ctx context.Context, model string, turns []app.ChatMessage,
		stream bool, params app.ChatParams, onDelta func(string)) (app.ChatResult, error) {
		sent++
		onDelta("ok")
		return app.ChatResult{Text: "ok", FinishReason: "stop"}, nil
	}

	tt.Type("hello")
	tt.Frame()
	if state.chatDraft != "hello" {
		t.Fatalf("draft = %q, want typed text", state.chatDraft)
	}
	tt.Key(gui.Shift, gui.KeyEnter)
	tt.Frame()
	if !strings.Contains(state.chatDraft, "\n") || sent != 0 {
		t.Fatalf("Shift+Enter should add a newline, not send: draft %q sent %d",
			state.chatDraft, sent)
	}
	tt.Key(0, gui.KeyEnter)
	tt.Frame()
	if sent != 1 || len(state.chatMessages) != 2 {
		t.Fatalf("Enter should send once: sent=%d messages=%d", sent, len(state.chatMessages))
	}
	if state.chatDraft != "" {
		t.Fatalf("the accepted draft should clear, got %q", state.chatDraft)
	}
}

// TestChatStreamingShowsLiveStatus pins the pending answer's own status: the
// header names the turn as generating and counts what has arrived, while the
// text itself comes in as Markdown.
func TestChatStreamingShowsLiveStatus(t *testing.T) {
	state, tt := chatTester(t)

	state.chatSending = true
	state.chatCancel = func() {}
	state.chatMessages = []chatMessage{
		{ID: 1, Role: "user", Text: "流式回答", Started: time.Now()},
		{
			ID: 2, Role: "assistant", Pending: true, Stream: true,
			Text:     "已经到了一些 **文本**，还有更多在路上。",
			Provider: "OpenAI 主号", ProviderKind: "openai_compatible",
			Model: state.chatModel, DisplayName: "DeepSeek V4 Flash",
			Started: time.Now().Add(-2 * time.Second),
		},
	}
	tt.Frame()

	for _, want := range []string{"生成中", "已接收"} {
		if !tt.HasText(want) {
			t.Fatalf("pending answer is missing %q; texts: %v", want, tt.Texts())
		}
	}
	// The head's controls must survive the extra spinner and waiting label:
	// a squeezed toggle would read as "…" and lose its accessible name.
	for _, want := range []string{"会话", "等待上游", "流式", "清空"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("the sending head is missing %q; texts: %v", want, tt.Texts())
		}
	}
	if _, ok := tt.Find("Enter 发送 · Shift+Enter 换行"); ok {
		t.Fatalf("the keyboard hint should yield while a turn runs; texts: %v", tt.Texts())
	}

	// The partial answer streams as Markdown too: once the reveal catches up,
	// the tail of the half-written reply is on screen.
	tt.Advance(500 * time.Millisecond)
	if !tt.HasText("还有更多在路上") {
		t.Fatalf("the streamed Markdown tail is missing; texts: %v", tt.Texts())
	}
}

// TestChatPickerCollapsesForRoom pins the split's other half: the picker folds
// away entirely when the transcript needs the width, and the header always
// offers the way back.
func TestChatPickerCollapsesForRoom(t *testing.T) {
	state, tt := chatTester(t)

	if err := tt.Click("收起模型选择器"); err != nil {
		t.Fatalf("collapse picker: %v", err)
	}
	tt.Frame()
	if !state.chatPickerHidden {
		t.Fatal("the picker should be folded away")
	}
	if _, ok := tt.Find("供应商与模型"); ok {
		t.Fatalf("the folded picker should leave no column behind; texts: %v", tt.Texts())
	}
	if !tt.HasText("选择模型") {
		t.Fatalf("the folded picker needs a visible way back; texts: %v", tt.Texts())
	}

	if err := tt.Click("选择模型"); err != nil {
		t.Fatalf("restore picker: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("供应商与模型"); state.chatPickerHidden || !ok {
		t.Fatalf("the picker should be back; hidden=%v texts=%v",
			state.chatPickerHidden, tt.Texts())
	}
}

// TestChatJumpToLatest pins the escape from a long transcript: once the reader
// scrolls away from the end the list offers one click back, and the offer goes
// away when the newest turn is in view again.
func TestChatJumpToLatest(t *testing.T) {
	state, tt := chatTester(t)
	tt.SetSize(760, 640)
	state.chatMessages = nil
	now := time.Now()
	for i := 0; i < 12; i++ {
		state.chatMessages = append(state.chatMessages,
			chatMessage{ID: int64(2*i + 1), Role: "user",
				Text:    strings.Repeat(fmt.Sprintf("第 %d 个问题。", i), 3),
				Started: now},
			chatMessage{ID: int64(2*i + 2), Role: "assistant", InContext: true,
				Text:     strings.Repeat("这是一段足够长的回答，用来把会话撑出滚动。", 6),
				Provider: "OpenAI 主号", ProviderKind: "openai_compatible",
				Model: state.chatModel, DisplayName: "DeepSeek V4 Flash",
				Started: now},
		)
	}
	tt.Frame()
	if tt.HasText("回到最新") {
		t.Fatal("a list already at its end should not offer the jump")
	}

	// Scroll the transcript up, far enough to leave the end behind.
	tt.Scroll(560, 260, 0, -1200)
	tt.Frame()
	if !tt.HasText("回到最新") {
		t.Fatalf("the jump back should appear after scrolling up; texts: %v", tt.Texts())
	}
	if err := tt.Click("回到最新"); err != nil {
		t.Fatalf("jump to latest: %v", err)
	}
	tt.Frame()
	if tt.HasText("回到最新") {
		t.Fatalf("the jump should go away at the end; texts: %v", tt.Texts())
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

	if !tt.HasText("还没有可用的模型") {
		t.Fatalf("empty state is missing; texts: %v", tt.Texts())
	}
	if err := tt.Click("前往模型页"); err != nil {
		t.Fatalf("click model page: %v", err)
	}
	if state.page != "/models" {
		t.Fatalf("page = %q, want /models", state.page)
	}
}

// TestChatNarrowWindowFoldsPicker covers the responsive default: at the minimum
// width the picker folds itself away, the composer stays fully visible, and the
// tree is one click back without pushing the composer out of the window.
func TestChatNarrowWindowFoldsPicker(t *testing.T) {
	state, tt := chatTester(t)
	tt.SetSize(760, 640)
	tt.Frame()

	if _, ok := tt.Find("供应商与模型"); ok {
		t.Fatalf("the picker should fold at 760; texts: %v", tt.Texts())
	}
	if !tt.HasText("选择模型") {
		t.Fatalf("the folded picker needs a visible way back; texts: %v", tt.Texts())
	}
	for _, label := range []string{"选择模型", "发送消息"} {
		assertInsideWindow(t, tt, label)
	}

	if err := tt.Click("选择模型"); err != nil {
		t.Fatalf("open picker: %v", err)
	}
	tt.Frame()
	if state.chatPickerHidden {
		t.Fatal("the explicit choice should keep the picker open")
	}
	if tt.HasText("温度 0.7") {
		t.Fatal("the crowded narrow composer should give its accessory row to the model and Send")
	}
	for _, label := range []string{"供应商与模型", "发送消息"} {
		assertInsideWindow(t, tt, label)
	}
}

// assertInsideWindow pins a control to the 760x640 minimum window.
func assertInsideWindow(t *testing.T, tt *gui.Tester, label string) {
	t.Helper()
	box, ok := tt.Find(label)
	if !ok {
		t.Fatalf("missing %q at the minimum width; texts: %v", label, tt.Texts())
	}
	if box.X < 0 || box.Y < 0 || box.X+box.W > 760 || box.Y+box.H > 640 {
		t.Fatalf("%q at %+v is outside the 760x640 window", label, box)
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

// TestChatWithoutModelDisablesInput pins the no-model state: the empty state
// offers a way to get a model, the field is disabled with a reason, the send
// shortcut hint is not advertised, and Enter can no longer be swallowed.
func TestChatWithoutModelDisablesInput(t *testing.T) {
	state, tt := newTester(t)
	state.page = "/chat"
	if err := state.refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tt.Frame()

	field, ok := tt.Access("测试消息")
	if !ok {
		t.Fatal("the message field is missing")
	}
	if !field.Disabled {
		t.Fatal("the message field should be disabled while no model is selected")
	}
	if field.Focused {
		t.Fatal("a disabled message field must not take focus")
	}
	send, ok := tt.Access("发送消息")
	if !ok || !send.Disabled {
		t.Fatal("the send button should be disabled without a model")
	}
	if tt.HasText("Enter 发送 · Shift+Enter 换行") {
		t.Fatal("the send shortcut hint must not show when sending is impossible")
	}

	// With a model the same field is enabled and invites a message again.
	state, tt = chatTester(t)
	field, _ = tt.Access("测试消息")
	if field.Disabled {
		t.Fatal("the message field should be enabled once a model is selected")
	}
	if field.Placeholder != "输入一条测试消息…" {
		t.Fatalf("placeholder = %q, want the normal invitation", field.Placeholder)
	}
}

// TestChatSelectedModelDoesNotShiftRow pins the picker's geometry: the accent
// bar is part of every row's layout, so choosing a model does not move its
// name 11px right (selected and unselected models start on the same x).
func TestChatSelectedModelDoesNotShiftRow(t *testing.T) {
	state, tt := chatTester(t)
	selected, ok := tt.Find("DeepSeek V4 Flash")
	if !ok {
		t.Fatal("the selected model row is missing")
	}
	other, ok := tt.Find("GPT-5.6 Luna")
	if !ok {
		t.Fatal("the unselected model row is missing")
	}
	if selected.X != other.X {
		t.Fatalf("the accent bar shifts the selected model: %.1f vs %.1f", selected.X, other.X)
	}

	// Switching the choice must not move the rows either.
	if err := tt.Click("GPT-5.6 Luna"); err != nil {
		t.Fatalf("select the other model: %v", err)
	}
	tt.Frame()
	nowSelected, _ := tt.Find("GPT-5.6 Luna")
	nowOther, _ := tt.Find("DeepSeek V4 Flash")
	if nowSelected.X != other.X || nowOther.X != other.X {
		t.Fatalf("selection moved the rows: selected %.1f, other %.1f, want %.1f",
			nowSelected.X, nowOther.X, other.X)
	}
	if state.chatModel == "" || state.chatSelectedModel() == nil ||
		state.chatSelectedModel().DisplayName != "GPT-5.6 Luna" {
		t.Fatalf("the model choice did not take: %q", state.chatModel)
	}
}

// TestChatClearDuringSendingReleasesTheTurn pins 清空 during a live turn: the
// cancellation is requested and the page is instantly usable again instead of
// keeping the spinner/stop state on an empty transcript. A stale completion
// from the cleared turn must not clear a newer turn's sending state.
func TestChatClearDuringSendingReleasesTheTurn(t *testing.T) {
	state, tt := chatTester(t)
	canceled := false
	state.chatSending = true
	state.chatCancel = func() { canceled = true }
	state.chatMessages = []chatMessage{
		{ID: 1, Role: "user", Text: "慢一点回答", Started: time.Now()},
		{ID: 2, Role: "assistant", Pending: true, Stream: true,
			Provider: "OpenAI 主号", ProviderKind: "openai_compatible",
			Model: state.chatModel, DisplayName: "DeepSeek V4 Flash", Started: time.Now()},
	}
	state.chatDraft = "下一句"
	tt.Frame()

	if err := tt.Click("清空"); err != nil {
		t.Fatalf("clear chat: %v", err)
	}
	tt.Frame()
	if !canceled {
		t.Fatal("清空 should cancel the live turn")
	}
	if state.chatSending || state.chatCancel != nil {
		t.Fatalf("清空 should release the live turn: sending=%v cancel=%v",
			state.chatSending, state.chatCancel != nil)
	}
	if len(state.chatMessages) != 0 || state.chatDraft != "" {
		t.Fatalf("清空 should leave an empty transcript: messages=%d draft=%q",
			len(state.chatMessages), state.chatDraft)
	}
	if !tt.HasText("直接发一条消息试试") {
		t.Fatalf("the empty state should return after 清空; texts: %v", tt.Texts())
	}

	// The old turn completes after a new one is under way: its missing message
	// makes the stale finish a no-op for the new turn's flags.
	state.chatSending = true
	state.chatCancel = func() {}
	state.chatFinish(2, app.ChatResult{}, context.Canceled)
	if !state.chatSending || state.chatCancel == nil {
		t.Fatal("a stale finish must not release a newer turn")
	}
}

// TestChatInterruptsRunningTurnWithDraft pins the composer's Send-while-running
// path: Onevra shows Send when the draft is non-empty, so the run is marked
// stopped and the queued prompt starts as its own turn, with the stopped one
// still kept out of context.
func TestChatInterruptsRunningTurnWithDraft(t *testing.T) {
	state, tt := chatTester(t)
	state.chatSending = true
	state.chatSeq = 2 // the synthetic turns below are IDs 1 and 2
	canceled := false
	state.chatCancel = func() { canceled = true }
	state.chatMessages = []chatMessage{
		{ID: 1, Role: "user", Text: "first", Started: time.Now()},
		{ID: 2, Role: "assistant", Pending: true, Stream: true,
			Provider: "OpenAI 主号", ProviderKind: "openai_compatible",
			Model: state.chatModel, DisplayName: "DeepSeek V4 Flash", Started: time.Now()},
	}
	sent := 0
	state.chatSend = func(ctx context.Context, model string, turns []app.ChatMessage,
		stream bool, params app.ChatParams, onDelta func(string)) (app.ChatResult, error) {
		sent++
		onDelta("second answer")
		return app.ChatResult{Text: "second answer", FinishReason: "stop"}, nil
	}
	state.chatDraft = "second"
	tt.Frame()
	if err := tt.Click("发送消息"); err != nil {
		t.Fatalf("send while running: %v", err)
	}
	tt.Frame()
	if !canceled || state.chatQueuedPrompt != "second" || state.chatDraft != "" {
		t.Fatalf("Send while running should queue the draft and cancel: canceled=%v queued=%q draft=%q",
			canceled, state.chatQueuedPrompt, state.chatDraft)
	}
	if !state.chatSending {
		t.Fatal("the old turn should stay pending until its finish arrives")
	}

	state.chatFinish(2, app.ChatResult{}, context.Canceled)
	if sent != 1 {
		t.Fatalf("the queued prompt should start once the old finish lands; sends=%d", sent)
	}
	if len(state.chatMessages) != 4 {
		t.Fatalf("messages = %d, want the stopped pair then the new pair", len(state.chatMessages))
	}
	if old := state.chatMessages[1]; !old.Stopped || old.InContext {
		t.Fatalf("the interrupted answer = %+v, want stopped and out of context", old)
	}
	if next := state.chatMessages[3]; next.Text != "second answer" || !next.InContext {
		t.Fatalf("the queued answer = %+v", next)
	}
	if state.chatQueuedPrompt != "" || state.chatSending {
		t.Fatalf("the queued turn should be settled: queued=%q sending=%v",
			state.chatQueuedPrompt, state.chatSending)
	}
}
