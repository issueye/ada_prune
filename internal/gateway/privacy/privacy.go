// Package privacy is the rule-based local redaction layer: it detects
// sensitive values in request text, replaces them with natural-looking
// placeholders before anything reaches an upstream, and restores the
// originals in the response.
//
// It is a pure-function kernel like ir and codec: no network, no files, no
// global mutable state. The placeholder mapping for one request lives only
// in a Session value in memory; it is never persisted or logged. Only the
// audit Summary (kinds and counts) may leave the process. Placeholders are
// derived from a caller-supplied persistent salt, so the same value maps
// to the same placeholder across requests and restarts and upstream
// prompt-prefix caches survive redaction.
package privacy

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/learningdog1/ada_prune/internal/gateway/ir"
)

// Kind identifies one detectable category of sensitive content.
type Kind string

// Detectable kinds. The string values are the contract vocabulary used in
// settings and in the audit summary.
const (
	KindEmail       Kind = "email"
	KindPhone       Kind = "phone"
	KindPaymentCard Kind = "payment_card"
	KindCommonSec   Kind = "common_secret"
	KindIPAddress   Kind = "ip_address"
	KindLocalPath   Kind = "local_path"
	KindCNIDCard    Kind = "cn_id_card"
)

// AllKinds lists every kind in display order.
func AllKinds() []Kind {
	return []Kind{KindEmail, KindPhone, KindPaymentCard, KindCommonSec,
		KindIPAddress, KindLocalPath, KindCNIDCard}
}

// ValidKind reports whether k is a known kind.
func ValidKind(k Kind) bool {
	for _, known := range AllKinds() {
		if k == known {
			return true
		}
	}
	return false
}

// Action is what happens when a request contains a hit.
type Action string

// Actions.
const (
	ActionRedact Action = "redact"
	ActionBlock  Action = "block"
	ActionWarn   Action = "warn"
)

// ValidAction reports whether a is a known action.
func ValidAction(a Action) bool {
	return a == ActionRedact || a == ActionBlock || a == ActionWarn
}

// Policy is the operator's redaction configuration for one request.
type Policy struct {
	Enabled bool
	Action  Action
	Restore bool
	// Kinds switches categories on and off. A nil map means every kind is
	// on; a present map is authoritative (missing means off), so a stored
	// policy can never silently widen.
	Kinds map[Kind]bool
}

// DefaultPolicy returns the opt-in defaults: disabled, redact, restore on,
// every kind on.
func DefaultPolicy() Policy {
	kinds := make(map[Kind]bool, len(AllKinds()))
	for _, k := range AllKinds() {
		kinds[k] = true
	}
	return Policy{Enabled: false, Action: ActionRedact, Restore: true, Kinds: kinds}
}

// kindOn reports whether a kind is enabled under the policy.
func (p Policy) kindOn(k Kind) bool {
	if p.Kinds == nil {
		return true
	}
	return p.Kinds[k]
}

// PolicyFrom builds a Policy from plain configuration values, so callers
// that store settings as strings and booleans need no conversion table.
func PolicyFrom(enabled bool, action string, restore bool, kinds map[string]bool) Policy {
	converted := make(map[Kind]bool, len(kinds))
	for kind, on := range kinds {
		converted[Kind(kind)] = on
	}
	if kinds == nil {
		converted = nil
	}
	return Policy{Enabled: enabled, Action: Action(action), Restore: restore, Kinds: converted}
}

// Validate reports a policy that cannot be honoured. Callers must fail
// closed on it rather than forwarding the original text.
func (p Policy) Validate() error {
	if !ValidAction(p.Action) {
		return fmt.Errorf("privacy: unknown action %q", p.Action)
	}
	for k := range p.Kinds {
		if !ValidKind(k) {
			return fmt.Errorf("privacy: unknown kind %q", k)
		}
	}
	return nil
}

// Summary is the audit record of one request: the action taken and how many
// hits of each kind were found. It never carries originals or placeholders.
type Summary struct {
	Action Action       `json:"action"`
	Hits   map[Kind]int `json:"hits"`
}

// Total returns the overall hit count.
func (s Summary) Total() int {
	n := 0
	for _, c := range s.Hits {
		n += c
	}
	return n
}

// KindsHit lists the kinds that matched, in display order.
func (s Summary) KindsHit() []Kind {
	var out []Kind
	for _, k := range AllKinds() {
		if s.Hits[k] > 0 {
			out = append(out, k)
		}
	}
	return out
}

