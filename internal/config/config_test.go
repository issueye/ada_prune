package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func openTemp(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return s
}

func TestFirstRunWritesDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("config.json was not created: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var file map[string]any
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("defaults are not valid JSON: %v", err)
	}
	if got := file["port"]; got != float64(3050) {
		t.Fatalf("default port = %v, want 3050", got)
	}
	if s.Get().Host != "127.0.0.1" {
		t.Fatalf("default host = %q", s.Get().Host)
	}
}

func TestHostAndPortArePinnedByEnv(t *testing.T) {
	t.Setenv("PRUNE_PORT", "4111")
	t.Setenv("PRUNE_HOST", "0.0.0.0")

	s := openTemp(t)
	if got := s.Get().Port; got != 4111 {
		t.Fatalf("port = %d, want the env value 4111", got)
	}
	if got := s.Get().Host; got != "0.0.0.0" {
		t.Fatalf("host = %q, want the env value", got)
	}

	pinned := s.PinnedKeys()
	if !contains(pinned, "port") || !contains(pinned, "host") {
		t.Fatalf("pinned keys = %v, want port and host", pinned)
	}

	// A save that disagrees with the environment is reported and dropped.
	res, err := s.Save(map[string]any{"port": 9999})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if !contains(res.Ignored, "port") {
		t.Fatalf("ignored = %v, want port", res.Ignored)
	}
	if got := s.Get().Port; got != 4111 {
		t.Fatalf("port after save = %d, want 4111", got)
	}
}

func TestSavePersistsAndReloads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	res, err := s.Save(map[string]any{
		"logLevel":       "debug",
		"allowAnonymous": true,
	})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if len(res.RestartRequired) != 0 {
		t.Fatalf("unexpected restart requirement: %v", res.RestartRequired)
	}

	// A second store must see the values, which proves they reached the file.
	again, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got := again.Get()
	if got.LogLevel != "debug" || !got.AllowAnonymous {
		t.Fatalf("reloaded snapshot = %+v", got)
	}
}

func TestSaveReportsRestartForStartupOnlyKeys(t *testing.T) {
	s := openTemp(t)
	res, err := s.Save(map[string]any{
		"maxBodyMB":          64,
		"maxInflight":        7,
		"keepAliveTimeoutMs": 30_000,
	})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	for _, key := range []string{"maxBodyMB", "maxInflight", "keepAliveTimeoutMs"} {
		if !contains(res.RestartRequired, key) {
			t.Errorf("restartRequired = %v, want %s", res.RestartRequired, key)
		}
	}

	// The values are still persisted; only their activation waits for a restart.
	got := s.Get()
	if got.MaxBodyMB != 64 || got.MaxInflight != 7 || got.KeepAliveTimeoutMs != 30_000 {
		t.Fatalf("saved snapshot = %+v", got)
	}
}

func TestRefreshIntervalsArePinnedByEnv(t *testing.T) {
	t.Setenv("PRUNE_MODEL_REFRESH_MS", "1234")
	t.Setenv("PRUNE_ACCOUNT_USAGE_REFRESH_MS", "2345")
	t.Setenv("PRUNE_DRIFT_CHECK_MS", "3456")

	s := openTemp(t)
	got := s.Get()
	if got.ModelRefreshIntervalMs != 1234 || got.AccountUsageRefreshMs != 2345 || got.DriftCheckIntervalMs != 3456 {
		t.Fatalf("env overrides not applied: %+v", got)
	}
	pinned := s.PinnedKeys()
	for _, key := range []string{"modelRefreshIntervalMs", "accountUsageRefreshMs", "driftCheckIntervalMs"} {
		if !contains(pinned, key) {
			t.Errorf("pinned keys = %v, want %s", pinned, key)
		}
	}

	res, err := s.Save(map[string]any{"modelRefreshIntervalMs": 9999})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if !contains(res.Ignored, "modelRefreshIntervalMs") {
		t.Fatalf("ignored = %v, want modelRefreshIntervalMs", res.Ignored)
	}
	if got := s.Get().ModelRefreshIntervalMs; got != 1234 {
		t.Fatalf("modelRefreshIntervalMs = %d, want the env value 1234", got)
	}
}

func TestSaveReportsRestartForPortChange(t *testing.T) {
	s := openTemp(t)
	res, err := s.Save(map[string]any{"port": 4555})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if !contains(res.RestartRequired, "port") {
		t.Fatalf("restartRequired = %v, want port", res.RestartRequired)
	}
}

func TestUnknownKeysArePreserved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	seed := `{"port":3050,"customFlag":"keep-me"}`
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := s.Save(map[string]any{"logLevel": "warn"}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var file map[string]any
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if file["customFlag"] != "keep-me" {
		t.Fatalf("unknown key was dropped: %v", file["customFlag"])
	}
}

