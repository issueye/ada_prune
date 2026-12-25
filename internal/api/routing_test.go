package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/issueye/ada_prune/internal/app"
)

// postWithHeaders is postJSON with extra request headers, for session
// affinity clues.
func postWithHeaders(t *testing.T, s socket, path string, body map[string]any, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, s.server.URL+path, bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.key)
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	resp, err := s.server.Client().Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	out, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp, out
}

// weightedSocket builds two providers with one model each behind a
// weighted route model, returning the socket and both upstreams.
func weightedSocket(t *testing.T, weightA, weightB int) (socket, *upstream, *upstream) {
	t.Helper()
	upA, upB := newUpstream(t), newUpstream(t)
	_, srv := newServer(t, app.Options{})

	member := func(name, url, secret string) int64 {
		status, provider := adminCall(t, srv, http.MethodPost, "/admin/api/providers", map[string]any{
			"name": name, "kind": "command_code", "baseUrl": url, "allowPrivateUpstream": true,
		})
		if status != http.StatusCreated {
			t.Fatalf("create provider %s: %d %v", name, status, provider)
		}
		providerID := int64(provider["id"].(float64))
		if status, body := adminCall(t, srv, http.MethodPost, "/admin/api/credentials", map[string]any{
			"providerId": providerID, "name": "main", "secret": secret,
		}); status != http.StatusCreated {
			t.Fatalf("create credential %s: %d %v", name, status, body)
		}
		status, model := adminCall(t, srv, http.MethodPost, "/admin/api/models", map[string]any{
			"providerId": providerID, "displayName": name + " Model",
			"publicName": name + "-model", "upstreamName": "stub/upstream",
			"upstreamProtocol": "vendor_native", "supportsVision": true,
		})
		if status != http.StatusCreated {
			t.Fatalf("create model %s: %d %v", name, status, model)
		}
		return int64(model["id"].(float64))
	}
	modelA := member("Alpha", upA.URL, "user_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	modelB := member("Beta", upB.URL, "user_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")

	status, route := adminCall(t, srv, http.MethodPost, "/admin/api/route-models", map[string]any{
		"name": "weighted-route", "strategy": "weighted",
		"members": []map[string]any{
			{"modelId": modelA, "priority": 2, "weight": weightA},
			{"modelId": modelB, "priority": 1, "weight": weightB},
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("create route model: %d %v", status, route)
	}
	// The member rows carry the provider weight the effective weight
	// multiplies by.
	members := route["members"].([]any)
	if members[0].(map[string]any)["providerWeight"] == nil {
		t.Fatalf("route members lack providerWeight: %v", route)
	}

	status, key := adminCall(t, srv, http.MethodPost, "/admin/api/client-keys", map[string]any{
		"name": "test-key",
	})
	if status != http.StatusCreated {
		t.Fatalf("create key: %d %v", status, key)
	}
	return socket{server: srv, key: key["token"].(string), model: "weighted-route"}, upA, upB
}

// TestWeightedRouteDistributes: weights 3:1 over eight hint-less
// requests land six on Alpha and two on Beta, interleaved.
func TestWeightedRouteDistributes(t *testing.T) {
	s, upA, upB := weightedSocket(t, 3, 1)
	for i := 0; i < 8; i++ {
		resp, body := postJSON(t, s, "/v1/chat/completions", map[string]any{
			"model":    s.model,
			"messages": []map[string]any{{"role": "user", "content": "hi"}},
		})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("request %d: %d %s", i, resp.StatusCode, body)
		}
	}
	if got := len(upA.callSecrets()); got != 6 {
		t.Fatalf("Alpha calls = %d, want 6 (Beta %d)", got, len(upB.callSecrets()))
	}
	if got := len(upB.callSecrets()); got != 2 {
		t.Fatalf("Beta calls = %d, want 2", got)
	}
}

// TestSessionAffinitySticksMember: one session stays on its first
// member across requests that would otherwise alternate; turning
// affinity off in settings releases it.
func TestSessionAffinitySticksMember(t *testing.T) {
	s, upA, upB := weightedSocket(t, 1, 1)
	body := map[string]any{
		"model":    s.model,
		"messages": []map[string]any{{"role": "user", "content": "hi"}},
	}
	headers := map[string]string{"x-session-id": "sess-sticky-1"}
	for i := 0; i < 4; i++ {
		resp, out := postWithHeaders(t, s, "/v1/chat/completions", body, headers)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("sticky request %d: %d %s", i, resp.StatusCode, out)
		}
	}
	a, b := len(upA.callSecrets()), len(upB.callSecrets())
	if !((a == 4 && b == 0) || (a == 0 && b == 4)) {
		t.Fatalf("session spread across members: Alpha %d Beta %d", a, b)
	}

	// prompt_cache_key in the body is a session clue too.
	keyed := map[string]any{
		"model": s.model, "prompt_cache_key": "cache-key-1",
		"messages": []map[string]any{{"role": "user", "content": "hi"}},
	}
	for i := 0; i < 2; i++ {
		resp, out := postJSON(t, s, "/v1/chat/completions", keyed)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("keyed request %d: %d %s", i, resp.StatusCode, out)
		}
	}
	a2, b2 := len(upA.callSecrets())-a, len(upB.callSecrets())-b
	if !((a2 == 2 && b2 == 0) || (a2 == 0 && b2 == 2)) {
		t.Fatalf("prompt_cache_key session spread: Alpha +%d Beta +%d", a2, b2)
	}
}

