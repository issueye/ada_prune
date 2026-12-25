package provider

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/issueye/ada_prune/internal/gateway"
)

// proxyClients caches one client per proxy address, so repeated requests share a
// connection pool instead of dialing a fresh transport for every call.
var proxyClients sync.Map // map[string]*http.Client

// guardedClients caches the guarded clone of a base client per allow-private
// setting, so the no-proxy path also shares one connection pool.
var guardedClients sync.Map // map[guardKey]*http.Client

type guardKey struct {
	base         *http.Client
	allowPrivate bool
}

// ErrUpstreamBlocked means the SSRF guard refused an upstream address: a cloud
// metadata endpoint always, a private/loopback address unless the provider
// explicitly allows private upstreams.
var ErrUpstreamBlocked = errors.New("provider: upstream address blocked by SSRF guard")

// metadataIPs are cloud instance-metadata endpoints. They are never a
// legitimate AI upstream, so no provider switch opens them.
var metadataIPs = map[netip.Addr]bool{
	netip.MustParseAddr("169.254.169.254"): true, // AWS / Azure / GCP / OpenStack
	netip.MustParseAddr("fd00:ec2::254"):   true, // AWS IPv6
	netip.MustParseAddr("100.100.100.200"): true, // Alibaba Cloud
}

// metadataHosts are metadata hostnames that must never be dialed upstream.
var metadataHosts = map[string]bool{
	"metadata.google.internal": true,
	"metadata.goog":            true,
}

// HTTPClientFor returns the guarded client an adapter should use for a
// provider: the base client (guarded) when the provider sets no proxy,
// otherwise a client that routes through that proxy. The cache is keyed by
// the proxy address, so an edited proxy URL takes effect on the next request
// without a restart.
func HTTPClientFor(base *http.Client, p gateway.ProviderConfig) *http.Client {
	proxy := strings.TrimSpace(p.ProxyURL)
	if proxy == "" {
		if base == nil {
			base = http.DefaultClient
		}
		key := guardKey{base: base, allowPrivate: p.AllowPrivateUpstream}
		if cached, ok := guardedClients.Load(key); ok {
			return cached.(*http.Client)
		}
		client := GuardClient(base, p.AllowPrivateUpstream)
		actual, _ := guardedClients.LoadOrStore(key, client)
		return actual.(*http.Client)
	}
	timeout := time.Duration(0)
	if base != nil {
		timeout = base.Timeout
	}
	// The timeout and the SSRF setting are part of the key: two providers may
	// share one proxy address but expect different deadlines or guards.
	key := fmt.Sprintf("%s\x00%s\x00%t", proxy, timeout, p.AllowPrivateUpstream)
	if cached, ok := proxyClients.Load(key); ok {
		return cached.(*http.Client)
	}

	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
	if parsed, err := url.Parse(proxy); err == nil {
		transport.Proxy = http.ProxyURL(parsed)
	}

	client := GuardClient(&http.Client{Transport: transport, Timeout: timeout}, p.AllowPrivateUpstream)
	actual, _ := proxyClients.LoadOrStore(key, client)
	return actual.(*http.Client)
}

// GuardClient clones base and installs the outbound safety policy every
// upstream call runs under (P35):
//
//   - Redirects are followed only for same-host GET/HEAD, at most five hops,
//     with Cookie stripped. A cross-host or non-GET 3xx is returned to the
//     caller as-is, so Authorization, x-api-key and custom extra headers can
//     never be carried to another host by a redirect.
//   - Cloud metadata addresses are always refused. Loopback/private/
//     link-local targets are refused unless allowPrivate is set (the
//     provider's explicit switch for local/LAN model servers). Hostnames are
//     checked at dial time against their resolved addresses and the
//     validated address is dialed directly, so a rebinding answer cannot
//     swap in a private address after the check. When a proxy carries the
//     request the proxy resolves the target, so only literal addresses and
//     metadata hostnames can be checked locally; the proxy itself is
//     operator-configured and may legitimately be on the LAN.
func GuardClient(base *http.Client, allowPrivate bool) *http.Client {
	if base == nil {
		base = http.DefaultClient
	}
	client := *base
	client.CheckRedirect = redirectPolicy
	transport := base.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	if t, ok := transport.(*http.Transport); ok {
		clone := t.Clone()
		origDial := clone.DialContext
		if origDial == nil {
			origDial = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext
		}
		clone.DialContext = guardedDial(origDial, allowPrivate)
		// DialTLSContext would bypass the guarded dialer; drop it so TLS
		// goes through DialContext plus the transport's own handshake.
		clone.DialTLSContext = nil
		transport = clone
	}
	client.Transport = &guardTransport{next: transport, allowPrivate: allowPrivate}
	return &client
}

