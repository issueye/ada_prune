package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	gui "github.com/egoist/mygo/ui"

	"github.com/learningdog1/ada_prune/internal/admin"
	"github.com/learningdog1/ada_prune/internal/app"
	"github.com/learningdog1/ada_prune/internal/gateway"
	"github.com/learningdog1/ada_prune/internal/gateway/ir"
)

// chatSender runs one test turn through the gateway. newUIState wires it to
// app.TestChat; the view test substitutes a scripted answer.
type chatSender func(ctx context.Context, model string, turns []app.ChatMessage,
	stream bool, params app.ChatParams, onDelta func(string)) (app.ChatResult, error)

// chatMessage is one turn of the test conversation. Provider, model and prices
// are captured at send time, so a later catalogue refresh cannot relabel an
// answer or recompute its cost against a different model.
type chatMessage struct {
	ID           int64
	Role         string
	Text         string
	Provider     string
	ProviderKind string
	Model        string
	DisplayName  string
	InputPrice   float64
	OutputPrice  float64
	CachedPrice  float64

	// Stream is the mode the turn was sent with, so an older answer keeps
	// saying 流式 after the switch has been turned off.
	Stream bool

	Pending bool
	Stopped bool
	// ErrText is the failure the turn ended with; ErrStatus and ErrType keep
	// the gateway's status and machine-readable type for the error chip.
	ErrText   string
	ErrStatus int
	ErrType   string

	FinishReason     string
	PromptTokens     int
	CompletionTokens int
	CachedTokens     int
	Cost             float64
	TTFT             time.Duration
	Duration         time.Duration
	Started          time.Time
	// InContext marks a turn that belongs in the next API request: a failed
	// or stopped exchange stays visible but is left out of follow-up context.
	InContext bool
}

// post applies a background turn's change on the UI thread. The headless test
// has no window, so it applies inline and can assert immediately.
func (s *uiState) post(fn func()) {
	if s.win == nil {
		fn()
		return
	}
	s.win.Update(fn)
}

// chatSelectedModel returns the model the composer will send to.
func (s *uiState) chatSelectedModel() *admin.ModelView {
	return s.chatModelByPublic(s.chatModel)
}

// chatModelByPublic finds one catalogue model by its public id.
func (s *uiState) chatModelByPublic(name string) *admin.ModelView {
	if name == "" {
		return nil
	}
	for i := range s.models {
		if s.models[i].PublicName == name {
			return &s.models[i]
		}
	}
	return nil
}

// providerByID finds one provider of the loaded list.
func (s *uiState) providerByID(id int64) *admin.ProviderView {
	for i := range s.providers {
		if s.providers[i].ID == id {
			return &s.providers[i]
		}
	}
	return nil
}

// chatModelsFor returns the models of one provider in catalogue order.
func (s *uiState) chatModelsFor(providerID int64) []admin.ModelView {
	out := make([]admin.ModelView, 0, 4)
	for _, m := range s.models {
		if m.ProviderID == providerID {
			out = append(out, m)
		}
	}
	return out
}

// chatSyncSelection keeps the picked model valid after a reload. It preserves
// the operator's choice while that model exists; otherwise it prefers a
// routable model, then any enabled one, so the first visit lands on something
// that can actually answer.
func (s *uiState) chatSyncSelection() {
	if m := s.chatModelByPublic(s.chatModel); m != nil {
		s.chatProviderID = m.ProviderID
		return
	}
	s.chatModel = ""
	s.chatProviderID = 0
	var fallback *admin.ModelView
	for i := range s.models {
		m := &s.models[i]
		if m.Routable {
			s.selectChatModel(*m)
			return
		}
		if fallback == nil && m.Enabled {
			fallback = m
		}
	}
	if fallback != nil {
		s.selectChatModel(*fallback)
		return
	}
	if len(s.models) > 0 {
		s.selectChatModel(s.models[0])
	}
}

// selectChatModel picks a model and the provider it belongs to, and unfolds
// the provider's group so the choice is visible.
func (s *uiState) selectChatModel(m admin.ModelView) {
	s.chatModel = m.PublicName
	s.chatProviderID = m.ProviderID
	if s.chatCollapsed != nil {
		delete(s.chatCollapsed, m.ProviderID)
	}
}

