package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/issueye/ada_prune/internal/secretbox"
)

const fakeSecret = "user_fake0123456789abcdef"

func newTestStore(t *testing.T) *Store {
	t.Helper()
	box, err := secretbox.FromKey(make([]byte, secretbox.KeySize))
	if err != nil {
		t.Fatalf("secretbox: %v", err)
	}
	s := OpenMemory(box)
	if err := s.Migrate(); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestMigrateIsIdempotent(t *testing.T) {
	s := newTestStore(t)
	if err := s.Migrate(); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
}

func TestProviderCRUD(t *testing.T) {
	s := newTestStore(t)

	id, err := s.CreateProvider(Provider{
		Name:          "Command Code 主号",
		Kind:          "command_code",
		BaseURL:       "https://api.example.com",
		Enabled:       true,
		Weight:        1,
		ExtraHeaders:  map[string]string{"x-custom": "1"},
		AdapterConfig: map[string]any{"cliMode": "agent"},
	})
	if err != nil {
		t.Fatalf("CreateProvider: %v", err)
	}

	got, err := s.GetProvider(id)
	if err != nil {
		t.Fatalf("GetProvider: %v", err)
	}
	if got.Name != "Command Code 主号" || got.Kind != "command_code" {
		t.Fatalf("provider = %+v", got)
	}
	if got.ExtraHeaders["x-custom"] != "1" {
		t.Fatalf("extra headers = %v", got.ExtraHeaders)
	}
	if got.AdapterConfig["cliMode"] != "agent" {
		t.Fatalf("adapter config = %v", got.AdapterConfig)
	}

	got.Weight = 5
	got.AdapterConfig = map[string]any{"cliMode": "chat"}
	if err := s.UpdateProvider(*got); err != nil {
		t.Fatalf("UpdateProvider: %v", err)
	}
	again, err := s.GetProvider(id)
	if err != nil {
		t.Fatalf("GetProvider: %v", err)
	}
	if again.Weight != 5 || again.AdapterConfig["cliMode"] != "chat" {
		t.Fatalf("update did not persist: %+v", again)
	}

	if err := s.DeleteProvider(id); err != nil {
		t.Fatalf("DeleteProvider: %v", err)
	}
	if _, err := s.GetProvider(id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetProvider after delete = %v, want ErrNotFound", err)
	}
}

func TestProviderNameIsUnique(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.CreateProvider(Provider{Name: "dup", Kind: "openai_compatible", Enabled: true, Weight: 1}); err != nil {
		t.Fatalf("first create: %v", err)
	}
	_, err := s.CreateProvider(Provider{Name: "dup", Kind: "anthropic", Enabled: true, Weight: 1})
	if !errors.Is(err, ErrDuplicate) {
		t.Fatalf("second create = %v, want ErrDuplicate", err)
	}
}

func TestDeleteProviderWithEnabledModelsIsBlocked(t *testing.T) {
	s := newTestStore(t)
	providerID := mustProvider(t, s, "p1")
	mustModel(t, s, providerID, "m1")

	err := s.DeleteProvider(providerID)
	var inUse *ErrInUse
	if !errors.As(err, &inUse) {
		t.Fatalf("DeleteProvider = %v, want *ErrInUse", err)
	}
	if inUse.Count != 1 {
		t.Fatalf("in-use count = %d, want 1", inUse.Count)
	}

	// Disabling the model unblocks the delete.
	if err := s.SetModelEnabled(mustModelID(t, s, "m1"), false); err != nil {
		t.Fatalf("SetModelEnabled: %v", err)
	}
	if err := s.DeleteProvider(providerID); err != nil {
		t.Fatalf("DeleteProvider after disabling models: %v", err)
	}
}

func TestCredentialSecretIsEncrypted(t *testing.T) {
	s := newTestStore(t)
	providerID := mustProvider(t, s, "p1")

	const secret = "user_secret_value_0123456789"
	id, err := s.CreateCredential(Credential{
		ProviderID: providerID,
		Name:       "主号",
		Secret:     secret,
		Enabled:    true,
		Status:     CredentialActive,
	})
	if err != nil {
		t.Fatalf("CreateCredential: %v", err)
	}

	// The list view never decrypts.
	rows, err := s.ListCredentials(providerID)
	if err != nil {
		t.Fatalf("ListCredentials: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if rows[0].Secret != "" {
		t.Fatal("list view decrypted the secret")
	}
	if rows[0].SecretMask != secretbox.Mask(secret) {
		t.Fatalf("mask = %q, want %q", rows[0].SecretMask, secretbox.Mask(secret))
	}

	// The storage column holds ciphertext, not the secret.
	var stored string
	if err := s.DB().QueryRow(`SELECT secret_cipher FROM credentials WHERE id = ?`, id).Scan(&stored); err != nil {
		t.Fatalf("read cipher: %v", err)
	}
	if strings.Contains(stored, secret) {
		t.Fatal("stored ciphertext contains the plaintext secret")
	}

	// The routing view does decrypt.
	routable, err := s.ListRoutableCredentials(providerID)
	if err != nil {
		t.Fatalf("ListRoutableCredentials: %v", err)
	}
	if len(routable) != 1 || routable[0].Secret != secret {
		t.Fatalf("routable secret mismatch: %+v", routable)
	}
}

func TestCredentialUpdateWithoutSecretKeepsIt(t *testing.T) {
	s := newTestStore(t)
	providerID := mustProvider(t, s, "p1")
	const secret = "user_keep_me_0123456789"
	id, err := s.CreateCredential(Credential{ProviderID: providerID, Name: "c", Secret: secret, Enabled: true})
	if err != nil {
		t.Fatalf("CreateCredential: %v", err)
	}

	got, err := s.GetCredential(id, false)
	if err != nil {
		t.Fatalf("GetCredential: %v", err)
	}
	got.Name = "renamed"
	if err := s.UpdateCredential(*got, ""); err != nil {
		t.Fatalf("UpdateCredential: %v", err)
	}

	withSecret, err := s.GetCredential(id, true)
	if err != nil {
		t.Fatalf("GetCredential: %v", err)
	}
	if withSecret.Secret != secret {
		t.Fatalf("secret changed on an update that omitted it: %q", withSecret.Secret)
	}
	if withSecret.Name != "renamed" {
		t.Fatalf("name was not updated: %q", withSecret.Name)
	}
}

func TestCredentialStatusAndPin(t *testing.T) {
	s := newTestStore(t)
	providerID := mustProvider(t, s, "p1")
	id, err := s.CreateCredential(Credential{ProviderID: providerID, Name: "c", Secret: "user_x0123456789abcdef", Enabled: true})
	if err != nil {
		t.Fatalf("CreateCredential: %v", err)
	}

	if err := s.SetCredentialStatus(id, CredentialExhausted); err != nil {
		t.Fatalf("SetCredentialStatus: %v", err)
	}
	if err := s.SetCredentialStatus(id, "bogus"); err == nil {
		t.Fatal("accepted an invalid status")
	}
	// An exhausted credential is not routable.
	if rows, _ := s.ListRoutableCredentials(providerID); len(rows) != 0 {
		t.Fatalf("routable = %d, want 0 after exhaustion", len(rows))
	}

	if err := s.PinCredential(id); err != nil {
		t.Fatalf("PinCredential: %v", err)
	}
	pinned, err := s.PinnedCredentialID()
	if err != nil {
		t.Fatalf("PinnedCredentialID: %v", err)
	}
	if pinned != id {
		t.Fatalf("pinned = %d, want %d", pinned, id)
	}

	// Deleting the pinned credential clears the pin.
	if err := s.DeleteCredential(id); err != nil {
		t.Fatalf("DeleteCredential: %v", err)
	}
	if pinned, _ := s.PinnedCredentialID(); pinned != 0 {
		t.Fatalf("pin survived the delete: %d", pinned)
	}
}

func TestModelUniquenessAndRouteReferences(t *testing.T) {
	s := newTestStore(t)
	providerID := mustProvider(t, s, "p1")
	// mustModel seeds public-a with upstream name public-a.
	modelID := mustModel(t, s, providerID, "public-a")

	// A second model with the same upstream name under the same provider is a
	// conflict even though its public name differs.
	if _, err := s.CreateModel(Model{
		ProviderID: providerID, DisplayName: "Other", PublicName: "public-b",
		UpstreamName: "public-a", UpstreamProtocol: "vendor_native",
	}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate (provider, upstream) = %v, want ErrDuplicate", err)
	}

	// A public name is globally unique, so reusing it with a new upstream name
	// is also a conflict.
	if _, err := s.CreateModel(Model{
		ProviderID: providerID, DisplayName: "Other", PublicName: "public-a",
		UpstreamName: "upstream-c", UpstreamProtocol: "vendor_native",
	}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate public name = %v, want ErrDuplicate", err)
	}

	if _, err := s.CreateRouteModel(RouteModel{
		Name: "fast", Strategy: StrategyPriority, Enabled: true,
		Members: []RouteModelMember{{ModelID: modelID, Priority: 1, Weight: 1, Enabled: true}},
	}); err != nil {
		t.Fatalf("CreateRouteModel: %v", err)
	}

	err := s.DeleteModel(modelID)
	var inUse *ErrInUse
	if !errors.As(err, &inUse) {
		t.Fatalf("DeleteModel = %v, want *ErrInUse", err)
	}
}

func TestClientKeyLifecycle(t *testing.T) {
	s := newTestStore(t)

	created, err := s.CreateClientKey(ClientKey{Name: "codex-local", Enabled: true})
	if err != nil {
		t.Fatalf("CreateClientKey: %v", err)
	}
	if !strings.HasPrefix(created.Token, ClientKeyPrefix) {
		t.Fatalf("token = %q, want the %s prefix", created.Token, ClientKeyPrefix)
	}

	key, err := s.VerifyClientKey(created.Token)
	if err != nil {
		t.Fatalf("VerifyClientKey: %v", err)
	}
	if key.Name != "codex-local" {
		t.Fatalf("verified key = %+v", key)
	}

	// The plaintext is never stored in the clear.
	var stored string
	if err := s.DB().QueryRow(`SELECT key_hash FROM client_keys WHERE id = ?`, created.ID).Scan(&stored); err != nil {
		t.Fatalf("read hash: %v", err)
	}
	if strings.Contains(stored, created.Token) {
		t.Fatal("key_hash contains the plaintext token")
	}
	var cipher string
	if err := s.DB().QueryRow(`SELECT key_encrypted FROM client_keys WHERE id = ?`, created.ID).Scan(&cipher); err != nil {
		t.Fatalf("read cipher: %v", err)
	}
	if strings.Contains(cipher, created.Token) {
		t.Fatal("key_encrypted contains the plaintext token")
	}

	// Disabling makes verification fail.
	if err := s.SetClientKeyEnabled(created.ID, false); err != nil {
		t.Fatalf("SetClientKeyEnabled: %v", err)
	}
	if _, err := s.VerifyClientKey(created.Token); !errors.Is(err, ErrClientKeyInvalid) {
		t.Fatalf("verify of a disabled key = %v, want ErrClientKeyInvalid", err)
	}

	// Rotation invalidates the old token.
	if err := s.SetClientKeyEnabled(created.ID, true); err != nil {
		t.Fatalf("SetClientKeyEnabled: %v", err)
	}
	token, err := s.RotateClientKey(created.ID)
	if err != nil {
		t.Fatalf("RotateClientKey: %v", err)
	}
	if token == created.Token {
		t.Fatal("rotation returned the same token")
	}
	if _, err := s.VerifyClientKey(created.Token); !errors.Is(err, ErrClientKeyInvalid) {
		t.Fatalf("old token still works: %v", err)
	}
	if _, err := s.VerifyClientKey(token); err != nil {
		t.Fatalf("new token rejected: %v", err)
	}

	if _, err := s.VerifyClientKey("sk-prune-not-a-real-key"); !errors.Is(err, ErrClientKeyInvalid) {
		t.Fatalf("unknown token = %v, want ErrClientKeyInvalid", err)
	}
	if _, err := s.VerifyClientKey("sk-ccp-legacy"); !errors.Is(err, ErrClientKeyInvalid) {
		t.Fatalf("foreign prefix = %v, want ErrClientKeyInvalid", err)
	}
}

func TestClientKeyPlaintextRecovery(t *testing.T) {
	s := newTestStore(t)

	created, err := s.CreateClientKey(ClientKey{Name: "codex-local", Enabled: true})
	if err != nil {
		t.Fatalf("CreateClientKey: %v", err)
	}
	token, err := s.RevealClientKey(created.ID)
	if err != nil {
		t.Fatalf("RevealClientKey: %v", err)
	}
	if token != created.Token {
		t.Fatalf("reveal = %q, want the minted token", token)
	}

	// Rotation replaces the recoverable copy along with the hash.
	rotated, err := s.RotateClientKey(created.ID)
	if err != nil {
		t.Fatalf("RotateClientKey: %v", err)
	}
	if token, err = s.RevealClientKey(created.ID); err != nil || token != rotated {
		t.Fatalf("reveal after rotate = %q, %v; want the rotated token", token, err)
	}

	// A row that predates encrypted storage has no cipher to open.
	if _, err := s.DB().Exec(`UPDATE client_keys SET key_encrypted = NULL WHERE id = ?`, created.ID); err != nil {
		t.Fatalf("clear key_encrypted: %v", err)
	}
	if _, err := s.RevealClientKey(created.ID); !errors.Is(err, ErrClientKeyNotRecoverable) {
		t.Fatalf("reveal of a hash-only key = %v, want ErrClientKeyNotRecoverable", err)
	}
	if _, err := s.RevealClientKey(999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reveal of a missing key = %v, want ErrNotFound", err)
	}
}

func TestMigrateBackfillsKeyEncryptedColumn(t *testing.T) {
	s := newTestStore(t)

	// Simulate a database an older binary made: today's schema already has the
	// column, so drop it, then let Migrate restore it.
	if _, err := s.DB().Exec(`ALTER TABLE client_keys DROP COLUMN key_encrypted`); err != nil {
		t.Fatalf("simulate an old schema: %v", err)
	}
	if err := s.Migrate(); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	created, err := s.CreateClientKey(ClientKey{Name: "after-upgrade", Enabled: true})
	if err != nil {
		t.Fatalf("CreateClientKey: %v", err)
	}
	if token, err := s.RevealClientKey(created.ID); err != nil || token != created.Token {
		t.Fatalf("reveal = %q, %v; want the minted token", token, err)
	}
}

func TestRequestLogsAndUsage(t *testing.T) {
	s := newTestStore(t)
	providerID := mustProvider(t, s, "p1")

	const now = int64(1_793_500_000_000)
	for i := 0; i < 3; i++ {
		status := int64(200)
		errType := ""
		if i == 2 {
			status, errType = 502, "upstream_error"
		}
		if err := s.InsertRequest(RequestRecord{
			TS: now + int64(i), Endpoint: "/v1/chat/completions", InboundProtocol: "openai_chat",
			ProviderID: &providerID, ProviderKind: "command_code", Model: "m1",
			StatusCode: status, Stream: true, DurationMs: 100, TTFTMs: 40,
			InputTokens: 10, OutputTokens: 5, CachedTokens: 2, Cost: 0.01,
			FinishReason: "stop", ErrorType: errType,
		}); err != nil {
			t.Fatalf("InsertRequest: %v", err)
		}
		if err := s.RecordUsage(now, providerID, "m1", 0, 10, 5, 2, 0.01); err != nil {
			t.Fatalf("RecordUsage: %v", err)
		}
	}

	page, err := s.ListRequests(LogsFilter{Limit: 10})
	if err != nil {
		t.Fatalf("ListRequests: %v", err)
	}
	if page.Total != 3 || len(page.Rows) != 3 {
		t.Fatalf("page = %+v", page)
	}
	if page.Rows[0].TS < page.Rows[1].TS {
		t.Fatal("rows are not newest first")
	}

	summary, err := s.UsageSummary("", "")
	if err != nil {
		t.Fatalf("UsageSummary: %v", err)
	}
	if summary.Requests != 3 || summary.Errors != 1 {
		t.Fatalf("summary = %+v", summary)
	}
	if summary.InputTokens != 30 || summary.OutputTokens != 15 || summary.CachedTokens != 6 {
		t.Fatalf("token totals = %+v", summary)
	}

	usage, err := s.UsageAggregate(UsageQuery{GroupBy: GroupByProvider})
	if err != nil {
		t.Fatalf("UsageAggregate: %v", err)
	}
	if len(usage.Rows) != 1 || usage.Rows[0].Requests != 3 {
		t.Fatalf("usage rows = %+v", usage.Rows)
	}

	chart, err := s.Last24Hours(now+1000, 24)
	if err != nil {
		t.Fatalf("Last24Hours: %v", err)
	}
	if len(chart.Points) != 24 {
		t.Fatalf("points = %d, want 24", len(chart.Points))
	}
}

// TestComputeTokensPerSecond pins the generation-speed definition: streams
// measure post-first-token output, everything else output over duration,
// and unmeasured requests stay 0.
func TestComputeTokensPerSecond(t *testing.T) {
	cases := []struct {
		name                   string
		output, duration, ttft int64
		stream                 bool
		want                   float64
	}{
		{"stream excludes ttft", 300, 4210, 380, true, 299.0 / 3.83},
		{"non-stream whole duration", 300, 4000, 0, false, 75},
		{"stream without ttft", 300, 4000, 0, true, 75},
		{"single token stream", 1, 4000, 380, true, 0.25},
		{"no output", 0, 4000, 380, true, 0},
		{"no duration", 300, 0, 0, false, 0},
	}
	for _, tc := range cases {
		got := ComputeTokensPerSecond(tc.output, tc.duration, tc.ttft, tc.stream)
		if got < tc.want-0.001 || got > tc.want+0.001 {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}

	// ListRequests derives the field on read.
	s := newTestStore(t)
	if err := s.InsertRequest(RequestRecord{
		TS: 1, Endpoint: "/v1/chat/completions", Model: "m", StatusCode: 200,
		Stream: true, DurationMs: 4210, TTFTMs: 380, OutputTokens: 300,
	}); err != nil {
		t.Fatalf("InsertRequest: %v", err)
	}
	page, err := s.ListRequests(LogsFilter{Limit: 1})
	if err != nil || len(page.Rows) != 1 {
		t.Fatalf("ListRequests: %v rows=%d", err, len(page.Rows))
	}
	if got := page.Rows[0].TokensPerSecond; got < 78.06 || got > 78.08 {
		t.Fatalf("derived tokensPerSecond = %v, want ~78.07", got)
	}
}

// TestUsageByDayModel pins the daily per-model breakdown: one row per
// (day, model), newest day first, same-day requests folded together across
// providers and client keys.
func TestUsageByDayModel(t *testing.T) {
	s := newTestStore(t)
	today := time.Now()
	yesterday := today.AddDate(0, 0, -1)
	seed := []struct {
		ts       time.Time
		provider int64
		model    string
		key      int64
		in, out  int64
	}{
		{today, 1, "model-a", 1, 100, 40},
		{today, 2, "model-a", 2, 50, 10}, // same day+model, other provider/key
		{today, 1, "model-b", 1, 200, 80},
		{yesterday, 1, "model-a", 1, 70, 30},
	}
	for _, r := range seed {
		if err := s.RecordUsage(r.ts.UnixMilli(), r.provider, r.model, r.key, r.in, r.out, 0, 0.01); err != nil {
			t.Fatalf("RecordUsage: %v", err)
		}
	}

	page, err := s.UsageAggregate(UsageQuery{GroupBy: GroupByDayModel})
	if err != nil {
		t.Fatalf("UsageAggregate dayModel: %v", err)
	}
	if len(page.Rows) != 3 {
		t.Fatalf("rows = %+v, want 3 (day, model) pairs", page.Rows)
	}
	todayLabel := today.Format("2006-01-02")
	yesterdayLabel := yesterday.Format("2006-01-02")
	want := []struct {
		day, model    string
		requests      int64
		input, output int64
	}{
		{todayLabel, "model-a", 2, 150, 50},
		{todayLabel, "model-b", 1, 200, 80},
		{yesterdayLabel, "model-a", 1, 70, 30},
	}
	for i, w := range want {
		got := page.Rows[i]
		if got.Day != w.day || got.Model != w.model || got.Requests != w.requests ||
			got.InputTokens != w.input || got.OutputTokens != w.output {
			t.Fatalf("row %d = %+v, want day=%s model=%s requests=%d in=%d out=%d",
				i, got, w.day, w.model, w.requests, w.input, w.output)
		}
	}
	if page.Summary.Requests != 4 {
		t.Fatalf("summary requests = %d, want 4", page.Summary.Requests)
	}

	// The window filter applies to the breakdown too.
	page, err = s.UsageAggregate(UsageQuery{From: todayLabel, GroupBy: GroupByDayModel})
	if err != nil {
		t.Fatalf("UsageAggregate windowed: %v", err)
	}
	if len(page.Rows) != 2 {
		t.Fatalf("windowed rows = %+v, want only today's 2", page.Rows)
	}
}

func TestSettingsAndProviderState(t *testing.T) {
	s := newTestStore(t)

	if err := s.SetSetting("k", "v"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if got, _ := s.GetSetting("k"); got != "v" {
		t.Fatalf("GetSetting = %q", got)
	}
	if err := s.DeleteSetting("k"); err != nil {
		t.Fatalf("DeleteSetting: %v", err)
	}
	if got, _ := s.GetSetting("k"); got != "" {
		t.Fatalf("GetSetting after delete = %q", got)
	}

	providerID := mustProvider(t, s, "p1")
	type state struct {
		Reported bool `json:"reported"`
	}
	if err := s.SetProviderState(providerID, "fingerprint", state{Reported: true}); err != nil {
		t.Fatalf("SetProviderState: %v", err)
	}
	var got state
	found, err := s.GetProviderState(providerID, "fingerprint", &got)
	if err != nil || !found {
		t.Fatalf("GetProviderState: found=%v err=%v", found, err)
	}
	if !got.Reported {
		t.Fatal("state did not round trip")
	}
	if err := s.DeleteProviderState(providerID, "fingerprint"); err != nil {
		t.Fatalf("DeleteProviderState: %v", err)
	}
	if found, _ := s.GetProviderState(providerID, "fingerprint", &got); found {
		t.Fatal("state survived the delete")
	}
}

func TestEndpointCRUD(t *testing.T) {
	s := newTestStore(t)
	providerID := mustProvider(t, s, "p1")
	modelID := mustModel(t, s, providerID, "m1")

	id, err := s.CreateEndpoint(Endpoint{
		Name: "Claude 入口", Path: "/cc/v1/messages", InboundProtocol: "anthropic",
		TargetType: TargetModel, TargetID: modelID, AuthRequired: true, Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateEndpoint: %v", err)
	}
	byPath, err := s.GetEndpointByPath("/cc/v1/messages")
	if err != nil {
		t.Fatalf("GetEndpointByPath: %v", err)
	}
	if byPath.ID != id {
		t.Fatalf("lookup by path returned id %d, want %d", byPath.ID, id)
	}
	if err := s.DeleteEndpoint(id); err != nil {
		t.Fatalf("DeleteEndpoint: %v", err)
	}
	if _, err := s.GetEndpoint(id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetEndpoint after delete = %v", err)
	}
}

func TestMatchEndpointByPathUsesLongestSegmentPrefix(t *testing.T) {
	s := newTestStore(t)
	providerID := mustProvider(t, s, "p1")
	modelID := mustModel(t, s, providerID, "m1")

	short, err := s.CreateEndpoint(Endpoint{
		Name: "short", Path: "/cc", InboundProtocol: "anthropic",
		TargetType: TargetModel, TargetID: modelID, AuthRequired: true, Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateEndpoint short: %v", err)
	}
	long, err := s.CreateEndpoint(Endpoint{
		Name: "long", Path: "/cc/v1", InboundProtocol: "anthropic",
		TargetType: TargetModel, TargetID: modelID, AuthRequired: true, Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateEndpoint long: %v", err)
	}

	cases := []struct {
		path string
		want int64
	}{
		{"/cc", short},
		{"/cc/v1/messages", long},
		{"/cc/v1/responses", long},
		{"/cc/other", short},
	}
	for _, c := range cases {
		got, err := s.MatchEndpointByPath(c.path)
		if err != nil {
			t.Fatalf("MatchEndpointByPath(%q): %v", c.path, err)
		}
		if got.ID != c.want {
			t.Errorf("%s matched id %d, want %d", c.path, got.ID, c.want)
		}
	}

	// A path that only shares a string prefix is not a segment match.
	if _, err := s.MatchEndpointByPath("/ccx/v1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("/ccx matched an endpoint: %v", err)
	}
}

func TestInMemoryStoreWorks(t *testing.T) {
	box, _ := secretbox.FromKey(make([]byte, secretbox.KeySize))
	s := OpenMemory(box)
	if err := s.Migrate(); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	defer s.Close()
	if s.Degraded() {
		t.Fatal("an in-memory store opened on purpose is not degraded")
	}
	if _, err := s.CreateProvider(Provider{Name: "p", Kind: "custom", Enabled: true, Weight: 1}); err != nil {
		t.Fatalf("create in memory: %v", err)
	}
}

// ---- helpers ----

func mustProvider(t *testing.T, s *Store, name string) int64 {
	t.Helper()
	id, err := s.CreateProvider(Provider{Name: name, Kind: "command_code", Enabled: true, Weight: 1})
	if err != nil {
		t.Fatalf("CreateProvider(%s): %v", name, err)
	}
	return id
}

func mustModel(t *testing.T, s *Store, providerID int64, publicName string) int64 {
	t.Helper()
	id, err := s.CreateModel(Model{
		ProviderID:       providerID,
		DisplayName:      publicName,
		PublicName:       publicName,
		UpstreamName:     publicName,
		UpstreamProtocol: "vendor_native",
		SupportsStream:   true,
		SupportsTools:    true,
		Enabled:          true,
	})
	if err != nil {
		t.Fatalf("CreateModel(%s): %v", publicName, err)
	}
	return id
}

func mustModelID(t *testing.T, s *Store, publicName string) int64 {
	t.Helper()
	m, err := s.GetModelByPublicName(publicName)
	if err != nil {
		t.Fatalf("GetModelByPublicName(%s): %v", publicName, err)
	}
	return m.ID
}

func TestRequestPrivacySummaryRoundTrip(t *testing.T) {
	s := newTestStore(t)
	if err := s.InsertRequest(RequestRecord{
		TS: 1_793_500_000_000, Endpoint: "/v1/chat/completions",
		InboundProtocol: "openai_chat", Model: "m1", StatusCode: 200,
		PrivacySummary: `{"action":"redact","hits":{"email":1,"phone":2}}`,
	}); err != nil {
		t.Fatalf("InsertRequest: %v", err)
	}
	if err := s.InsertRequest(RequestRecord{
		TS: 1_793_500_000_001, Endpoint: "/v1/chat/completions",
		InboundProtocol: "openai_chat", Model: "m1", StatusCode: 200,
	}); err != nil {
		t.Fatalf("InsertRequest: %v", err)
	}
	page, err := s.ListRequests(LogsFilter{Limit: 10})
	if err != nil {
		t.Fatalf("ListRequests: %v", err)
	}
	if len(page.Rows) != 2 {
		t.Fatalf("rows = %d", len(page.Rows))
	}
	// Newest first: the plain row has no audit, the older one parses.
	if page.Rows[0].Privacy != nil {
		t.Errorf("plain row gained a privacy audit: %+v", page.Rows[0].Privacy)
	}
	audit := page.Rows[1].Privacy
	if audit == nil || audit.Action != "redact" || audit.Hits["email"] != 1 || audit.Hits["phone"] != 2 {
		t.Errorf("privacy audit = %+v", audit)
	}
}

// P34: conversion warnings round-trip through the requests table.
func TestRequestWarningsRoundTrip(t *testing.T) {
	s := newTestStore(t)
	if err := s.InsertRequest(RequestRecord{
		TS: 1_793_500_000_000, Endpoint: "/v1/chat/completions",
		InboundProtocol: "openai_chat", Model: "m1", StatusCode: 200,
		Warnings: []string{"a tool definition had no name and was dropped"},
	}); err != nil {
		t.Fatalf("InsertRequest: %v", err)
	}
	page, err := s.ListRequests(LogsFilter{Limit: 10})
	if err != nil {
		t.Fatalf("ListRequests: %v", err)
	}
	if len(page.Rows) != 1 || len(page.Rows[0].Warnings) != 1 ||
		page.Rows[0].Warnings[0] != "a tool definition had no name and was dropped" {
		t.Fatalf("rows = %+v", page.Rows)
	}
}

// TestMigrateBackfillsAllowPrivateUpstream: a pre-P35 provider pointing at a
// LAN literal is opted in by migration; a public one stays opted out.
func TestMigrateBackfillsAllowPrivateUpstream(t *testing.T) {
	s := newTestStore(t)
	localID, err := s.CreateProvider(Provider{Name: "local", Kind: "openai_compatible",
		BaseURL: "http://192.168.1.10:11434", Enabled: true, Weight: 1})
	if err != nil {
		t.Fatalf("CreateProvider local: %v", err)
	}
	publicID, err := s.CreateProvider(Provider{Name: "public", Kind: "openai_compatible",
		BaseURL: "https://api.example.com", Enabled: true, Weight: 1})
	if err != nil {
		t.Fatalf("CreateProvider public: %v", err)
	}
	// Simulate the old schema, then migrate.
	if _, err := s.DB().Exec(`ALTER TABLE providers DROP COLUMN allow_private_upstream`); err != nil {
		t.Fatalf("simulate an old schema: %v", err)
	}
	if err := s.Migrate(); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	local, err := s.GetProvider(localID)
	if err != nil || !local.AllowPrivateUpstream {
		t.Fatalf("local provider allowPrivate = %v, %v; want opted in", local, err)
	}
	public, err := s.GetProvider(publicID)
	if err != nil || public.AllowPrivateUpstream {
		t.Fatalf("public provider allowPrivate = %v, %v; want opted out", public, err)
	}
}

// TestRotateMasterKeyReencrypts: after rotation every secret still reads,
// the old box can no longer decrypt stored ciphertexts, and a corrupt row
// rolls the whole rotation back.
func TestRotateMasterKeyReencrypts(t *testing.T) {
	s := newTestStore(t)
	providerID := mustProvider(t, s, "p1")
	credID, err := s.CreateCredential(Credential{ProviderID: providerID, Name: "main",
		Secret: fakeSecret, Enabled: true})
	if err != nil {
		t.Fatalf("CreateCredential: %v", err)
	}
	created, err := s.CreateClientKey(ClientKey{Name: "ck", Enabled: true})
	if err != nil {
		t.Fatalf("CreateClientKey: %v", err)
	}
	if _, err := s.PrivacySalt(); err != nil {
		t.Fatalf("PrivacySalt: %v", err)
	}
	var cipherBefore string
	if err := s.DB().QueryRow(`SELECT secret_cipher FROM credentials WHERE id = ?`, credID).Scan(&cipherBefore); err != nil {
		t.Fatal(err)
	}

	newKey, _ := secretbox.GenerateKey()
	newBox, _ := secretbox.FromKey(newKey)
	counts, err := s.RotateMasterKey(newBox)
	if err != nil {
		t.Fatalf("RotateMasterKey: %v", err)
	}
	if counts.Credentials != 1 || counts.ClientKeys != 1 {
		t.Fatalf("counts = %+v", counts)
	}
	cred, err := s.GetCredential(credID, true)
	if err != nil || cred.Secret != fakeSecret {
		t.Fatalf("credential after rotation = %+v, %v", cred, err)
	}
	if token, err := s.RevealClientKey(created.ID); err != nil || token != created.Token {
		t.Fatalf("reveal after rotation = %q, %v", token, err)
	}
	var cipherAfter string
	if err := s.DB().QueryRow(`SELECT secret_cipher FROM credentials WHERE id = ?`, credID).Scan(&cipherAfter); err != nil {
		t.Fatal(err)
	}
	if cipherAfter == cipherBefore {
		t.Fatal("ciphertext unchanged by rotation")
	}
	oldBox, _ := secretbox.FromKey(make([]byte, secretbox.KeySize))
	if _, err := oldBox.Decrypt(cipherAfter, credentialAAD(providerID, "main")); err == nil {
		t.Fatal("rotated ciphertext still decrypts under the old key")
	}

	// A corrupt row must roll everything back: the box stays the rotated one
	// and the good row keeps its ciphertext.
	if _, err := s.DB().Exec(`INSERT INTO credentials
		(provider_id, name, secret_cipher, secret_mask, enabled, priority, status, created_at, updated_at)
		VALUES (?, 'broken', 'v2.not-base64!!', '…', 1, 0, 'active', 0, 0)`, providerID); err != nil {
		t.Fatal(err)
	}
	thirdKey, _ := secretbox.GenerateKey()
	thirdBox, _ := secretbox.FromKey(thirdKey)
	if _, err := s.RotateMasterKey(thirdBox); err == nil {
		t.Fatal("rotation over a corrupt row succeeded")
	}
	var cipherFinal string
	if err := s.DB().QueryRow(`SELECT secret_cipher FROM credentials WHERE id = ?`, credID).Scan(&cipherFinal); err != nil {
		t.Fatal(err)
	}
	if cipherFinal != cipherAfter {
		t.Fatal("failed rotation rewrote ciphertexts despite rollback")
	}
	if cred, err := s.GetCredential(credID, true); err != nil || cred.Secret != fakeSecret {
		t.Fatalf("credential after failed rotation = %+v, %v", cred, err)
	}
}

// TestClientKeyRevealSwitch: disabling erases stored copies and stops new
// ones; verification by hash keeps working; re-enabling only affects new keys.
func TestClientKeyRevealSwitch(t *testing.T) {
	s := newTestStore(t)
	first, err := s.CreateClientKey(ClientKey{Name: "first", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if token, err := s.RevealClientKey(first.ID); err != nil || token != first.Token {
		t.Fatalf("reveal before disable = %q, %v", token, err)
	}
	if err := s.SetClientKeyRevealEnabled(false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RevealClientKey(first.ID); !errors.Is(err, ErrClientKeyNotRecoverable) {
		t.Fatalf("reveal after disable = %v, want not recoverable", err)
	}
	second, err := s.CreateClientKey(ClientKey{Name: "second", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RevealClientKey(second.ID); !errors.Is(err, ErrClientKeyNotRecoverable) {
		t.Fatalf("reveal of key minted while disabled = %v", err)
	}
	if _, err := s.VerifyClientKey(second.Token); err != nil {
		t.Fatalf("hash verification broke: %v", err)
	}
	if err := s.SetClientKeyRevealEnabled(true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RevealClientKey(second.ID); !errors.Is(err, ErrClientKeyNotRecoverable) {
		t.Fatalf("erased copy came back after re-enable: %v", err)
	}
	third, err := s.CreateClientKey(ClientKey{Name: "third", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if token, err := s.RevealClientKey(third.ID); err != nil || token != third.Token {
		t.Fatalf("reveal after re-enable = %q, %v", token, err)
	}
}

// TestCredentialRenameReencrypts: renaming a credential keeps its secret
// readable under the new AAD identity.
func TestCredentialRenameReencrypts(t *testing.T) {
	s := newTestStore(t)
	providerID := mustProvider(t, s, "p1")
	credID, err := s.CreateCredential(Credential{ProviderID: providerID, Name: "main",
		Secret: fakeSecret, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	cred, err := s.GetCredential(credID, false)
	if err != nil {
		t.Fatal(err)
	}
	cred.Name = "renamed"
	if err := s.UpdateCredential(*cred, ""); err != nil {
		t.Fatalf("UpdateCredential rename: %v", err)
	}
	got, err := s.GetCredential(credID, true)
	if err != nil || got.Secret != fakeSecret {
		t.Fatalf("secret after rename = %+v, %v", got, err)
	}
}
