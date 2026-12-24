package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/learningdog1/ada_prune/internal/app"
)

func postAdminJSON(t *testing.T, url, body string) (int, []byte) {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, raw
}

// Contract (docs/05 §2.10): dry-run placeholders are stable across
// calls (persistent salt), POST reset-salt rotates them, and no
// response carries salt material.
func TestPrivacySaltContract(t *testing.T) {
	_, srv := newServer(t, app.Options{})
	dryRun := func() string {
		code, raw := postAdminJSON(t, srv.URL+"/admin/api/privacy/dry-run",
			`{"text":"联系 alice@corp.com"}`)
		if code != http.StatusOK {
			t.Fatalf("dry-run status = %d: %s", code, raw)
		}
		if strings.Contains(string(raw), "salt") {
			t.Fatalf("dry-run response mentions salt: %s", raw)
		}
		var out struct {
			Preview string `json:"preview"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out.Preview
	}

	first := dryRun()
	if second := dryRun(); second != first {
		t.Errorf("dry-run placeholders unstable:\n%q\n%q", first, second)
	}

	code, raw := postAdminJSON(t, srv.URL+"/admin/api/privacy/reset-salt", `{}`)
	if code != http.StatusOK {
		t.Fatalf("reset-salt status = %d: %s", code, raw)
	}
	var reset struct {
		Reset bool `json:"reset"`
	}
	if err := json.Unmarshal(raw, &reset); err != nil || !reset.Reset {
		t.Fatalf("reset-salt body = %s err=%v", raw, err)
	}
	if after := dryRun(); after == first {
		t.Error("placeholders unchanged after reset-salt")
	}
}