// chatProviderCollapsed reports whether a provider group is folded.
func (s *uiState) chatProviderCollapsed(id int64) bool {
	return s.chatCollapsed[id]
}

// selectChatProvider is the provider-level choice: it unfolds the group and
// picks the provider's first routable model (else its first model), so one
// click leaves the composer ready to send.
func (s *uiState) selectChatProvider(id int64) {
	s.chatProviderID = id
	if s.chatCollapsed != nil {
		delete(s.chatCollapsed, id)
	}
	if m := s.chatSelectedModel(); m == nil || m.ProviderID != id {
		if !s.pickProviderModel(id) {
			s.chatModel = ""
		}
	}
}

// toggleChatFold opens or closes one provider group. Folding is its own
// gesture: the arrow next to the provider name, not the name itself, so a
// provider-level choice never turns into a fold by accident.
func (s *uiState) toggleChatFold(id int64) {
	if s.chatCollapsed == nil {
		s.chatCollapsed = map[int64]bool{}
	}
	if s.chatCollapsed[id] {
		delete(s.chatCollapsed, id)
		return
	}
	s.chatCollapsed[id] = true
}

// pickProviderModel chooses the provider's first routable model, else its
// first model. It reports whether the provider has a model to pick.
func (s *uiState) pickProviderModel(id int64) bool {
	models := s.chatModelsFor(id)
	for i := range models {
		if models[i].Routable {
			s.selectChatModel(models[i])
			return true
		}
	}
	if len(models) > 0 {
		s.selectChatModel(models[0])
		return true
	}
	return false
}

// chatCanStream reports whether the picked model and its adapter both stream:
// a model flag alone would let the composer ask for a mode the gateway refuses.
func (s *uiState) chatCanStream(m *admin.ModelView) bool {
	if m == nil || !m.SupportsStream {
		return false
	}
	if p := s.providerByID(m.ProviderID); p != nil && p.AdapterCapabilities != nil &&
		!p.AdapterCapabilities.Stream {
		return false
	}
	return true
}

// chatEffectiveStream is whether the next turn asks for a stream: the user's
// toggle, unless the picked model or its adapter cannot stream.
func (s *uiState) chatEffectiveStream(m *admin.ModelView) bool {
	return s.chatStreamOn && s.chatCanStream(m)
}

// nextChatID numbers a turn; ids keep a message's place while rows stream and
// while older turns are removed from the context.
func (s *uiState) nextChatID() int64 {
	s.chatSeq++
	return s.chatSeq
}

// sendChat sends the composer's draft and returns whether a turn started.
func (s *uiState) sendChat() bool {
	if s.chatSending {
		return s.interruptChat(s.chatDraft)
	}
	if !s.startChat(s.chatDraft) {
		return false
	}
	s.chatDraft = ""
	return true
}

// interruptChat accepts the draft while a turn is live: the running request
// is cancelled at once and the prompt starts as soon as its chatFinish lands.
// This is the Onevra composer's "nonempty draft also offers Send" path.
func (s *uiState) interruptChat(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" || s.chatSelectedModel() == nil || s.chatCancel == nil ||
		s.chatQueuedPrompt != "" {
		return false
	}
	s.chatQueuedPrompt = text
	s.chatDraft = ""
	s.chatCancel()
	return true
}

// flushQueuedChat starts the prompt interruptChat accepted. chatFinish defers
// it so the stopped turn has left the sending state and is out of context
// before the next request snapshots the history.
func (s *uiState) flushQueuedChat() {
	text := s.chatQueuedPrompt
	if text == "" {
		return
	}
	s.chatQueuedPrompt = ""
	if s.chatSending {
		return
	}
	if !s.startChat(text) {
		// The model may have disappeared while the old turn unwound; keep the
		// text as the draft instead of swallowing it.
		s.chatDraft = text
	}
}