// Session holds one request's placeholder mapping. The salt is persistent
// and local (the caller owns storing it, encrypted), so a placeholder
// reveals neither the value (a bare hash of a phone number would be
// brute-forceable) nor anything to anyone without the salt, while the
// same value maps to the same placeholder in every request — the
// stability upstream prompt-prefix caches need. The accepted trade-off
// is linkability: one value's placeholder is recognisable across
// requests until the operator rotates the salt.
type Session struct {
	policy    Policy
	salt      []byte
	byValue   map[string]string // kind + "\x00" + value -> placeholder
	byPlace   map[string]string // placeholder -> original value
	hits      map[Kind]int
	maxPlace  int
	placeList []string // placeholders, longest first, for restore
}

// MinSaltBytes is the shortest placeholder salt NewSession accepts.
const MinSaltBytes = 16

// NewSession starts a redaction session under policy, deriving
// placeholders from salt. It fails when the policy is invalid or the
// salt is missing/short; the caller must then refuse the request
// instead of forwarding the original (fail closed) — never fall back
// to a per-request random salt, which would silently break placeholder
// stability (and with it upstream prompt caches).
func NewSession(policy Policy, salt []byte) (*Session, error) {
	if err := policy.Validate(); err != nil {
		return nil, err
	}
	if len(salt) < MinSaltBytes {
		return nil, fmt.Errorf("privacy: placeholder salt too short (%d bytes)", len(salt))
	}
	return &Session{
		policy:  policy,
		salt:    append([]byte(nil), salt...),
		byValue: map[string]string{},
		byPlace: map[string]string{},
		hits:    map[Kind]int{},
	}, nil
}

// Summary returns the audit summary accumulated so far.
func (s *Session) Summary() Summary {
	hits := make(map[Kind]int, len(s.hits))
	for k, v := range s.hits {
		hits[k] = v
	}
	return Summary{Action: s.policy.Action, Hits: hits}
}

// placeholderFor returns the session placeholder for one detected value,
// minting it on first sight.
func (s *Session) placeholderFor(m match) string {
	key := string(m.kind) + "\x00" + m.value
	if place, ok := s.byValue[key]; ok {
		return place
	}
	// Lengthen the hash suffix until the placeholder is unique in the
	// session; a collision would restore the wrong original. The base
	// length is 12 hex digits (48 bits): with thousands of distinct
	// values in one history a base-length collision — the only case
	// where placeholder length depends on which other values share the
	// request — is negligible (~2e-7 at 10k values), at a cost of four
	// extra characters per placeholder versus the old 8.
	for _, digits := range []int{12, 16, 24, 32} {
		place := m.placeholder(s.hash(m.kind, m.value, digits))
		if existing, taken := s.byPlace[place]; !taken || existing == m.value {
			s.byValue[key] = place
			s.byPlace[place] = m.value
			if len(place) > s.maxPlace {
				s.maxPlace = len(place)
			}
			s.placeList = append(s.placeList, place)
			sort.Slice(s.placeList, func(i, j int) bool {
				return len(s.placeList[i]) > len(s.placeList[j])
			})
			return place
		}
	}
	// Unreachable in practice; keep the mapping correct regardless.
	place := m.placeholder(s.hash(m.kind, m.value, 64))
	s.byValue[key] = place
	s.byPlace[place] = m.value
	s.placeList = append(s.placeList, place)
	return place
}

// hash derives a salted hex digest prefix for a value.
func (s *Session) hash(kind Kind, value string, digits int) string {
	h := sha256.New()
	h.Write(s.salt)
	h.Write([]byte{0})
	h.Write([]byte(kind))
	h.Write([]byte{0})
	h.Write([]byte(value))
	return hex.EncodeToString(h.Sum(nil))[:digits]
}

