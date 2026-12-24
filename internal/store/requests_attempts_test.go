package store

import (
	"testing"
	"time"

	"github.com/learningdog1/ada_prune/internal/secretbox"
)

// TestRequestAttemptsRoundTrip: attempts written with a request come
// back on the log page and the single-row read, in sequence order.
func TestRequestAttemptsRoundTrip(t *testing.T) {
	s := newTestStore(t)
	providerID := mustProvider(t, s, "p1")
	err := s.InsertRequest(RequestRecord{
		TS: 1_793_500_000_000, Endpoint: "/v1/chat/completions", InboundProtocol: "openai_chat",
		ProviderID: &providerID, ProviderKind: "openai_compatible", Model: "m1",
		StatusCode: 200, DurationMs: 900,
		Attempts: []RequestAttempt{
			{Seq: 1, ProviderID: providerID, ProviderName: "p1", Model: "m1", CredentialID: 11,
				Outcome: "quota_credit", ErrorType: "credit", StatusCode: 402, DurationMs: 120, Rotated: true},
			{Seq: 2, ProviderID: providerID, ProviderName: "p1", Model: "m1", CredentialID: 12,
				Outcome: "success", StatusCode: 200, DurationMs: 780, Sticky: "reselected"},
		},
	})
	if err != nil {
		t.Fatalf("InsertRequest: %v", err)
	}
	// A request without attempts reads back with an empty slice, not nil,
	// so the API shape is stable.
	if err := s.InsertRequest(RequestRecord{
		TS: 1_793_500_001_000, Endpoint: "/v1/messages", Model: "m1", StatusCode: 400,
	}); err != nil {
		t.Fatalf("InsertRequest without attempts: %v", err)
	}

	page, err := s.ListRequests(LogsFilter{Limit: 10})
	if err != nil || len(page.Rows) != 2 {
		t.Fatalf("ListRequests: %v rows=%d", err, len(page.Rows))
	}
	// Newest first: the attempt-less row leads.
	if page.Rows[0].Attempts == nil || len(page.Rows[0].Attempts) != 0 {
		t.Fatalf("attempt-less row attempts = %+v, want empty slice", page.Rows[0].Attempts)
	}
	attempts := page.Rows[1].Attempts
	if len(attempts) != 2 || attempts[0].Outcome != "quota_credit" || !attempts[0].Rotated ||
		attempts[1].Outcome != "success" || attempts[1].Sticky != "reselected" ||
		attempts[1].CredentialID != 12 {
		t.Fatalf("attempts = %+v", attempts)
	}

	row, err := s.GetRequest(page.Rows[1].ID)
	if err != nil || len(row.Attempts) != 2 {
		t.Fatalf("GetRequest: %v attempts=%+v", err, row)
	}
}

// TestAttemptsTableOnOldDatabase: a database created before attempts
// existed gains the table on migrate, and its old rows read back with
// empty attempts.
func TestAttemptsTableOnOldDatabase(t *testing.T) {
	box, err := secretbox.FromKey(make([]byte, secretbox.KeySize))
	if err != nil {
		t.Fatalf("secretbox: %v", err)
	}
	s := OpenMemory(box)
	t.Cleanup(s.Close)
	// The pre-P25 requests table, with one historical row.
	if _, err := s.DB().Exec(`CREATE TABLE requests (
		id INTEGER PRIMARY KEY AUTOINCREMENT, ts INTEGER NOT NULL, endpoint TEXT NOT NULL,
		inbound_protocol TEXT NOT NULL DEFAULT '', provider_id INTEGER,
		provider_kind TEXT NOT NULL DEFAULT '', model TEXT NOT NULL DEFAULT '',
		client_key_id INTEGER, credential_id INTEGER, status_code INTEGER NOT NULL DEFAULT 0,
		stream INTEGER NOT NULL DEFAULT 0, duration_ms INTEGER NOT NULL DEFAULT 0,
		ttft_ms INTEGER NOT NULL DEFAULT 0, input_tokens INTEGER NOT NULL DEFAULT 0,
		output_tokens INTEGER NOT NULL DEFAULT 0, cached_tokens INTEGER NOT NULL DEFAULT 0,
		cost REAL NOT NULL DEFAULT 0, finish_reason TEXT NOT NULL DEFAULT '',
		error_type TEXT NOT NULL DEFAULT '', client_disconnected INTEGER NOT NULL DEFAULT 0,
		privacy_summary TEXT NOT NULL DEFAULT '')`); err != nil {
		t.Fatalf("create old requests: %v", err)
	}
	if _, err := s.DB().Exec(`INSERT INTO requests (ts, endpoint, model, status_code)
		VALUES (1000, '/v1/chat/completions', 'old-model', 200)`); err != nil {
		t.Fatalf("insert old row: %v", err)
	}
	if err := s.Migrate(); err != nil {
		t.Fatalf("Migrate over old database: %v", err)
	}
	page, err := s.ListRequests(LogsFilter{Limit: 10})
	if err != nil || len(page.Rows) != 1 {
		t.Fatalf("ListRequests: %v rows=%d", err, len(page.Rows))
	}
	if page.Rows[0].Model != "old-model" || len(page.Rows[0].Attempts) != 0 {
		t.Fatalf("old row = %+v", page.Rows[0])
	}
	// And new rows can carry attempts immediately.
	if err := s.InsertRequest(RequestRecord{
		TS: 2000, Endpoint: "/v1/chat/completions", Model: "m", StatusCode: 200,
		Attempts: []RequestAttempt{{Seq: 1, Outcome: "success", StatusCode: 200}},
	}); err != nil {
		t.Fatalf("InsertRequest after migrate: %v", err)
	}
}

// TestCleanupRequestsCascadesAttempts: retention cleanup removes the
// attempt detail with its request row.
func TestCleanupRequestsCascadesAttempts(t *testing.T) {
	s := newTestStore(t)
	old := time.Now().AddDate(0, 0, -40).UnixMilli()
	if err := s.InsertRequest(RequestRecord{
		TS: old, Endpoint: "/v1/chat/completions", Model: "m", StatusCode: 200,
		Attempts: []RequestAttempt{{Seq: 1, Outcome: "success", StatusCode: 200}},
	}); err != nil {
		t.Fatalf("InsertRequest: %v", err)
	}
	if deleted := s.CleanupRequests(30); deleted != 1 {
		t.Fatalf("cleanup deleted %d, want 1", deleted)
	}
	var attempts int64
	if err := s.DB().QueryRow(`SELECT COUNT(*) FROM request_attempts`).Scan(&attempts); err != nil {
		t.Fatalf("count attempts: %v", err)
	}
	if attempts != 0 {
		t.Fatalf("attempts survived cleanup: %d", attempts)
	}
}