// redirectPolicy implements the redirect half of GuardClient.
func redirectPolicy(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("provider: stopped after 5 redirects")
	}
	orig := via[0]
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		return http.ErrUseLastResponse
	}
	if !strings.EqualFold(req.URL.Host, orig.URL.Host) {
		return http.ErrUseLastResponse
	}
	if orig.URL.Scheme == "https" && req.URL.Scheme != "https" {
		return http.ErrUseLastResponse
	}
	req.Header.Del("Cookie")
	return nil
}

type guardCtxKey struct{}

// guardTransport checks the request URL before the transport sees it and
// marks the target host in the context so the dialer knows which dials are
// the upstream itself (versus a proxy hop).
type guardTransport struct {
	next         http.RoundTripper
	allowPrivate bool
}

func (g *guardTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	host := req.URL.Hostname()
	if err := checkLiteralHost(host, g.allowPrivate); err != nil {
		return nil, err
	}
	ctx := context.WithValue(req.Context(), guardCtxKey{}, strings.ToLower(host))
	return g.next.RoundTrip(req.WithContext(ctx))
}

// checkLiteralHost refuses metadata hostnames always and private literal
// addresses unless allowed. Non-literal hostnames pass here; the dialer
// validates their resolved addresses.
func checkLiteralHost(host string, allowPrivate bool) error {
	lower := strings.ToLower(strings.TrimSuffix(host, "."))
	if metadataHosts[lower] {
		return fmt.Errorf("%w: %s is a cloud metadata endpoint", ErrUpstreamBlocked, host)
	}
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") {
		if allowPrivate {
			return nil
		}
		return fmt.Errorf("%w: %s is loopback and the provider does not allow private upstreams", ErrUpstreamBlocked, host)
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return checkAddr(addr, allowPrivate)
	}
	return nil
}

// checkAddr classifies one resolved address.
func checkAddr(addr netip.Addr, allowPrivate bool) error {
	addr = addr.Unmap()
	if metadataIPs[addr] {
		return fmt.Errorf("%w: %s is a cloud metadata endpoint", ErrUpstreamBlocked, addr)
	}
	if allowPrivate {
		return nil
	}
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsUnspecified() || addr.IsMulticast() {
		return fmt.Errorf("%w: %s is not a public address and the provider does not allow private upstreams", ErrUpstreamBlocked, addr)
	}
	return nil
}

// IsPrivateHost reports whether a URL host is a private/loopback literal or
// localhost. The control plane uses it to reject a private BaseURL at save
// time when the provider has not opted in; hostname resolution is left to
// the dial guard.
func IsPrivateHost(host string) bool {
	lower := strings.ToLower(strings.TrimSuffix(host, "."))
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsUnspecified()
}

// IsMetadataHost reports whether a URL host is a cloud metadata endpoint,
// which is refused even when private upstreams are allowed.
func IsMetadataHost(host string) bool {
	lower := strings.ToLower(strings.TrimSuffix(host, "."))
	if metadataHosts[lower] {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && metadataIPs[addr.Unmap()]
}

// guardedDial validates the upstream's resolved addresses and dials a
// validated address directly. Dials to any other host (a proxy hop) pass
// through untouched: the proxy address is operator configuration, and the
// target was already literal-checked by guardTransport.
func guardedDial(orig func(ctx context.Context, network, addr string) (net.Conn, error), allowPrivate bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return orig(ctx, network, addr)
		}
		target, _ := ctx.Value(guardCtxKey{}).(string)
		if target == "" || !strings.EqualFold(host, target) {
			return orig(ctx, network, addr)
		}
		if literal, err := netip.ParseAddr(host); err == nil {
			if err := checkAddr(literal, allowPrivate); err != nil {
				return nil, err
			}
			return orig(ctx, network, addr)
		}
		if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
			if err := checkLiteralHost(host, allowPrivate); err != nil {
				return nil, err
			}
			return orig(ctx, network, addr)
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("provider: no addresses for %s", host)
		}
		// Any blocked answer blocks the dial: a mixed public/private answer
		// is exactly what a rebinding attack looks like.
		for _, ip := range ips {
			if addr, ok := netip.AddrFromSlice(ip.IP); ok {
				if err := checkAddr(addr, allowPrivate); err != nil {
					return nil, err
				}
			}
		}
		var lastErr error
		for _, ip := range ips {
			conn, err := orig(ctx, network, net.JoinHostPort(ip.IP.String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		return nil, lastErr
	}
}
