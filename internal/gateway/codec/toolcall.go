package codec

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/learningdog1/ada_prune/internal/gateway/ir"
)

// Tool call ids are load-bearing downstream: a client records the id it was
// given and must present the same id back with the tool result, and strict
// session validators reject an empty or duplicated id outright. Upstreams do
// not always honour that — calls arrive with no id, with an id that only
// shows up on a later fragment, or with the same id reused for two distinct
// calls. Everything in this file exists so the wire the client sees always
// carries a non-empty id that is unique within the response and stable for
// the whole call, whatever the upstream sent.

// syntheticToolCallID mints a fresh call id with the protocol's usual prefix,
// avoiding every id in used. The suffix is random so ids do not collide with
// ids from earlier turns of the same client session.
func syntheticToolCallID(prefix string, used map[string]bool) string {
	for {
		var buf [8]byte
		if _, err := rand.Read(buf[:]); err != nil {
			// crypto/rand does not fail on supported platforms; fall back to
			// the time-based suffix rather than emitting an empty id.
			id := prefix + randomSuffix()
			if !used[id] {
				return id
			}
			continue
		}
		id := prefix + hex.EncodeToString(buf[:])
		if !used[id] {
			return id
		}
	}
}

// normalizeResponseToolCalls prepares a non-streaming response's calls for
// the wire: a call with no name cannot be executed and is dropped (never
// invent a tool name), an empty id is synthesised, and a duplicated id is
// renamed on the later call. The caller adjusts the finish reason when
// dropping left no calls behind.
func normalizeResponseToolCalls(calls []ir.ToolCall, prefix string) []ir.ToolCall {
	used := map[string]bool{}
	out := make([]ir.ToolCall, 0, len(calls))
	for _, tc := range calls {
		if tc.Name == "" {
			continue
		}
		if tc.ID == "" || used[tc.ID] {
			tc.ID = syntheticToolCallID(prefix, used)
		}
		used[tc.ID] = true
		out = append(out, tc)
	}
	return out
}

// streamToolCall is one client-visible call being reassembled from upstream
// fragments. The wire id is fixed at allocation and never changes, even when
// the upstream's real id only arrives on a later fragment.
type streamToolCall struct {
	wireID     string
	upstreamID string
	name       string
	// args accumulates every fragment, for the completeness checks that
	// decide whether a later frame continues this call or opens another.
	args string
	// wireIndex is the call's slot in allocation order.
	wireIndex int
	// index is the upstream index that most recently claimed this call.
	index int
	// complete marks a call delivered whole (ArgsComplete); a further frame
	// for the same identity is another call, not a continuation.
	complete bool
	// emitted reports whether the encoder has opened this call on the wire.
	// A call whose name has not arrived yet is buffered, not emitted: a
	// nameless call cannot be executed downstream, and opening it early
	// would strand the client with an id it can never answer.
	emitted bool
	// pending holds argument fragments buffered before emission (name not
	// yet known, or another call currently owns the wire).
	pending []string
}

// streamToolTracker resolves upstream tool-call fragments onto stable,
// uniquely identified wire calls. Identity is judged from whatever the
// upstream provides — call id, fragment index, function name, and whether
// the arguments so far already form complete JSON — because no single one
// of those is reliable across upstreams.
type streamToolTracker struct {
	prefix  string
	used    map[string]bool
	byID    map[string]*streamToolCall
	byIndex map[int]*streamToolCall
	calls   []*streamToolCall
}

func newStreamToolTracker(prefix string) *streamToolTracker {
	return &streamToolTracker{
		prefix:  prefix,
		used:    map[string]bool{},
		byID:    map[string]*streamToolCall{},
		byIndex: map[int]*streamToolCall{},
	}
}

// emittedCount reports how many calls have been opened on the wire.
func (t *streamToolTracker) emittedCount() int {
	n := 0
	for _, c := range t.calls {
		if c.emitted {
			n++
		}
	}
	return n
}

