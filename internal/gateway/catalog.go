package gateway

import (
	"errors"

	"github.com/issueye/ada_prune/internal/gateway/ir"
)

// ErrModelNotFound means the requested model name is unknown or disabled.
var ErrModelNotFound = errors.New("gateway: model not found")

// ErrRouteModelNotFound means a route model name is unknown or disabled.
var ErrRouteModelNotFound = errors.New("gateway: route model not found")

// Route strategies a candidate chain can carry. A plain model carries
// neither: there is nothing to choose between.
const (
	// StrategyPriority tries members in priority order.
	StrategyPriority = "priority"
	// StrategyWeighted picks members by smooth weighted round-robin.
	StrategyWeighted = "weighted"
)

// Candidate is one routable model together with its provider.
type Candidate struct {
	Model    ModelRef
	Provider ProviderConfig
	// RouteModelID and MemberID identify the route-model membership this
	// candidate came from; both are 0 for a plain model. Session affinity
	// binds to the member, so the identity must survive resolution.
	RouteModelID int64
	MemberID     int64
	// Strategy is the route model's strategy, empty for a plain model.
	Strategy string
	// Priority orders members under StrategyPriority and breaks ties
	// under StrategyWeighted. Higher wins.
	Priority int
	// Weight is the member's effective weight under StrategyWeighted:
	// member weight times provider weight, already normalised so a
	// value <= 0 reads as 1.
	Weight int
}

// Catalog is the narrow view of stored configuration the data plane needs.
//
// It exists so internal/gateway never imports the persistence layer: the
// application provides a store-backed implementation, tests provide a map.
type Catalog interface {
	// Resolve returns the candidate chain for a public model name. A plain model
	// yields one candidate; a route model yields its enabled members in
	// priority order, each carrying its strategy and effective weight.
	Resolve(name string) ([]Candidate, error)

	// Credentials returns the usable credentials of a provider, best first.
	Credentials(providerID int64) ([]Credential, error)

	// MarkExhausted records a durable credit exhaustion.
	MarkExhausted(credentialID int64) error

	// Touch records that a credential served a request.
	Touch(credentialID int64)

	// PinnedCredential returns the operator's routing pin, or 0.
	PinnedCredential() int64
}

// AdapterResolver looks an adapter up by kind.
type AdapterResolver interface {
	Get(kind Kind) (Adapter, bool)
}

// Record is one finished data-plane call.
type Record struct {
	TS                 int64
	Endpoint           string
	InProtocol         ir.Protocol
	ProviderID         int64
	ProviderKind       string
	Model              string
	ClientKeyID        int64
	CredentialID       int64
	StatusCode         int
	Stream             bool
	DurationMs         int64
	TTFTMs             int64
	Usage              ir.Usage
	Cost               float64
	FinishReason       string
	ErrorType          string
	ClientDisconnected bool
	// PrivacySummary is the JSON redaction audit (action + per-kind hit
	// counts), empty when redaction was off or nothing matched. It never
	// carries originals or placeholders.
	PrivacySummary string
	// Warnings is the conversion-degradation detail of this call (P34).
	Warnings []string
	// Attempts is the per-upstream-try detail of this call, in order.
	// Empty when the call never reached an upstream.
	Attempts []Attempt
}

// Attempt outcomes. The vocabulary is the log API's contract: a rotated
// quota refusal, a throttle, a transport failure and a plain upstream
// failure must stay distinguishable after the fact.
const (
	// AttemptSuccess served the request.
	AttemptSuccess = "success"
	// AttemptQuotaCredit ran out of credit upstream.
	AttemptQuotaCredit = "quota_credit"
	// AttemptQuotaWindow exhausted a rate window until its reset.
	AttemptQuotaWindow = "quota_window"
	// AttemptRateLimited was throttled transiently (429/529 class).
	AttemptRateLimited = "rate_limited"
	// AttemptNetworkError failed at the transport layer, or the response
	// body stalled past its watchdog.
	AttemptNetworkError = "network_error"
	// AttemptUpstreamError is every other upstream failure: a refusal
	// unrelated to quota, a truncated stream, a zero-output answer.
	AttemptUpstreamError = "upstream_error"
	// AttemptClientDisconnected ended because the caller went away.
	AttemptClientDisconnected = "client_disconnected"
)

// Session-stickiness marks an attempt can carry.
const (
	// StickyHit served from the session's existing binding.
	StickyHit = "hit"
	// StickyReselected had a binding whose target was unavailable, so
	// routing picked again.
	StickyReselected = "reselected"
)

// Attempt is one upstream try of a call: which provider, model and
// credential were spent, how it ended, and how long it took. It never
// carries request or response content, error text, or any secret.
type Attempt struct {
	// Seq numbers the attempts of one call from 1.
	Seq int
	// ProviderID and ProviderName snapshot the provider that was tried.
	ProviderID   int64
	ProviderName string
	// Model is the public model name that was tried.
	Model string
	// CredentialID is the credential that was spent, 0 when none was.
	CredentialID int64
	// Outcome is one of the Attempt* constants.
	Outcome string
	// ErrorType is the quota verdict kind or gateway error type, when
	// one applies.
	ErrorType string
	// StatusCode is the upstream status when one was reported, else the
	// status the gateway answered with; 0 for a transport failure.
	StatusCode int
	// DurationMs is the time spent on this attempt. The final attempt
	// is measured to the end of the call, so a stream's duration is the
	// stream's, not just its response headers.
	DurationMs int64
	// Sticky is StickyHit, StickyReselected, or empty.
	Sticky string
	// Rotated reports that this attempt's quota verdict sent the call
	// on to another credential.
	Rotated bool
}

// Recorder receives finished calls. Implementations must not block the request
// path: persistence happens off the hot path.
type Recorder interface {
	Record(rec Record)
}