// TestAttemptsInLogsAPI: a quota rotation's log row carries both
// attempts, and the payload contains neither credential secret.
func TestAttemptsInLogsAPI(t *testing.T) {
	up := newUpstream(t)
	s := newSocket(t, up.URL)
	const main = "user_0123456789abcdef0123456789abcdef"
	const second = "user_fedcba9876543210fedcba9876543210"
	if status, body := adminCall(t, s.server, http.MethodPost, "/admin/api/credentials", map[string]any{
		"providerId": 1, "name": "backup", "secret": second,
	}); status != http.StatusCreated {
		t.Fatalf("create backup credential: %d %v", status, body)
	}
	up.reject(main)
	resp, body := postJSON(t, s, "/v1/chat/completions", map[string]any{
		"model":    s.model,
		"messages": []map[string]any{{"role": "user", "content": "hi"}},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body = %s", resp.StatusCode, body)
	}

	// Recording is asynchronous; poll the logs API for the row.
	var rows []any
	deadline := time.Now().Add(5 * time.Second)
	for {
		status, logs := adminCall(t, s.server, http.MethodGet, "/admin/api/logs?limit=5", nil)
		if status != http.StatusOK {
			t.Fatalf("logs: %d %v", status, logs)
		}
		rows, _ = logs["rows"].([]any)
		if len(rows) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("request was never recorded")
		}
		time.Sleep(10 * time.Millisecond)
	}
	raw, _ := json.Marshal(rows)
	if strings.Contains(string(raw), main) || strings.Contains(string(raw), second) {
		t.Fatalf("logs payload leaks a credential secret: %s", raw)
	}
	row := rows[0].(map[string]any)
	attempts, _ := row["attempts"].([]any)
	if len(attempts) != 2 {
		t.Fatalf("attempts = %v, want 2", row["attempts"])
	}
	first := attempts[0].(map[string]any)
	secondAttempt := attempts[1].(map[string]any)
	if first["outcome"] != "quota_credit" || first["rotated"] != true ||
		first["statusCode"].(float64) != 402 {
		t.Fatalf("first attempt = %v", first)
	}
	if secondAttempt["outcome"] != "success" || secondAttempt["seq"].(float64) != 2 {
		t.Fatalf("second attempt = %v", secondAttempt)
	}
}

// TestRoutingSettingsOverHTTP: defaults are on/60, a partial patch
// keeps the other field, and a bad TTL is a fielded 400.
func TestRoutingSettingsOverHTTP(t *testing.T) {
	_, srv := newServer(t, app.Options{})

	status, settings := adminCall(t, srv, http.MethodGet, "/admin/api/settings", nil)
	if status != http.StatusOK {
		t.Fatalf("settings: %d %v", status, settings)
	}
	routing, _ := settings["routing"].(map[string]any)
	if routing["sessionAffinity"] != true || routing["sessionTtlMinutes"].(float64) != 60 {
		t.Fatalf("routing defaults = %v", routing)
	}

	status, body := adminCall(t, srv, http.MethodPut, "/admin/api/settings", map[string]any{
		"routing": map[string]any{"sessionTtlMinutes": 0},
	})
	if status != http.StatusBadRequest || body["field"] != "routing" {
		t.Fatalf("bad TTL: %d %v, want fielded 400", status, body)
	}

	status, body = adminCall(t, srv, http.MethodPut, "/admin/api/settings", map[string]any{
		"routing": map[string]any{"sessionAffinity": false},
	})
	if status != http.StatusOK {
		t.Fatalf("toggle affinity: %d %v", status, body)
	}
	status, settings = adminCall(t, srv, http.MethodGet, "/admin/api/settings", nil)
	routing, _ = settings["routing"].(map[string]any)
	if routing["sessionAffinity"] != false || routing["sessionTtlMinutes"].(float64) != 60 {
		t.Fatalf("routing after partial patch = %v", routing)
	}
}