// resolve maps one upstream fragment onto its wire call, allocating a new
// call when the fragment starts one. It reports phantom for a frame that
// names neither a call nor any arguments: emitting it would open a call the
// client can never execute or answer.
func (t *streamToolTracker) resolve(chunk *ir.StreamChunk) (call *streamToolCall, phantom bool) {
	args := firstNonEmpty(chunk.ArgsDelta, chunk.ArgsComplete)
	if chunk.ToolCallID == "" && chunk.ToolName == "" && args == "" {
		return nil, true
	}

	call = t.existing(chunk, args)
	if call == nil {
		call = t.allocate(chunk)
	}
	if chunk.ToolCallID != "" && call.upstreamID == "" {
		// The real id arrived after the wire id was already fixed (or
		// synthesised). Remember it so later fragments find this call, but
		// keep emitting the wire id the client already saw.
		call.upstreamID = chunk.ToolCallID
		t.byID[chunk.ToolCallID] = call
	}
	if call.name == "" && chunk.ToolName != "" {
		call.name = chunk.ToolName
	}
	call.args += args
	if chunk.ArgsComplete != "" {
		call.complete = true
	}
	call.index = chunk.Index
	t.byIndex[chunk.Index] = call
	return call, false
}

// existing returns the call a fragment continues, or nil when it opens a
// new one.
func (t *streamToolTracker) existing(chunk *ir.StreamChunk, args string) *streamToolCall {
	if chunk.ToolCallID != "" {
		if call, ok := t.byID[chunk.ToolCallID]; ok {
			if t.startsNewCall(chunk, args, call) {
				return nil
			}
			return call
		}
		// An unseen id may be the late-arriving identity of the id-less
		// call that claimed this index, or a genuinely new call reusing
		// the index. Only attach it to the indexed call when that call
		// has no identity of its own yet and is not already finished.
		if call, ok := t.byIndex[chunk.Index]; ok && call.upstreamID == "" &&
			!t.startsNewCall(chunk, args, call) {
			return call
		}
		return nil
	}
	if call, ok := t.byIndex[chunk.Index]; ok && !t.startsNewCall(chunk, args, call) {
		return call
	}
	return nil
}

// startsNewCall reports whether a fragment opens another call instead of
// continuing the one it nominally belongs to. The signals, in order: the
// previous call was delivered whole; a complete-arguments frame follows a
// call whose arguments are already complete JSON; or a frame carrying a
// function name follows a named call whose arguments are complete — an
// upstream that reuses ids and indexes still starts each call with a name,
// while a continuation fragment of an unfinished call is never preceded by
// complete JSON.
func (t *streamToolTracker) startsNewCall(chunk *ir.StreamChunk, args string, call *streamToolCall) bool {
	// A fragment that does not start a fresh argument object is a trailing
	// piece of the previous call — for example a held-back suffix flushed
	// at the end of the stream — even when that call already looks
	// complete. A new call announces itself with a name and either no
	// arguments yet or the start of a new argument object.
	freshArgs := strings.HasPrefix(strings.TrimSpace(args), "{") ||
		strings.HasPrefix(strings.TrimSpace(args), "[")
	if call.complete {
		if chunk.ArgsComplete != "" {
			return true
		}
		return freshArgs || (args == "" && chunk.ToolName != "")
	}
	if !json.Valid([]byte(call.args)) || call.args == "" {
		return false
	}
	if chunk.ArgsComplete != "" {
		return true
	}
	if chunk.ToolName != "" && call.name != "" {
		return args == "" || freshArgs
	}
	return freshArgs
}

// allocate opens a wire call for a fragment. The upstream id is used when
// present and not already taken; an empty or duplicated id is replaced with
// a synthesised one so the client never sees two calls it cannot tell apart.
func (t *streamToolTracker) allocate(chunk *ir.StreamChunk) *streamToolCall {
	wireID := chunk.ToolCallID
	if wireID == "" || t.used[wireID] {
		wireID = syntheticToolCallID(t.prefix, t.used)
	}
	t.used[wireID] = true
	call := &streamToolCall{
		wireID:     wireID,
		upstreamID: chunk.ToolCallID,
		wireIndex:  len(t.calls),
		index:      chunk.Index,
	}
	t.calls = append(t.calls, call)
	if chunk.ToolCallID != "" {
		// The newest call owns the upstream id: later fragments carrying
		// it belong to this call. Interleaved calls that truly share one
		// upstream id cannot be told apart by any means; order wins.
		t.byID[chunk.ToolCallID] = call
	}
	return call
}

// ---- request-history repair ----