// startChat opens one turn: it snapshots the request history, appends the
// operator's message and a pending answer, then runs the request off the UI
// thread. It returns false when the turn cannot start (no model, empty text,
// or a turn already in flight).
func (s *uiState) startChat(text string) bool {
	if s.chatSending {
		return false
	}
	model := s.chatSelectedModel()
	text = strings.TrimSpace(text)
	if model == nil || text == "" {
		return false
	}

	// The history is what earlier turns actually answered. A failed or
	// stopped exchange stays on screen but out of the next request.
	turns := make([]app.ChatMessage, 0, len(s.chatMessages)+1)
	for _, msg := range s.chatMessages {
		if !msg.InContext || msg.Pending || msg.Text == "" {
			continue
		}
		role := "user"
		if msg.Role == "assistant" {
			role = "assistant"
		}
		turns = append(turns, app.ChatMessage{Role: role, Content: msg.Text})
	}

	modelName := model.PublicName
	stream := s.chatEffectiveStream(model)
	// Freeze the sampling values with the request. The chips stay usable for
	// the next turn, and a click while this one is in flight must neither
	// change what was sent nor race the UI thread's read of chatParams.
	params := s.chatParams()
	now := time.Now()
	user := chatMessage{
		ID: s.nextChatID(), Role: "user", Text: text,
		Provider: model.ProviderName, ProviderKind: model.ProviderKind,
		Model: model.PublicName, DisplayName: model.DisplayName,
		Started: now,
	}
	answer := chatMessage{
		ID: s.nextChatID(), Role: "assistant", Pending: true, Stream: stream,
		Provider: model.ProviderName, ProviderKind: model.ProviderKind,
		Model: model.PublicName, DisplayName: model.DisplayName,
		InputPrice: model.InputPrice, OutputPrice: model.OutputPrice,
		CachedPrice: model.CachedInputPrice,
		Started:     now,
	}
	turns = append(turns, app.ChatMessage{Role: "user", Content: text})
	s.chatMessages = append(s.chatMessages, user, answer)

	s.chatSending = true
	ctx, cancel := context.WithCancel(context.Background())
	s.chatCancel = cancel
	answerID := answer.ID

	run := func() {
		result, err := s.chatSend(ctx, modelName, turns, stream, params,
			func(delta string) {
				s.post(func() { s.chatAppendDelta(answerID, delta) })
			})
		s.post(func() { s.chatFinish(answerID, result, err) })
	}
	if s.win == nil {
		run()
		return true
	}
	go run()
	return true
}

// chatAppendDelta adds one streamed fragment to the pending answer.
func (s *uiState) chatAppendDelta(id int64, delta string) {
	msg := s.chatMessageByID(id)
	if msg == nil || !msg.Pending {
		return
	}
	// An empty delta is the first-output signal for a thinking/tool chunk:
	// it stamps TTFT without adding text.
	if msg.TTFT == 0 {
		msg.TTFT = time.Since(msg.Started)
	}
	if delta == "" {
		return
	}
	msg.Text += delta
}

// chatFinish closes a turn with its result or failure.
func (s *uiState) chatFinish(id int64, result app.ChatResult, err error) {
	msg := s.chatMessageByID(id)
	if msg == nil {
		// The conversation was cleared while the turn was in flight. Don't
		// touch chatSending/chatCancel here: after clearChat they may already
		// belong to a newer turn, whose state this stale finish must not clear.
		return
	}
	s.chatSending = false
	s.chatCancel = nil
	msg.Pending = false
	defer s.flushQueuedChat()

	if err != nil {
		if errors.Is(err, context.Canceled) {
			msg.Stopped = true
			return
		}
		msg.ErrText = err.Error()
		var chatErr *app.ChatError
		if errors.As(err, &chatErr) {
			msg.ErrStatus = chatErr.Status
			msg.ErrType = chatErr.Type
			msg.ErrText = chatErr.Message
		}
		if msg.ErrText == "" {
			msg.ErrText = "请求失败"
		}
		s.flash("测试请求失败: "+msg.ErrText, true)
		return
	}

	// The full answer is authoritative: it repairs a fragment the UI missed
	// while its updates were queued behind a busy frame.
	if result.Text != "" && msg.Text != result.Text {
		msg.Text = result.Text
	}
	msg.FinishReason = result.FinishReason
	msg.PromptTokens = result.PromptTokens
	msg.CompletionTokens = result.CompletionTokens
	msg.CachedTokens = result.CachedTokens
	msg.Duration = result.Duration
	if msg.Duration <= 0 {
		msg.Duration = time.Since(msg.Started)
	}
	msg.Cost = gateway.Cost(gateway.ModelRef{
		InputPrice:       msg.InputPrice,
		OutputPrice:      msg.OutputPrice,
		CachedInputPrice: msg.CachedPrice,
	}, ir.Usage{
		PromptTokens:     result.PromptTokens,
		CompletionTokens: result.CompletionTokens,
		CachedTokens:     result.CachedTokens,
	})
	msg.InContext = true
	if user := s.chatUserBefore(id); user != nil {
		user.InContext = true
	}
}