// RedactText replaces every hit in text with its placeholder and records
// the hits in the session summary.
func (s *Session) RedactText(text string) string {
	matches := detect(text, s.policy)
	if len(matches) == 0 {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	pos := 0
	for _, m := range matches {
		b.WriteString(text[pos:m.start])
		b.WriteString(s.placeholderFor(m))
		pos = m.end
		if !m.noCount {
			s.hits[m.kind]++
		}
	}
	b.WriteString(text[pos:])
	return b.String()
}

// ScanText counts hits in text without changing it (warn and block).
func (s *Session) ScanText(text string) {
	for _, m := range detect(text, s.policy) {
		if !m.noCount {
			s.hits[m.kind]++
		}
	}
}

// RestoreText replaces placeholders in a response text with the originals.
// Text without placeholders passes through unchanged.
func (s *Session) RestoreText(text string) string {
	if len(s.byPlace) == 0 || text == "" {
		return text
	}
	// Longest first so a placeholder that prefixes another cannot win.
	for _, place := range s.placeList {
		if strings.Contains(text, place) {
			text = strings.ReplaceAll(text, place, s.byPlace[place])
		}
	}
	return text
}

// HasPlaceholders reports whether anything was redacted.
func (s *Session) HasPlaceholders() bool { return len(s.byPlace) > 0 }

// ApplyRequest redacts the request in place: system and message text,
// tool-result text, and historical tool-call arguments. Tool definitions
// and thinking blocks (with their signatures) are never touched.
func (s *Session) ApplyRequest(req *ir.ChatRequest) {
	s.walkRequest(req, s.RedactText)
}

// ScanRequest counts hits without mutating the request.
func (s *Session) ScanRequest(req *ir.ChatRequest) {
	s.walkRequest(req, func(text string) string {
		s.ScanText(text)
		return text
	})
}

func (s *Session) walkRequest(req *ir.ChatRequest, fn func(string) string) {
	for i := range req.System {
		walkBlock(&req.System[i], fn)
	}
	for i := range req.Messages {
		msg := &req.Messages[i]
		for j := range msg.Blocks {
			walkBlock(&msg.Blocks[j], fn)
		}
		for j := range msg.ToolCalls {
			msg.ToolCalls[j].Arguments = fn(msg.ToolCalls[j].Arguments)
		}
	}
}

func walkBlock(b *ir.Block, fn func(string) string) {
	switch b.Type {
	case ir.BlockText:
		b.Text = fn(b.Text)
	case ir.BlockToolResult:
		if b.ToolResult != nil {
			for i := range b.ToolResult.Content {
				walkBlock(&b.ToolResult.Content[i], fn)
			}
		}
	}
	// Thinking and image blocks are opaque: signatures must survive
	// byte-for-byte, and image payloads are not text.
}

// RestoreResponse restores placeholders in a buffered response: text blocks
// and tool-call arguments. Thinking blocks are left alone.
func (s *Session) RestoreResponse(resp *ir.ChatResponse) {
	for i := range resp.Blocks {
		if resp.Blocks[i].Type == ir.BlockText {
			resp.Blocks[i].Text = s.RestoreText(resp.Blocks[i].Text)
		}
	}
	for i := range resp.ToolCalls {
		resp.ToolCalls[i].Arguments = s.RestoreText(resp.ToolCalls[i].Arguments)
	}
}

// StreamRestorer restores placeholders in a stream of text fragments. A
// placeholder split across chunk boundaries is held back until it either
// completes (and is restored) or proves not to be one. Call Flush when the
// stream ends to release the held tail.
type StreamRestorer struct {
	session *Session
	pending string
}

// NewStreamRestorer returns a restorer bound to the session. One restorer
// per logical stream (text, or one tool call's arguments).
func (s *Session) NewStreamRestorer() *StreamRestorer {
	return &StreamRestorer{session: s}
}

// Push feeds one fragment and returns the text that is safe to emit now.
func (r *StreamRestorer) Push(fragment string) string {
	if !r.session.HasPlaceholders() {
		return fragment
	}
	buf := r.pending + fragment
	hold := r.holdback(buf)
	r.pending = buf[len(buf)-hold:]
	return r.session.RestoreText(buf[:len(buf)-hold])
}

// Flush releases whatever tail is still held, restoring it as far as
// possible. It is called once, when the stream completes.
func (r *StreamRestorer) Flush() string {
	out := r.session.RestoreText(r.pending)
	r.pending = ""
	return out
}

// holdback returns how many trailing bytes of buf could still grow into a
// placeholder: the longest suffix that is a proper prefix of one.
func (r *StreamRestorer) holdback(buf string) int {
	max := r.session.maxPlace - 1
	if max > len(buf) {
		max = len(buf)
	}
	for k := max; k > 0; k-- {
		suffix := buf[len(buf)-k:]
		for _, place := range r.session.placeList {
			if len(place) > k && strings.HasPrefix(place, suffix) {
				return k
			}
		}
	}
	return 0
}

// DryRun redacts text under the policy's kind switches regardless of the
// enabled flag and action, for the settings-page preview. It uses the
// same persistent salt as real requests, so preview placeholders match
// what an upstream would see; the mapping itself dies with the call.
func DryRun(policy Policy, text string, salt []byte) (preview string, hits map[Kind]int, err error) {
	policy.Enabled = true
	policy.Action = ActionRedact
	session, err := NewSession(policy, salt)
	if err != nil {
		return "", nil, err
	}
	preview = session.RedactText(text)
	return preview, session.Summary().Hits, nil
}

// ErrBlocked is returned by callers when the block action fires; it exists
// so the relay can distinguish it without string matching.
var ErrBlocked = errors.New("privacy: request blocked by redaction policy")
