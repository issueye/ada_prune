package admin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/learningdog1/ada_prune/internal/config"
	"github.com/learningdog1/ada_prune/internal/gateway/privacy"
	"github.com/learningdog1/ada_prune/internal/secretbox"
	"github.com/learningdog1/ada_prune/internal/store"
)

func newPrivacyTestService(t *testing.T) (*Service, *store.Store) {
	t.Helper()
	cfg, err := config.Open(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	box, err := secretbox.FromKey(make([]byte, secretbox.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	st := store.OpenMemory(box)
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return New(Deps{Cfg: cfg, Store: st}), st
}

// The dry-run preview uses the persistent salt: stable across calls and
// identical to what a real session produces; rotating the salt changes
// every placeholder. Neither preview nor export carries the salt.
func TestPrivacyDryRunSaltStabilityAndExport(t *testing.T) {
	svc, st := newPrivacyTestService(t)
	ctx := context.Background()
	text := `联系 alice@corp.com，文件 E:\codes\ada_work\main.go`

	first, err := svc.PrivacyDryRun(ctx, text, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.PrivacyDryRun(ctx, text, nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.Preview != second.Preview {
		t.Errorf("dry-run placeholders unstable:\n%q\n%q", first.Preview, second.Preview)
	}

	salt, err := st.PrivacySalt()
	if err != nil {
		t.Fatal(err)
	}
	want, _, err := privacy.DryRun(privacy.DefaultPolicy(), text, salt)
	if err != nil {
		t.Fatal(err)
	}
	if first.Preview != want {
		t.Errorf("dry-run differs from real session:\n%q\n%q", first.Preview, want)
	}

	bundle, err := svc.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{
		"privacy_placeholder_salt",
		base64.StdEncoding.EncodeToString(salt),
	} {
		if strings.Contains(string(raw), leak) || strings.Contains(first.Preview, leak) {
			t.Errorf("salt material leaked: %q", leak)
		}
	}

	reset, err := svc.ResetPrivacySalt(ctx)
	if err != nil || !reset.Reset {
		t.Fatalf("reset: %+v %v", reset, err)
	}
	after, err := svc.PrivacyDryRun(ctx, text, nil)
	if err != nil {
		t.Fatal(err)
	}
	if after.Preview == first.Preview {
		t.Error("placeholders unchanged after salt reset")
	}
}