// stopChat cancels the live turn; the answer is labelled "stopped" rather than
// failed, and stays out of the next request's context.
func (s *uiState) stopChat() {
	// Stop is a user cancellation of the whole pending work, including a
	// prompt Send queued to interrupt the live turn.
	s.chatQueuedPrompt = ""
	if s.chatCancel != nil {
		s.chatCancel()
	}
}

// chatMessageByID finds a turn by its stable id.
func (s *uiState) chatMessageByID(id int64) *chatMessage {
	for i := range s.chatMessages {
		if s.chatMessages[i].ID == id {
			return &s.chatMessages[i]
		}
	}
	return nil
}

// chatUserBefore returns the operator's turn an answer belongs to.
func (s *uiState) chatUserBefore(answerID int64) *chatMessage {
	for i := range s.chatMessages {
		if s.chatMessages[i].ID != answerID {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			if s.chatMessages[j].Role == "user" {
				return &s.chatMessages[j]
			}
		}
		return nil
	}
	return nil
}

// retryChat resends the prompt that produced a failed answer as a new turn.
// The failed pair stays visible; it was never part of the context.
func (s *uiState) retryChat(answerID int64) {
	if s.chatSending {
		return
	}
	for i := range s.chatMessages {
		if s.chatMessages[i].ID != answerID {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			if s.chatMessages[j].Role == "user" {
				s.startChat(s.chatMessages[j].Text)
				return
			}
		}
		return
	}
}

// clearChat drops the visible conversation and stops the live turn. Nothing
// persisted exists to undo: the transcript is this page's working state.
func (s *uiState) clearChat() {
	s.stopChat()
	// clear is immediate: drop the sending flag with the transcript. A late
	// chatFinish for the cleared message finds no row and ignores itself.
	s.chatSending = false
	s.chatCancel = nil
	s.chatQueuedPrompt = ""
	s.chatMeter.Open = false
	s.chatMessages = nil
	s.chatDraft = ""
	s.chatQuery = ""
	s.chatList = gui.ListState{}
}

// chatTurnsCount counts operator turns, for the session header.
func (s *uiState) chatTurnsCount() int {
	n := 0
	for _, msg := range s.chatMessages {
		if msg.Role == "user" {
			n++
		}
	}
	return n
}

// chatQueryMatches reports whether a model matches the picker's search text:
// its display name, its public id, or its provider's name.
func (s *uiState) chatQueryMatches(m admin.ModelView) bool {
	query := strings.ToLower(strings.TrimSpace(s.chatQuery))
	if query == "" {
		return true
	}
	for _, field := range []string{m.DisplayName, m.PublicName, m.UpstreamName, m.ProviderName} {
		if strings.Contains(strings.ToLower(field), query) {
			return true
		}
	}
	return false
}

// chatProviderMatches reports whether the provider's own name matches the
// search text, in which case all of its models stay visible.
func (s *uiState) chatProviderMatches(p admin.ProviderView) bool {
	query := strings.ToLower(strings.TrimSpace(s.chatQuery))
	if query == "" {
		return true
	}
	return strings.Contains(strings.ToLower(p.Name), query)
}

// chatVisibleModels returns a provider's models filtered by the search box. A
// provider-level match keeps every model: searching "OpenAI" should show the
// whole group, not only the models whose names happen to contain it.
func (s *uiState) chatVisibleModels(p admin.ProviderView) []admin.ModelView {
	models := s.chatModelsFor(p.ID)
	if s.chatProviderMatches(p) {
		return models
	}
	out := models[:0:0]
	for _, m := range models {
		if s.chatQueryMatches(m) {
			out = append(out, m)
		}
	}
	return out
}

// chatGroupVisible keeps a provider in the picker while its name matches or it
// still has a model to show.
func (s *uiState) chatGroupVisible(p admin.ProviderView, models []admin.ModelView) bool {
	if s.chatProviderMatches(p) {
		return true
	}
	return len(models) > 0
}

