package provider

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/issueye/ada_prune/internal/gateway"
)

func TestHTTPClientForEmptyProxyGuardsBase(t *testing.T) {
	base := &http.Client{Timeout: time.Second}
	got := HTTPClientFor(base, gateway.ProviderConfig{ProxyURL: "  "})
	if got == base {
		t.Fatal("the base client must be cloned behind the guard, not handed out raw")
	}
	if got.Timeout != base.Timeout {
		t.Fatalf("timeout = %v, want the base client's", got.Timeout)
	}
	again := HTTPClientFor(base, gateway.ProviderConfig{})
	if again != got {
		t.Fatal("the same base and guard setting must reuse one client")
	}
	private := HTTPClientFor(base, gateway.ProviderConfig{AllowPrivateUpstream: true})
	if private == got {
		t.Fatal("a different guard setting must get its own client")
	}
}

func TestHTTPClientForRoutesThroughProxy(t *testing.T) {
	var requestURI string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestURI = r.RequestURI
		_, _ = io.WriteString(w, "via-proxy")
	}))
	defer proxy.Close()

	client := HTTPClientFor(&http.Client{Timeout: 5 * time.Second},
		gateway.ProviderConfig{ProxyURL: proxy.URL})
	req, err := http.NewRequest(http.MethodGet, "http://upstream.invalid/hello", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)

	if string(body) != "via-proxy" {
		t.Fatalf("body = %q, want the proxy's answer", body)
	}
	if !strings.HasPrefix(requestURI, "http://upstream.invalid/hello") {
		t.Fatalf("proxy saw %q, want the absolute target URI", requestURI)
	}
}

func TestHTTPClientForCachesPerProxyAddress(t *testing.T) {
	base := &http.Client{Timeout: time.Second}
	first := HTTPClientFor(base, gateway.ProviderConfig{ProxyURL: "http://127.0.0.1:19001"})
	again := HTTPClientFor(base, gateway.ProviderConfig{ProxyURL: "http://127.0.0.1:19001"})
	if first != again {
		t.Fatal("the same proxy address must reuse one client")
	}
	other := HTTPClientFor(base, gateway.ProviderConfig{ProxyURL: "http://127.0.0.1:19002"})
	if other == first {
		t.Fatal("a different proxy address must get its own client")
	}
}

// TestGuardBlocksPrivateUpstreamUnlessAllowed covers the LAN switch: the
// same loopback upstream is refused by default and reachable once the
// provider opts in.
func TestGuardBlocksPrivateUpstreamUnlessAllowed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "local-model")
	}))
	defer srv.Close()

	blocked := GuardClient(&http.Client{Timeout: 5 * time.Second}, false)
	if _, err := blocked.Get(srv.URL); !errors.Is(err, ErrUpstreamBlocked) {
		t.Fatalf("loopback without opt-in: err = %v, want ErrUpstreamBlocked", err)
	}

	allowed := GuardClient(&http.Client{Timeout: 5 * time.Second}, true)
	resp, err := allowed.Get(srv.URL)
	if err != nil {
		t.Fatalf("loopback with opt-in: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "local-model" {
		t.Fatalf("body = %q", body)
	}
}

// TestGuardBlocksMetadataAlways: the metadata endpoint stays refused even
// with the private-upstream switch on, and no dial is attempted.
func TestGuardBlocksMetadataAlways(t *testing.T) {
	for _, allow := range []bool{false, true} {
		client := GuardClient(&http.Client{Timeout: time.Second}, allow)
		for _, target := range []string{
			"http://169.254.169.254/latest/meta-data/",
			"http://[fd00:ec2::254]/",
			"http://100.100.100.200/",
			"http://metadata.google.internal/computeMetadata/v1/",
		} {
			if _, err := client.Get(target); !errors.Is(err, ErrUpstreamBlocked) {
				t.Fatalf("allow=%t %s: err = %v, want ErrUpstreamBlocked", allow, target, err)
			}
		}
	}
}

// TestGuardRedirectDoesNotCarryAuthCrossHost: a cross-host redirect is not
// followed at all, so Authorization / x-api-key / custom headers never reach
// the second host; the 3xx surfaces to the caller.
func TestGuardRedirectDoesNotCarryAuthCrossHost(t *testing.T) {
	var leaked http.Header
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked = r.Header.Clone()
		_, _ = io.WriteString(w, "second")
	}))
	defer second.Close()
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, second.URL+"/target", http.StatusFound)
	}))
	defer first.Close()

	client := GuardClient(&http.Client{Timeout: 5 * time.Second}, true)
	req, err := http.NewRequest(http.MethodGet, first.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer secret")
	req.Header.Set("x-api-key", "secret")
	req.Header.Set("x-custom-auth", "secret")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want the 302 surfaced unfollowed", resp.StatusCode)
	}
	if leaked != nil {
		t.Fatalf("second host was contacted with headers %v", leaked)
	}
}

// TestGuardRedirectSameHostGetFollowed: same-host GET redirects still work
// (model-list endpoints behind a path redirect), Cookie is stripped.
func TestGuardRedirectSameHostGetFollowed(t *testing.T) {
	var cookie string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/old" {
			http.Redirect(w, r, "/new", http.StatusMovedPermanently)
			return
		}
		cookie = r.Header.Get("Cookie")
		_, _ = io.WriteString(w, "landed")
	}))
	defer srv.Close()

	client := GuardClient(&http.Client{Timeout: 5 * time.Second}, true)
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/old", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", "session=secret")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "landed" {
		t.Fatalf("body = %q, want the redirect followed", body)
	}
	if cookie != "" {
		t.Fatalf("cookie forwarded across redirect: %q", cookie)
	}
}

// TestGuardRedirectPostNotFollowed: a POST 3xx is surfaced, never replayed.
func TestGuardRedirectPostNotFollowed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/generate" {
			http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
			return
		}
		t.Errorf("redirect target hit with %s", r.Method)
	}))
	defer srv.Close()

	client := GuardClient(&http.Client{Timeout: 5 * time.Second}, true)
	resp, err := client.Post(srv.URL+"/generate", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("status = %d, want the 307 surfaced", resp.StatusCode)
	}
}