func TestSaveIgnoresReadOnlyAndUnknownKeys(t *testing.T) {
	s := openTemp(t)
	res, err := s.Save(map[string]any{"notARealKey": 1, "port": 3051})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if _, ok := res.Saved["notARealKey"]; ok {
		t.Fatal("unknown key was reported as saved")
	}
	if got := s.Get().Port; got != 3051 {
		t.Fatalf("port = %d, want 3051", got)
	}
}

func TestValidate(t *testing.T) {
	base := Defaults()
	if err := base.Validate(); err != nil {
		t.Fatalf("defaults do not validate: %v", err)
	}

	cases := map[string]func(*Snapshot){
		"port":        func(s *Snapshot) { s.Port = 0 },
		"host":        func(s *Snapshot) { s.Host = "  " },
		"maxBodyMB":   func(s *Snapshot) { s.MaxBodyMB = 0 },
		"streamIdle":  func(s *Snapshot) { s.StreamIdleMs = 0 },
		"nonStream":   func(s *Snapshot) { s.NonStreamIdleMs = 0 },
		"maxInflight": func(s *Snapshot) { s.MaxInflight = -1 },
		"keepAlive":   func(s *Snapshot) { s.KeepAliveTimeoutMs = 0 },
		"retention":   func(s *Snapshot) { s.LogRetentionDays = 0 },
	}
	for name, mutate := range cases {
		s := base
		mutate(&s)
		if err := s.Validate(); err == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}
}

func TestFileViewHidesNothing(t *testing.T) {
	s := openTemp(t)
	view := s.FileView()
	if view["port"] != float64(3050) {
		t.Fatalf("FileView port = %v", view["port"])
	}
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func TestPrivacySettingsRoundTrip(t *testing.T) {
	s := openTemp(t)
	if got := s.Get().Privacy; got.Enabled || got.Action != "redact" || !got.Restore ||
		!got.Kinds["email"] {
		t.Fatalf("privacy defaults wrong: %+v", got)
	}
	_, err := s.Save(map[string]any{"privacy": map[string]any{
		"enabled": true, "action": "block", "restore": false,
		"kinds": map[string]any{"email": true, "phone": false},
	}})
	if err != nil {
		t.Fatalf("Save privacy: %v", err)
	}
	got := s.Get().Privacy
	if !got.Enabled || got.Action != "block" || got.Restore || got.Kinds["phone"] {
		t.Fatalf("privacy after save: %+v", got)
	}
	// Reopen: the saved policy survives.
	reopened, err := Open(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	if reopened.Get().Privacy.Action != "block" {
		t.Fatalf("privacy after reopen: %+v", reopened.Get().Privacy)
	}
	// Invalid action and unknown kind are refused, not written.
	if _, err := s.Save(map[string]any{"privacy": map[string]any{
		"enabled": true, "action": "shred",
	}}); err == nil {
		t.Error("invalid privacy action saved")
	}
	if _, err := s.Save(map[string]any{"privacy": map[string]any{
		"enabled": true, "action": "redact",
		"kinds": map[string]any{"fingerprint": true},
	}}); err == nil {
		t.Error("unknown privacy kind saved")
	}
	if s.Get().Privacy.Action != "block" {
		t.Errorf("refused save changed the policy: %+v", s.Get().Privacy)
	}
}

// TestRoutingSettingsRoundTrip: affinity defaults on with a one-hour
// TTL, a partial patch keeps the other field, and a bad TTL is refused.
func TestRoutingSettingsRoundTrip(t *testing.T) {
	s := openTemp(t)
	if got := s.Get().Routing; !got.SessionAffinity || got.SessionTTLMinutes != 60 {
		t.Fatalf("routing defaults wrong: %+v", got)
	}
	if _, err := s.Save(map[string]any{"routing": map[string]any{
		"sessionTtlMinutes": 15,
	}}); err != nil {
		t.Fatalf("Save routing TTL: %v", err)
	}
	if got := s.Get().Routing; !got.SessionAffinity || got.SessionTTLMinutes != 15 {
		t.Fatalf("partial patch reset affinity: %+v", got)
	}
	if _, err := s.Save(map[string]any{"routing": map[string]any{
		"sessionAffinity": false,
	}}); err != nil {
		t.Fatalf("Save routing toggle: %v", err)
	}
	if got := s.Get().Routing; got.SessionAffinity || got.SessionTTLMinutes != 15 {
		t.Fatalf("partial patch reset TTL: %+v", got)
	}
	reopened, err := Open(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Get().Routing; got.SessionAffinity || got.SessionTTLMinutes != 15 {
		t.Fatalf("routing after reopen: %+v", got)
	}
	for _, bad := range []int{0, -5, 1441} {
		if _, err := s.Save(map[string]any{"routing": map[string]any{
			"sessionTtlMinutes": bad,
		}}); err == nil {
			t.Errorf("TTL %d saved", bad)
		}
	}
	if got := s.Get().Routing; got.SessionTTLMinutes != 15 {
		t.Errorf("refused save changed routing: %+v", got)
	}
}