// chatSearchActive reports whether the search box is narrowing the tree.
func (s *uiState) chatSearchActive() bool {
	return strings.TrimSpace(s.chatQuery) != ""
}

// chatContextLabel names the window a model was declared with, the way the
// picker's right column reads: 128K, 200K, 1M.
func chatContextLabel(m *admin.ModelView) string {
	if m == nil || m.ContextWindow <= 0 {
		return ""
	}
	switch {
	case m.ContextWindow >= 1_000_000:
		return fmt.Sprintf("%.0fM", float64(m.ContextWindow)/1_000_000)
	case m.ContextWindow >= 1000:
		return fmt.Sprintf("%dK", m.ContextWindow/1000)
	default:
		return fmt.Sprintf("%d", m.ContextWindow)
	}
}

// chatParams builds the sampling settings the composer's chips carry. A zero
// max-token choice means the operator kept the model's own limit, so the field
// is omitted instead of sent as 0 (which some upstreams reject).
func (s *uiState) chatParams() app.ChatParams {
	temp := s.chatTemperature
	params := app.ChatParams{Temperature: &temp}
	if s.chatMaxTokens > 0 {
		max := s.chatMaxTokens
		params.MaxTokens = &max
	}
	return params
}

// chatContextMessages counts the messages that will ride the next request.
func (s *uiState) chatContextMessages() int {
	n := 0
	for _, msg := range s.chatMessages {
		if msg.InContext && !msg.Pending && msg.Text != "" {
			n++
		}
	}
	return n
}

// chatContextTokens estimates the tokens the next request will carry. The last
// answer's prompt tokens already include the history before it, so the
// estimate is the newest measured prompt plus whatever came after; with no
// measurement yet it falls back to a rune count, marked as approximate.
func (s *uiState) chatContextTokens() int {
	measured := 0
	for _, msg := range s.chatMessages {
		if msg.Role != "assistant" || !msg.InContext || msg.Pending {
			continue
		}
		if msg.PromptTokens+msg.CompletionTokens > measured {
			measured = msg.PromptTokens + msg.CompletionTokens
		}
	}
	if measured > 0 {
		return measured
	}
	runes := 0
	for _, msg := range s.chatMessages {
		if msg.InContext {
			runes += len([]rune(msg.Text))
		}
	}
	return runes / 2
}

// chatDraftTokens estimates the draft's cost: CJK text is roughly one token
// per rune, so the rune count is the conservative reading.
func (s *uiState) chatDraftTokens() int {
	return len([]rune(strings.TrimSpace(s.chatDraft)))
}

// chatPickerSummary returns the chosen model plus the line the picker's footer
// reads under it.
func (s *uiState) chatPickerSummary() (admin.ModelView, bool) {
	if m := s.chatSelectedModel(); m != nil {
		return *m, true
	}
	return admin.ModelView{}, false
}

// chatCapabilityLine joins the capabilities a model advertises.
func chatCapabilityLine(m admin.ModelView) string {
	var caps []string
	if m.SupportsStream {
		caps = append(caps, "流式")
	}
	if m.SupportsTools {
		caps = append(caps, "工具")
	}
	if m.SupportsVision {
		caps = append(caps, "视觉")
	}
	if len(caps) == 0 {
		return "—"
	}
	return strings.Join(caps, " · ")
}

// chatPriceLine renders the per-million prices the model was configured with.
func chatPriceLine(m admin.ModelView) string {
	if m.InputPrice == 0 && m.OutputPrice == 0 {
		return "未配置价格"
	}
	return fmt.Sprintf("输入 $%s / 输出 $%s · 每百万", fmtMoney(m.InputPrice), fmtMoney(m.OutputPrice))
}

// chatMessageTime renders a turn's wall-clock time.
func chatMessageTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("15:04:05")
}

// chatElapsed renders how long a live turn has been running. It says nothing
// for the first few frames of a turn, where "0ms" would be noise rather than a
// reading, and it uses the measured duration once the turn has closed.
func chatElapsed(m chatMessage) string {
	if m.Started.IsZero() {
		return ""
	}
	elapsed := time.Since(m.Started)
	if m.Duration > 0 {
		elapsed = m.Duration
	}
	if elapsed < 100*time.Millisecond {
		return ""
	}
	return fmtDuration(elapsed.Milliseconds())
}