// repairToolCallHistory fixes a conversation history whose tool calls carry
// empty or duplicated ids — the residue of an earlier turn where the model
// or an adapter emitted no id, which the client then recorded verbatim.
// Such a history is rejected by strict upstreams and can never be continued
// as-is. The repair runs at decode time, the one ingress every downstream
// protocol passes through, so every upstream format inherits it.
//
// Calls with an empty or already-used id get a fresh one. A tool result is
// paired with the earliest still-unpaired call it can belong to: an exact id
// match first, otherwise — empty or unknown id — the earliest unpaired call
// in order, which is how the results were produced. A result with nothing
// to pair with (or whose call had no name and was dropped) is degraded to a
// plain user message carrying its content, so the information survives
// without inventing a pairing the upstream would reject. History that is
// already well-formed is left untouched.
func repairToolCallHistory(req *ir.ChatRequest) {
	type pendingCall struct {
		originalID string
		repairedID string
		name       string
		dropped    bool // nameless call: removed, its result degrades to text
	}
	var pending []*pendingCall
	used := map[string]bool{}
	seenCallIDs := map[string]bool{}
	repaired, orphaned := 0, 0
	nextID := 0
	freshID := func() string {
		for {
			nextID++
			id := fmt.Sprintf("call_repaired_%d", nextID)
			if !used[id] {
				return id
			}
		}
	}

	// pair finds the pending call a result belongs to and removes it from
	// the queue. An exact id match wins; an empty or never-seen id pairs
	// by order; an id whose call was already answered pairs with nothing.
	pair := func(resultID string) *pendingCall {
		if resultID != "" {
			for i, p := range pending {
				if p.originalID == resultID {
					pending = append(pending[:i], pending[i+1:]...)
					return p
				}
			}
			if seenCallIDs[resultID] {
				return nil
			}
		}
		if len(pending) == 0 {
			return nil
		}
		p := pending[0]
		pending = pending[1:]
		return p
	}

	messages := make([]ir.Message, 0, len(req.Messages))
	for _, msg := range req.Messages {
		if len(msg.ToolCalls) > 0 {
			kept := msg.ToolCalls[:0]
			for _, tc := range msg.ToolCalls {
				p := &pendingCall{originalID: tc.ID, name: tc.Name}
				if tc.ID != "" {
					seenCallIDs[tc.ID] = true
				}
				switch {
				case tc.Name == "":
					// A nameless call cannot be executed or answered;
					// drop it and let its result degrade to text.
					p.dropped = true
					repaired++
				case tc.ID == "" || used[tc.ID]:
					tc.ID = freshID()
					p.repairedID = tc.ID
					repaired++
					kept = append(kept, tc)
				default:
					p.repairedID = tc.ID
					kept = append(kept, tc)
				}
				if p.repairedID != "" {
					used[p.repairedID] = true
				}
				pending = append(pending, p)
			}
			msg.ToolCalls = kept
			if len(msg.ToolCalls) == 0 && len(msg.Blocks) == 0 {
				continue
			}
		}

		if msg.Role == ir.RoleTool {
			p := pair(msg.ToolCallID)
			switch {
			case p == nil || p.dropped:
				orphaned++
				messages = append(messages, orphanToolResultMessage(msg))
				continue
			case msg.ToolCallID != p.repairedID:
				msg.ToolCallID = p.repairedID
				if msg.Name == "" {
					msg.Name = p.name
				}
				repaired++
			}
			messages = append(messages, msg)
			continue
		}

		// Tool results can also ride inside a user message as blocks.
		for i, b := range msg.Blocks {
			if b.Type != ir.BlockToolResult || b.ToolResult == nil {
				continue
			}
			p := pair(b.ToolResult.ToolUseID)
			switch {
			case p == nil || p.dropped:
				orphaned++
				msg.Blocks[i] = ir.TextBlock(orphanToolResultText(toolResultText([]ir.Block{b})))
			case b.ToolResult.ToolUseID != p.repairedID:
				b.ToolResult.ToolUseID = p.repairedID
				msg.Blocks[i] = b
				repaired++
			}
		}
		messages = append(messages, msg)
	}
	req.Messages = messages
	if repaired > 0 {
		req.Warn(fmt.Sprintf("repaired %d tool call id(s) in request history", repaired))
	}
	if orphaned > 0 {
		req.Warn(fmt.Sprintf("degraded %d unmatched tool result(s) to plain text", orphaned))
	}
}

// orphanToolResultMessage renders a tool result that has no call to answer
// as a user message, preserving its content.
func orphanToolResultMessage(msg ir.Message) ir.Message {
	return ir.Message{
		Role:   ir.RoleUser,
		Blocks: []ir.Block{ir.TextBlock(orphanToolResultText(toolResultText(msg.Blocks)))},
	}
}

func orphanToolResultText(content string) string {
	if content == "" {
		return "[tool result with no matching tool call]"
	}
	return "[tool result with no matching tool call]\n" + content
}
