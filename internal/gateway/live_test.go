package gateway

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/learningdog1/ada_prune/internal/gateway/ir"
	"github.com/learningdog1/ada_prune/internal/logging"
)

// TestLiveRegistryRegisterSnapshotUnregister: a snapshot lists the calls
// still registered, oldest first, and unregistering removes exactly its own
// call — twice is harmless.
func TestLiveRegistryRegisterSnapshotUnregister(t *testing.T) {
	var reg liveRegistry
	base := time.Date(2026, 12, 24, 14, 0, 0, 0, time.Local)
	doneB := reg.register(LiveCall{Model: "b", Provider: "p2", StartedAt: base.Add(time.Second), Stream: true})
	doneA := reg.register(LiveCall{Model: "a", Provider: "p1", StartedAt: base})

	got := reg.snapshot()
	if len(got) != 2 || got[0].Model != "a" || got[1].Model != "b" || !got[1].Stream {
		t.Fatalf("snapshot = %+v, want [a b(stream)] oldest first", got)
	}
	doneA()
	doneA() // idempotent: must not drop b
	got = reg.snapshot()
	if len(got) != 1 || got[0].Model != "b" {
		t.Fatalf("after unregister a: %+v, want [b]", got)
	}
	doneB()
	if got := reg.snapshot(); len(got) != 0 {
		t.Fatalf("after unregister all: %+v, want empty", got)
	}
}

// TestLiveRegistryConcurrentSnapshots hammers register/snapshot/unregister
// from many goroutines; run with -race it proves the book is safe for the
// data plane's parallel calls and the mini window's 1s poll.
func TestLiveRegistryConcurrentSnapshots(t *testing.T) {
	var reg liveRegistry
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				done := reg.register(LiveCall{
					Model:     fmt.Sprintf("m%d", g),
					Provider:  "p",
					StartedAt: time.Now(),
				})
				_ = reg.snapshot()
				done()
			}
		}(g)
	}
	wg.Wait()
	if got := reg.snapshot(); len(got) != 0 {
		t.Fatalf("registry leaked %d calls", len(got))
	}
}

// blockingAdapter parks inside Do until released, so a test can observe the
// call while it is genuinely in flight.
type blockingAdapter struct {
	scriptedAdapter
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (a *blockingAdapter) Do(ctx context.Context, in *InvokeRequest) (*http.Response, error) {
	a.once.Do(func() { close(a.entered) })
	select {
	case <-a.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return a.scriptedAdapter.Do(ctx, in)
}

// TestRelayLiveCallsDuringAndAfterCall: the call is visible — public model
// name, provider, stream flag — while the upstream exchange runs, and gone
// once it ends, on the success exit and on the invoke-failure exit alike.
func TestRelayLiveCallsDuringAndAfterCall(t *testing.T) {
	adapter := &blockingAdapter{
		scriptedAdapter: scriptedAdapter{script: map[int64]int{11: 200}},
		entered:         make(chan struct{}),
		release:         make(chan struct{}),
	}
	catalog := &mapCatalog{candidates: []Candidate{member(1, 1, 1, "")}, credentials: credsFor(1)}
	relay := NewRelay(NewRouter(catalog, fakeResolver{adapter: adapter}),
		&fakeRecorder{}, logging.New("", logging.ParseLevel("error")), DefaultLimits())

	done := make(chan bool, 1)
	go func() {
		rec := httptest.NewRecorder()
		done <- relay.Call(context.Background(), CallRequest{
			Inbound:  ir.ProtoOpenAIChat,
			Body:     []byte(`{"model":"m","stream":true,"messages":[{"role":"user","content":"hi"}]}`),
			Endpoint: "/v1/chat/completions", Writer: rec,
		})
	}()
	<-adapter.entered
	live := relay.LiveCalls()
	if len(live) != 1 || live[0].Model != "m" || live[0].Provider != "p" || !live[0].Stream {
		t.Fatalf("LiveCalls during call = %+v, want one m/p stream call", live)
	}
	if live[0].StartedAt.IsZero() {
		t.Fatal("LiveCall.StartedAt is zero")
	}
	close(adapter.release)
	if ok := <-done; !ok {
		t.Fatal("streaming call failed")
	}
	if live := relay.LiveCalls(); len(live) != 0 {
		t.Fatalf("LiveCalls after call = %+v, want empty", live)
	}

	// Invoke failure (transport error on both credentials' first try ends
	// the request) also unregisters.
	failing := &scriptedAdapter{script: map[int64]int{11: -1, 12: -1}}
	relay2, _, _, _ := attemptsRelay(failing)
	callAttempts(relay2, SessionHints{})
	if live := relay2.LiveCalls(); len(live) != 0 {
		t.Fatalf("LiveCalls after failed call = %+v, want empty", live)
	}
}
