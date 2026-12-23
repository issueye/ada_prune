package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/learningdog1/ada_prune/internal/app"
)

// TestServeRefusesNonLoopbackWithoutToken pins the admin guardrail: the
// unauthenticated control plane must never be reachable from the network,
// so a non-loopback listener without PRUNE_ADMIN_TOKEN refuses to serve
// instead of warning and carrying on.
func TestServeRefusesNonLoopbackWithoutToken(t *testing.T) {
	a, err := app.New(app.Options{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	t.Cleanup(a.Close)

	ln, err := a.Listen("0.0.0.0", 0)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = ln.Close() }()

	err = a.Serve(ln)
	if err == nil {
		t.Fatal("Serve on 0.0.0.0 without an admin token should refuse")
	}
	if !strings.Contains(err.Error(), "PRUNE_ADMIN_TOKEN") {
		t.Fatalf("error = %v, want it to name PRUNE_ADMIN_TOKEN", err)
	}
}

// TestServeAllowsLoopbackAndTokenedNonLoopback pins the two allowed shapes:
// loopback without a token, and non-loopback with one.
func TestServeAllowsLoopbackAndTokenedNonLoopback(t *testing.T) {
	for _, tc := range []struct {
		name  string
		host  string
		token string
	}{
		{"loopback without token", "127.0.0.1", ""},
		{"non-loopback with token", "0.0.0.0", "test-admin-token"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, err := app.New(app.Options{DataDir: t.TempDir(), AdminToken: tc.token})
			if err != nil {
				t.Fatalf("app.New: %v", err)
			}
			t.Cleanup(a.Close)

			ln, err := a.Listen(tc.host, 0)
			if err != nil {
				t.Fatalf("listen: %v", err)
			}
			done := make(chan error, 1)
			go func() { done <- a.Serve(ln) }()

			// Give Serve a moment to either refuse or settle into serving.
			select {
			case err := <-done:
				t.Fatalf("Serve returned early: %v", err)
			case <-time.After(150 * time.Millisecond):
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := a.Shutdown(ctx); err != nil {
				t.Fatalf("shutdown: %v", err)
			}
			if err := <-done; err != nil {
				t.Fatalf("Serve after shutdown: %v", err)
			}
		})
	}
}

// TestCheckServeMatchesServeRefusal pins the synchronous pre-check the
// desktop shell runs before opening a window.
func TestCheckServeMatchesServeRefusal(t *testing.T) {
	a, err := app.New(app.Options{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	t.Cleanup(a.Close)

	ln, err := a.Listen("0.0.0.0", 0)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = ln.Close() }()
	if err := a.CheckServe(ln); err == nil {
		t.Fatal("CheckServe on 0.0.0.0 without a token should refuse")
	}

	loop, err := a.Listen("127.0.0.1", 0)
	if err != nil {
		t.Fatalf("listen loopback: %v", err)
	}
	defer func() { _ = loop.Close() }()
	if err := a.CheckServe(loop); err != nil {
		t.Fatalf("CheckServe on loopback: %v", err)
	}
}
