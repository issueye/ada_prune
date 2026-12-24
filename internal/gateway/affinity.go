package gateway

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"sync"
	"time"
)

// DefaultAffinityTTL is how long a session binding lives without a
// successful request renewing it.
const DefaultAffinityTTL = 60 * time.Minute

// MaxAffinityBindings caps the binding table. Past the cap the binding
// that has gone longest without a successful renewal is evicted, so a
// flood of distinct session ids cannot grow memory without bound.
const MaxAffinityBindings = 10000

// AffinityPolicy is the session-stickiness switch and lifetime, read per
// call so a saved settings change applies to the next request.
type AffinityPolicy struct {
	// Enabled turns stickiness on. Calls without a session hint are
	// unaffected either way.
	Enabled bool
	// TTL is the binding lifetime; non-positive means DefaultAffinityTTL.
	TTL time.Duration
}

// DefaultAffinityPolicy returns the shipped defaults: on, one hour.
func DefaultAffinityPolicy() AffinityPolicy {
	return AffinityPolicy{Enabled: true, TTL: DefaultAffinityTTL}
}

func (p AffinityPolicy) ttl() time.Duration {
	if p.TTL <= 0 {
		return DefaultAffinityTTL
	}
	return p.TTL
}

// sessionBinding is where one session last succeeded: the route member
// (or plain model) and the credential that served it.
type sessionBinding struct {
	routeModelID int64
	memberID     int64
	modelID      int64
	providerID   int64
	credentialID int64
	expiresAt    time.Time
}

// affinityTable is the in-memory session binding store. Keys are hashes
// of the session identity; the raw session id is never kept. Bindings
// are deliberately not persisted: a restart re-picks, which costs one
// cold prompt cache, while a persisted table would outlive the
// credentials it points at.
type affinityTable struct {
	mu      sync.Mutex
	entries map[string]*list.Element
	// order holds keys most-recently-renewed first; eviction takes the
	// back.
	order *list.List
	now   func() time.Time
	cap   int
}

type affinityEntry struct {
	key     string
	binding sessionBinding
}

func newAffinityTable() *affinityTable {
	return &affinityTable{
		entries: map[string]*list.Element{},
		order:   list.New(),
		now:     time.Now,
		cap:     MaxAffinityBindings,
	}
}

// sessionKeyOf derives the binding key for one call, or "" when the call
// carries no session hint. The key is scoped by client key and by the
// requested model name: the same session asking for two route models
// holds two bindings instead of thrashing one, and two clients that
// happen to reuse a session id do not share a binding. Only the hash is
// ever stored.
func sessionKeyOf(modelName string, hints SessionHints) string {
	raw := hints.SessionID
	if raw == "" {
		raw = hints.PromptCacheKey
	}
	if raw == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("affinity/v1\x00" +
		strconv.FormatInt(hints.ClientKeyID, 10) + "\x00" + modelName + "\x00" + raw))
	return hex.EncodeToString(sum[:])
}

// lookup returns the live binding for key. An expired binding is dropped
// and reported as absent: expiry is the normal end of a session, not a
// failure to reselect from.
func (t *affinityTable) lookup(key string) (sessionBinding, bool) {
	if key == "" {
		return sessionBinding{}, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	el, ok := t.entries[key]
	if !ok {
		return sessionBinding{}, false
	}
	entry := el.Value.(*affinityEntry)
	if !t.now().Before(entry.binding.expiresAt) {
		t.removeLocked(el)
		return sessionBinding{}, false
	}
	return entry.binding, true
}

// bind records (or renews) the binding a successful request earned.
func (t *affinityTable) bind(key string, binding sessionBinding, ttl time.Duration) {
	if key == "" {
		return
	}
	binding.expiresAt = t.now().Add(ttl)
	t.mu.Lock()
	defer t.mu.Unlock()
	if el, ok := t.entries[key]; ok {
		el.Value.(*affinityEntry).binding = binding
		t.order.MoveToFront(el)
		return
	}
	el := t.order.PushFront(&affinityEntry{key: key, binding: binding})
	t.entries[key] = el
	for t.order.Len() > t.cap {
		t.removeLocked(t.order.Back())
	}
}

func (t *affinityTable) removeLocked(el *list.Element) {
	if el == nil {
		return
	}
	delete(t.entries, el.Value.(*affinityEntry).key)
	t.order.Remove(el)
}

// sweep drops expired bindings and returns how many went.
func (t *affinityTable) sweep() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	dropped := 0
	for el := t.order.Back(); el != nil; {
		prev := el.Prev()
		if !now.Before(el.Value.(*affinityEntry).binding.expiresAt) {
			t.removeLocked(el)
			dropped++
		}
		el = prev
	}
	return dropped
}

// len returns the number of stored bindings, expired ones included
// until they are looked up or swept.
func (t *affinityTable) len() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.entries)
}
