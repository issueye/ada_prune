package gateway

import (
	"sort"
	"sync"
	"time"
)

// LiveCall is one data-plane call that is currently being served: the public
// model name the client asked for (for a route model, the member model that
// was actually picked), the provider serving it, when the upstream exchange
// began and whether it streams. It carries no request content, so a desktop
// overlay can show it without touching the log's privacy rules.
type LiveCall struct {
	Model     string
	Provider  string
	StartedAt time.Time
	Stream    bool
}

// liveRegistry is the relay's in-flight book: Call registers a call just
// before invoking the upstream and unregisters it on every exit (invoke
// failure, stream end, buffered answer, client disconnect), so a snapshot is
// exactly the set of calls still occupying an upstream.
type liveRegistry struct {
	mu    sync.Mutex
	next  uint64
	calls map[uint64]LiveCall
}

// register files one call and returns its unregister function. The returned
// function is idempotent: a deferred call plus an explicit one cannot
// unregister a later call that reused the slot.
func (g *liveRegistry) register(call LiveCall) func() {
	g.mu.Lock()
	if g.calls == nil {
		g.calls = map[uint64]LiveCall{}
	}
	g.next++
	id := g.next
	g.calls[id] = call
	g.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			g.mu.Lock()
			delete(g.calls, id)
			g.mu.Unlock()
		})
	}
}

// snapshot returns the in-flight calls, oldest first, as a copy the caller
// may keep while calls come and go.
func (g *liveRegistry) snapshot() []LiveCall {
	g.mu.Lock()
	out := make([]LiveCall, 0, len(g.calls))
	for _, call := range g.calls {
		out = append(out, call)
	}
	g.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if !out[i].StartedAt.Equal(out[j].StartedAt) {
			return out[i].StartedAt.Before(out[j].StartedAt)
		}
		if out[i].Model != out[j].Model {
			return out[i].Model < out[j].Model
		}
		return out[i].Provider < out[j].Provider
	})
	return out
}

// LiveCalls returns the calls the relay is serving right now, oldest first.
// It is the desktop mini window's "正在调用" source; the HTTP contract does
// not expose it.
func (r *Relay) LiveCalls() []LiveCall {
	if r == nil || r.live == nil {
		return nil
	}
	return r.live.snapshot()
}
