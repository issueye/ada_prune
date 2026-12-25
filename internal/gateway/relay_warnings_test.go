package gateway

import (
	"strings"
	"testing"

	"github.com/issueye/ada_prune/internal/gateway/privacy"
)

// P34: a constrained response_format against an adapter without structured
// output is a 400 before any upstream call, not a silent free-form answer.
func TestRelayResponseFormatUnsupported400(t *testing.T) {
	adapter := &echoAdapter{} // Capabilities has no StructuredOutput
	recorder := &fakeRecorder{}
	relay := privacyRelay(adapter, recorder, privacy.Policy{})
	body := `{"model":"m","messages":[{"role":"user","content":"hi"}],
		"response_format":{"type":"json_schema","json_schema":{"name":"a","schema":{"type":"object"}}}}`
	rec := callRelay(relay, body)
	if rec.Code != 400 {
		t.Fatalf("status = %d body=%s, want 400", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "response_format") {
		t.Fatalf("error should name the param: %s", rec.Body.String())
	}
	if adapter.calls != 0 {
		t.Fatalf("upstream called %d times, want 0", adapter.calls)
	}
}

// P34: conversion warnings reach the response header and the request record.
func TestRelayWarningsHeaderAndRecord(t *testing.T) {
	adapter := &echoAdapter{}
	recorder := &fakeRecorder{}
	relay := privacyRelay(adapter, recorder, privacy.Policy{})
	// A tool definition with no name is dropped with a warning.
	body := `{"model":"m","messages":[{"role":"user","content":"hi"}],
		"tools":[{"type":"function","function":{"description":"nameless"}}]}`
	rec := callRelay(relay, body)
	if rec.Code != 200 {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	header := rec.Header().Get("X-Prune-Warnings")
	if !strings.HasPrefix(header, "1; ") || !strings.Contains(header, "tool definition") {
		t.Fatalf("X-Prune-Warnings = %q", header)
	}
	if len(recorder.records) != 1 || len(recorder.records[0].Warnings) != 1 {
		t.Fatalf("records = %+v, want one record with one warning", recorder.records)
	}
}
