package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/issueye/ada_prune/internal/gateway/codec"
	"github.com/issueye/ada_prune/internal/gateway/ir"
	"github.com/issueye/ada_prune/internal/gateway/privacy"
	"github.com/issueye/ada_prune/internal/logging"
)

// Limits bounds one data-plane call.
type Limits struct {
	// MaxBodyBytes caps the upstream response the gateway buffers for a
	// non-streaming answer.
	MaxBodyBytes int64
	// StreamIdle aborts a stream that goes quiet for too long. The clock restarts
	// on every event, because a model may legitimately think for minutes.
	StreamIdle time.Duration
	// NonStreamIdle is the same idea for a buffered answer.
	NonStreamIdle time.Duration
}

// DefaultLimits returns sane bounds.
func DefaultLimits() Limits {
	return Limits{
		MaxBodyBytes:  32 << 20,
		StreamIdle:    30 * time.Second,
		NonStreamIdle: 90 * time.Second,
	}
}

// Relay orchestrates one call: decode, route, invoke with credential rotation,
// write back in the caller's protocol, then record.
type Relay struct {
	router   *Router
	recorder Recorder
	log      *logging.Logger
	limits   Limits
	// limitsSource, when set, overrides the static limits per call: the
	// watchdogs are runtime-tunable from the settings page, so a saved value
	// applies to the next request without a restart.
	limitsSource func() Limits
	// privacySource, when set, supplies the redaction policy per call so a
	// saved settings change applies to the next request. Nil means off.
	privacySource func() privacy.Policy
	// privacySaltSource supplies the persistent placeholder salt. It is
	// required whenever the policy is enabled: without it the call fails
	// closed rather than minting per-request placeholders.
	privacySaltSource func() ([]byte, error)
	// defaultModel is used when the request names none.
	defaultModel string
	// live is the in-flight book LiveCalls snapshots for the desktop
	// mini window. It is bookkeeping only: nothing on the data plane
	// reads it back.
	live *liveRegistry
	now  func() time.Time
}

// NewRelay wires a relay.
func NewRelay(router *Router, recorder Recorder, log *logging.Logger, limits Limits) *Relay {
	if limits.MaxBodyBytes <= 0 {
		limits.MaxBodyBytes = DefaultLimits().MaxBodyBytes
	}
	if limits.StreamIdle <= 0 {
		limits.StreamIdle = DefaultLimits().StreamIdle
	}
	if limits.NonStreamIdle <= 0 {
		limits.NonStreamIdle = DefaultLimits().NonStreamIdle
	}
	return &Relay{router: router, recorder: recorder, log: log, limits: limits, live: &liveRegistry{}, now: time.Now}
}

// SetLimitsSource makes the relay read its limits per call from fn, so saved
// watchdog settings reach new requests without a restart. A nil fn keeps the
// static limits the relay was built with.
func (r *Relay) SetLimitsSource(fn func() Limits) { r.limitsSource = fn }

// currentLimits returns the limits this call runs under: the source's answer
// when one is wired and complete, else the static value. A source that leaves
// a field zero is treated as broken, not as "no limit".
func (r *Relay) currentLimits() Limits {
	if r.limitsSource != nil {
		if limits := r.limitsSource(); limits.StreamIdle > 0 && limits.NonStreamIdle > 0 && limits.MaxBodyBytes > 0 {
			return limits
		}
	}
	return r.limits
}

// SetPrivacySource wires the per-call redaction policy. A nil source (the
// default) keeps redaction off and the data plane byte-identical to before.
func (r *Relay) SetPrivacySource(fn func() privacy.Policy) { r.privacySource = fn }

// SetPrivacySaltSource wires the persistent placeholder salt provider
// (the app layer backs it with encrypted storage). Placeholders stay
// stable across requests and restarts, preserving upstream prompt
// caches; a provider error refuses the call (fail closed).
func (r *Relay) SetPrivacySaltSource(fn func() ([]byte, error)) { r.privacySaltSource = fn }

// currentPrivacy returns this call's redaction policy.
func (r *Relay) currentPrivacy() privacy.Policy {
	if r.privacySource == nil {
		return privacy.Policy{Action: privacy.ActionRedact}
	}
	return r.privacySource()
}

// SetDefaultModel configures the fallback model name.
func (r *Relay) SetDefaultModel(name string) { r.defaultModel = name }

// CallRequest is one inbound data-plane call.
type CallRequest struct {
	// Inbound is the protocol the client speaks.
	Inbound ir.Protocol
	// Body is the raw request body, already size-limited.
	Body []byte
	// Endpoint is the path, for logging.
	Endpoint string
	// ClientKeyID is 0 for anonymous calls.
	ClientKeyID int64
	// Session carries the client's session hints.
	Session SessionHints
	// Writer receives the response.
	Writer http.ResponseWriter
	// ModelOverride pins the call to a public model name. A custom endpoint
	// sets it from its target; builtin endpoints leave it empty and route by
	// the model field in Body.
	ModelOverride string
	// Timeout caps one upstream exchange. It is combined with the provider
	// timeout: the shorter positive value wins, zero means "provider only".
	Timeout time.Duration
	// privacySummary is filled in by Call once redaction has run; record
	// copies it into every Record this call files.
	privacySummary string
	// warnings points at the decoded request's warning slice so record can
	// file the final list; set by Call right after decoding.
	warnings *[]string
	// attempts collects the per-try detail invoke appends and the
	// write-back paths amend; record copies it into the Record. A
	// pointer, because CallRequest travels by value.
	attempts *attemptLog
}

// attemptLog is one call's attempt detail under construction.
type attemptLog struct {
	attempts []Attempt
	// finalStart is when the attempt that reached write-back began,
	// so its duration can be measured to the end of the call.
	finalStart time.Time
}

// append files one finished attempt, numbering it in sequence.
func (l *attemptLog) append(attempt Attempt) {
	attempt.Seq = len(l.attempts) + 1
	l.attempts = append(l.attempts, attempt)
}

// amendFinal rewrites the last attempt's ending: a 2xx that later
// truncates, errors in-band or loses its client did not succeed, and
// the log must not claim it did.
func (l *attemptLog) amendFinal(now time.Time, outcome, errorType string, status int) {
	if len(l.attempts) == 0 {
		return
	}
	last := &l.attempts[len(l.attempts)-1]
	last.Outcome = outcome
	if errorType != "" {
		last.ErrorType = errorType
	}
	if status > 0 {
		last.StatusCode = status
	}
	if !l.finalStart.IsZero() {
		last.DurationMs = now.Sub(l.finalStart).Milliseconds()
	}
}

// Call serves one request. Errors are written to the response; the return value
// reports whether the call succeeded for metrics purposes.
func (r *Relay) Call(ctx context.Context, in CallRequest) bool {
	started := r.now()
	w := in.Writer

	callCodec, err := codec.Get(in.Inbound)
	if err != nil {
		r.writeError(w, in.Inbound, NewClientError(http.StatusBadRequest, "unsupported inbound protocol"))
		return false
	}

	req, err := callCodec.DecodeRequest(in.Body)
	if err != nil {
		r.writeError(w, in.Inbound, InvalidRequest("", err.Error()))
		return false
	}
	in.warnings = &req.Warnings
	if len(req.Warnings) > 0 {
		w.Header().Set("X-Prune-Warnings", warningsHeader(req.Warnings))
	}
	// The body's prompt_cache_key is a session clue too: clients that
	// set it for prompt caching are exactly the ones affinity helps,
	// and they rarely also send a session header.
	if in.Session.PromptCacheKey == "" && req.Metadata != nil {
		if key, ok := req.Metadata["prompt_cache_key"].(string); ok {
			in.Session.PromptCacheKey = key
		}
	}
	if in.Session.ClientKeyID == 0 {
		in.Session.ClientKeyID = in.ClientKeyID
	}
	in.attempts = &attemptLog{}

	modelName := in.ModelOverride
	if modelName == "" {
		modelName = req.Model
	}
	if modelName == "" {
		modelName = r.defaultModel
	}
	if modelName == "" {
		r.writeError(w, in.Inbound, InvalidRequest("model", "model is required"))
		return false
	}

	route, err := r.router.Resolve(modelName, in.Session)
	if err != nil {
		r.writeError(w, in.Inbound, routeError(err, modelName))
		return false
	}

	// Capability checks happen before any upstream call: paying for a request the
	// adapter cannot honour would be worse than refusing it.
	if problem := capabilityProblem(req, route, in.Inbound); problem != nil {
		r.writeError(w, in.Inbound, problem)
		return false
	}

	// Privacy redaction runs on the neutral IR, after routing and the
	// capability check, before anything reaches an adapter. A policy that
	// cannot be honoured fails closed: forwarding the original text would
	// silently void the operator's setting.
	var privacySession *privacy.Session
	if policy := r.currentPrivacy(); policy.Enabled {
		var salt []byte
		var saltErr error
		if r.privacySaltSource == nil {
			saltErr = errors.New("gateway: privacy salt source not configured")
		} else {
			salt, saltErr = r.privacySaltSource()
		}
		var session *privacy.Session
		err := saltErr
		if err == nil {
			session, err = privacy.NewSession(policy, salt)
		}
		if err != nil {
			failure := NewClientError(http.StatusInternalServerError,
				"privacy redaction unavailable; request refused")
			r.writeError(w, in.Inbound, failure)
			r.record(in, route, Credential{}, Record{
				TS: started.UnixMilli(), StatusCode: failure.Status, Stream: req.Stream,
				DurationMs: r.now().Sub(started).Milliseconds(), ErrorType: "privacy_failed",
			})
			return false
		}
		if policy.Action == privacy.ActionRedact {
			session.ApplyRequest(req)
		} else {
			session.ScanRequest(req)
		}
		summary := session.Summary()
		if summary.Total() > 0 {
			if raw, err := json.Marshal(summary); err == nil {
				in.privacySummary = string(raw)
			}
		}
		if policy.Action == privacy.ActionBlock && summary.Total() > 0 {
			kinds := make([]string, 0, len(summary.KindsHit()))
			for _, kind := range summary.KindsHit() {
				kinds = append(kinds, string(kind))
			}
			failure := &ClientError{
				Status: http.StatusBadRequest,
				Type:   "invalid_request_error",
				Code:   "privacy_blocked",
				Message: "request blocked by privacy policy: sensitive content detected (" +
					strings.Join(kinds, ", ") + ")",
			}
			r.writeError(w, in.Inbound, failure)
			r.record(in, route, Credential{}, Record{
				TS: started.UnixMilli(), StatusCode: failure.Status, Stream: req.Stream,
				DurationMs: r.now().Sub(started).Milliseconds(), ErrorType: "privacy_blocked",
			})
			return false
		}
		if policy.Action == privacy.ActionRedact && policy.Restore {
			privacySession = session
		}
	}

	// Upstreams address models by their own name, not the gateway's public one.
	req.Model = route.Model.UpstreamName

	// Register the call as in flight for the whole upstream exchange —
	// invoke, streaming or buffered write-back — so the desktop mini
	// window can name the model being called. The defer covers every
	// exit below: invoke failure, stream truncation, client disconnect.
	// Refusals above (routing, capability, privacy block) never reach an
	// upstream and are not registered. A route model shows the member
	// model's public name, the one actually serving.
	if r.live != nil {
		done := r.live.register(LiveCall{
			Model:     route.Model.PublicName,
			Provider:  route.Provider.Name,
			StartedAt: r.now(),
			Stream:    req.Stream,
		})
		defer done()
	}

	resp, credential, herr := r.invoke(ctx, route, req, in.Session, in.Timeout, in.attempts)
	if herr != nil {
		r.writeError(w, in.Inbound, herr)
		r.record(in, route, credential, Record{
			TS: started.UnixMilli(), StatusCode: herr.Status, Stream: req.Stream,
			DurationMs: r.now().Sub(started).Milliseconds(), ErrorType: herr.Type,
		})
		return false
	}
	defer func() { _ = resp.Body.Close() }()

	// Content negotiation: a client that asked for a stream and one that did not
	// take different paths, but both end in the same recorder.
	if req.Stream {
		return r.stream(ctx, w, in, route, credential, resp, req, started, privacySession)
	}
	return r.buffered(ctx, w, in, route, credential, resp, req, started, privacySession)
}

// effectiveTimeout merges the provider and endpoint timeouts. Both are caps, so
// the shorter positive value wins; zero means "not configured".
func effectiveTimeout(providerMs int, endpoint time.Duration) time.Duration {
	provider := time.Duration(providerMs) * time.Millisecond
	switch {
	case provider > 0 && endpoint > 0:
		if endpoint < provider {
			return endpoint
		}
		return provider
	case provider > 0:
		return provider
	default:
		return endpoint
	}
}

// invoke sends the request, rotating credentials when the vendor says the account
// is exhausted. Rotation is quota-only: a throttle or a transport failure
// ends the request (retrying could double-bill) and instead benches the
// credential for later requests via the cooldown tracker. Every try is
// filed into attempts; the try that reaches write-back is filed as a
// provisional success the write-back path may still amend.
func (r *Relay) invoke(ctx context.Context, route *Route, req *ir.ChatRequest,
	session SessionHints, endpointTimeout time.Duration, attempts *attemptLog) (*http.Response, Credential, *ClientError) {
	quota, hasQuota := route.Adapter.(QuotaPolicy)
	tried := map[int64]bool{}
	var lastCredential Credential
	timeout := effectiveTimeout(route.Provider.TimeoutMs, endpointTimeout)

	file := func(credential Credential, outcome, errorType string, status int, began time.Time, rotated bool) {
		if attempts == nil {
			return
		}
		attempts.append(Attempt{
			ProviderID:   route.Provider.ID,
			ProviderName: route.Provider.Name,
			Model:        route.Model.PublicName,
			CredentialID: credential.ID,
			Outcome:      outcome,
			ErrorType:    errorType,
			StatusCode:   status,
			DurationMs:   r.now().Sub(began).Milliseconds(),
			Sticky:       route.Sticky,
			Rotated:      rotated,
		})
	}

	for i := 0; i < len(route.Credentials); i++ {
		credential := route.Credentials[i]
		if tried[credential.ID] {
			continue
		}
		tried[credential.ID] = true
		lastCredential = credential
		began := r.now()

		callCtx := ctx
		var cancel context.CancelFunc
		if timeout > 0 {
			callCtx, cancel = context.WithTimeout(ctx, timeout)
		}

		resp, err := route.Adapter.Do(callCtx, &InvokeRequest{
			Provider:   route.Provider,
			Credential: credential,
			Model:      route.Model,
			Request:    req,
			Session:    session,
		})
		if err != nil {
			if cancel != nil {
				cancel()
			}
			if ctx.Err() != nil {
				// The caller went away; that says nothing about the
				// credential, so no cooldown strike.
				file(credential, AttemptClientDisconnected, "", 0, began, false)
				return nil, credential, NewClientError(http.StatusBadGateway, "request cancelled")
			}
			r.router.StrikeNetwork(credential.ID)
			file(credential, AttemptNetworkError, "upstream_error", 0, began, false)
			return nil, credential, &ClientError{
				Status:     http.StatusBadGateway,
				Type:       "upstream_error",
				Message:    "upstream request failed: " + err.Error(),
				RetryAfter: 10,
			}
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			// The provider timeout must cover the whole exchange, not just the
			// response headers: cancelling right after Do returns would make
			// every body read fail with "context canceled".
			if cancel != nil {
				resp.Body = &cancelOnCloseBody{ReadCloser: resp.Body, cancel: cancel}
			}
			r.router.Touch(credential.ID)
			if attempts != nil {
				attempts.finalStart = began
			}
			file(credential, AttemptSuccess, "", resp.StatusCode, began, false)
			return resp, credential, nil
		}

		body := readLimited(resp.Body, 64<<10)
		_ = resp.Body.Close()
		if cancel != nil {
			cancel()
		}

		verdict := QuotaVerdict{Kind: QuotaNone}
		if hasQuota {
			verdict = quota.Classify(resp.StatusCode, []byte(body))
		}
		// A 429/529 the adapter did not classify is still a transient
		// throttle for cooldown and attempt purposes. It never rotates:
		// rotation stays the adapter's explicit quota call.
		synthesized := false
		if verdict.Kind == QuotaNone && (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == 529) {
			verdict = QuotaVerdict{Kind: QuotaRateLimit}
			synthesized = true
		}

		rotate := hasQuota && !synthesized && quota.RotateOn(verdict.Kind)
		rotated := rotate && i < len(route.Credentials)-1
		outcome, errorType := attemptOutcome(verdict)
		failure := MapUpstreamStatus(resp.StatusCode, []byte(body))
		if errorType == "" {
			errorType = failure.Type
		}
		file(credential, outcome, errorType, resp.StatusCode, began, rotated)
		if verdict.Kind != QuotaNone {
			r.applyQuotaVerdict(route, credential, verdict)
		}
		if !rotated {
			return nil, credential, failure
		}
	}

	return nil, lastCredential, NewClientError(http.StatusTooManyRequests,
		"no upstream credential is currently available")
}

// attemptOutcome maps a quota verdict onto the attempt vocabulary. A
// verdict-less refusal is a plain upstream error; its error type comes
// from the mapped client error.
func attemptOutcome(verdict QuotaVerdict) (outcome, errorType string) {
	switch verdict.Kind {
	case QuotaCredit:
		return AttemptQuotaCredit, string(QuotaCredit)
	case QuotaWindow:
		return AttemptQuotaWindow, string(QuotaWindow)
	case QuotaRateLimit:
		return AttemptRateLimited, string(QuotaRateLimit)
	default:
		return AttemptUpstreamError, ""
	}
}

// applyQuotaVerdict records what a quota verdict means for the credential:
// credit exhaustion persists, a window block lives in memory until reset, and
// a transient throttle benches the credential in the cooldown tracker. It is
// the single bookkeeping path for every refusal shape — non-2xx in invoke,
// and error events decoded out of a 2xx body in stream/buffered, where the
// current request can no longer rotate but the next one must not pick the
// same dead credential. The three mechanisms never double-count: a credit
// or window verdict earns no cooldown strike on top of its own record.
func (r *Relay) applyQuotaVerdict(route *Route, credential Credential, verdict QuotaVerdict) {
	switch verdict.Kind {
	case QuotaCredit:
		if err := r.router.MarkCredentialExhausted(credential.ID); err != nil {
			r.log.Warn("Cannot mark credential exhausted", map[string]any{
				"credentialId": credential.ID, "error": err.Error(),
			})
		}
		r.log.Warn("Upstream credit exhausted", map[string]any{
			"credentialId": credential.ID, "provider": route.Provider.Name,
		})
	case QuotaWindow:
		r.router.BlockWindow(credential.ID, verdict.Window, verdict.Until)
		r.log.Warn("Upstream window exhausted", map[string]any{
			"credentialId": credential.ID, "provider": route.Provider.Name,
			"window": verdict.Window, "until": verdict.Until,
		})
	case QuotaRateLimit:
		r.router.StrikeRateLimit(credential.ID)
		r.log.Warn("Upstream rate limited; credential cooling down", map[string]any{
			"credentialId": credential.ID, "provider": route.Provider.Name,
		})
	}
}

// applyQuotaError applies the verdict an adapter decoded out of a 2xx body,
// when the error carries one, and returns the verdict plus the upstream
// status it reported so the attempt log can name the real ending. A
// verdict-less 429/529 still counts as a throttle, as in invoke.
func (r *Relay) applyQuotaError(route *Route, credential Credential, err error) (QuotaVerdict, int) {
	verdict, _ := QuotaVerdictOf(err)
	status := 0
	var upstreamErr *UpstreamError
	if errors.As(err, &upstreamErr) {
		status = upstreamErr.Status
	}
	if verdict.Kind == QuotaNone && (status == http.StatusTooManyRequests || status == 529) {
		verdict = QuotaVerdict{Kind: QuotaRateLimit}
	}
	if verdict.Kind != QuotaNone {
		r.applyQuotaVerdict(route, credential, verdict)
	}
	return verdict, status
}

// amendAttempt rewrites the final attempt's ending from a write-back
// failure, naming the quota verdict when one decided it.
func (r *Relay) amendAttempt(in CallRequest, verdict QuotaVerdict, upstreamStatus int,
	outcome, errorType string, status int) {
	if in.attempts == nil {
		return
	}
	if verdict.Kind != QuotaNone {
		outcome, errorType = attemptOutcome(verdict)
		if upstreamStatus > 0 {
			status = upstreamStatus
		}
	}
	in.attempts.amendFinal(r.now(), outcome, errorType, status)
}

// succeedAttempt closes a call that served: the final attempt's
// duration runs to now, the session binding is earned, and the
// credential's cooldown strikes are forgiven.
func (r *Relay) succeedAttempt(in CallRequest, route *Route, credential Credential) {
	if in.attempts != nil {
		in.attempts.amendFinal(r.now(), AttemptSuccess, "", 0)
	}
	r.router.BindSession(route, credential.ID)
	r.router.ClearCooldown(credential.ID)
}

// cancelOnCloseBody ties a provider timeout to the response body's lifetime.
// The timeout is released only when the body closes, so a slow answer is still
// bounded while the bytes are being read.
type cancelOnCloseBody struct {
	io.ReadCloser
	cancel context.CancelFunc
	once   sync.Once
}

// Close closes the body and releases the request context.
func (b *cancelOnCloseBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(b.cancel)
	return err
}

// stream forwards the answer as the client's protocol expects it.
func (r *Relay) stream(ctx context.Context, w http.ResponseWriter, in CallRequest,
	route *Route, credential Credential, resp *http.Response, req *ir.ChatRequest, started time.Time,
	privacySession *privacy.Session) bool {
	limits := r.currentLimits()
	encoder, err := codec.Get(in.Inbound)
	if err != nil {
		r.writeError(w, in.Inbound, NewClientError(http.StatusBadRequest, "unsupported inbound protocol"))
		return false
	}

	// Headers must be sent before the first byte of the body.
	writeStreamHeaders(w, in.Inbound)
	streamEncoder := encoder.NewStreamEncoder(w)
	decoder := route.Adapter.DecodeStream(resp.Body, &InvokeRequest{
		Provider: route.Provider, Credential: credential, Model: route.Model, Request: req, Session: in.Session,
	})

	var (
		usage  ir.Usage
		finish string
		ttft   int64
	)

	ticks, stop := pumpChunks(ctx, decoder)
	defer stop()

	// One timer for the whole stream: resetting it on every upstream event
	// measures time since the last event, which is what "idle" means. A fresh
	// time.After per iteration would leak a timer per chunk.
	idle := time.NewTimer(limits.StreamIdle)
	defer idle.Stop()

	// Placeholder restoration for the stream: one restorer per logical
	// stream (a text block, one tool call's arguments), because a
	// placeholder may be split across chunk boundaries. Held tails are
	// flushed as synthetic chunks just before the finish chunk, so the
	// client never sees a truncated placeholder or loses the tail.
	type pendingRestore struct {
		restorer *privacy.StreamRestorer
		template ir.StreamChunk
	}
	restorers := map[string]*pendingRestore{}
	var restorerOrder []string
	restorerFor := func(key string, template ir.StreamChunk) *pendingRestore {
		if existing, ok := restorers[key]; ok {
			existing.template = template
			return existing
		}
		created := &pendingRestore{restorer: privacySession.NewStreamRestorer(), template: template}
		restorers[key] = created
		restorerOrder = append(restorerOrder, key)
		return created
	}
	writeChunk := func(chunk *ir.StreamChunk) bool {
		if err := streamEncoder.Write(chunk); err != nil {
			// Writing to a gone client: stop reading upstream.
			r.amendAttempt(in, QuotaVerdict{}, 0, AttemptClientDisconnected, "", 200)
			r.record(in, route, credential, Record{
				TS: started.UnixMilli(), StatusCode: 200, Stream: true, TTFTMs: ttft,
				Usage: usage, FinishReason: finish, ClientDisconnected: true,
				DurationMs: r.now().Sub(started).Milliseconds(),
			})
			return false
		}
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		return true
	}
	flushRestorers := func() bool {
		for _, key := range restorerOrder {
			pending := restorers[key]
			tail := pending.restorer.Flush()
			if tail == "" {
				continue
			}
			chunk := pending.template
			if chunk.Kind == ir.ChunkToolCall {
				chunk.ArgsDelta = tail
				chunk.ArgsComplete = ""
			} else {
				chunk.Text = tail
			}
			if !writeChunk(&chunk) {
				return false
			}
		}
		return true
	}

	// fail reports why the stream stopped, in-band because the status line is
	// already gone. It never writes the protocol's success terminator: a
	// truncated or timed-out answer must not look complete.
	// An empty outcome means the caller already amended the attempt
	// with a more specific ending (a quota verdict) than fail knows.
	fail := func(status int, failure *ClientError, errorType, outcome string) bool {
		if outcome != "" {
			r.amendAttempt(in, QuotaVerdict{}, 0, outcome, errorType, status)
		}
		_ = writeInBandError(w, in.Inbound, failure)
		streamEncoder.Abort()
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		r.record(in, route, credential, Record{
			TS: started.UnixMilli(), StatusCode: status, Stream: true, TTFTMs: ttft,
			Usage: usage, FinishReason: finish, ErrorType: errorType,
			DurationMs: r.now().Sub(started).Milliseconds(),
		})
		return false
	}

	for {
		select {
		case <-ctx.Done():
			r.amendAttempt(in, QuotaVerdict{}, 0, AttemptClientDisconnected, "", 200)
			r.record(in, route, credential, Record{
				TS: started.UnixMilli(), StatusCode: 200, Stream: true, TTFTMs: ttft,
				Usage: usage, FinishReason: finish, ClientDisconnected: true,
				DurationMs: r.now().Sub(started).Milliseconds(),
			})
			return false

		case <-idle.C:
			// The upstream went quiet. Abort it, then tell the client in-band
			// so it does not wait forever on a dead stream.
			r.log.Warn("Upstream stream idle timeout", map[string]any{
				"provider": route.Provider.Name, "model": route.Model.PublicName,
				"idleMs": limits.StreamIdle.Milliseconds(),
			})
			return fail(http.StatusGatewayTimeout, &ClientError{
				Status:     http.StatusGatewayTimeout,
				Type:       "upstream_error",
				Message:    "upstream stream went idle",
				RetryAfter: 10,
			}, "stream_idle_timeout", AttemptNetworkError)

		case result, ok := <-ticks:
			if !ok {
				// The decoder's channel closed. A missing finish reason, or a
				// finish that names an upstream failure, is not a completed
				// answer no matter how much content went out.
				if failure := completionFailure(finish); failure != nil {
					r.log.Warn("Upstream stream ended without a usable finish", map[string]any{
						"provider": route.Provider.Name,
						"model":    route.Model.PublicName,
						"finish":   finish,
						"output":   usage.CompletionTokens,
					})
					return fail(failure.Status, failure, "upstream_stream_error", AttemptUpstreamError)
				}
				if err := streamEncoder.Close(); err != nil {
					// Writing to a gone client: stop reading upstream.
					r.amendAttempt(in, QuotaVerdict{}, 0, AttemptClientDisconnected, "", 200)
					r.record(in, route, credential, Record{
						TS: started.UnixMilli(), StatusCode: 200, Stream: true, TTFTMs: ttft,
						Usage: usage, FinishReason: finish, ClientDisconnected: true,
						DurationMs: r.now().Sub(started).Milliseconds(),
					})
					return false
				}
				if flusher, ok := w.(http.Flusher); ok {
					flusher.Flush()
				}
				r.succeedAttempt(in, route, credential)
				r.record(in, route, credential, Record{
					TS: started.UnixMilli(), StatusCode: http.StatusOK, Stream: true, TTFTMs: ttft,
					Usage: usage, FinishReason: finish,
					DurationMs: r.now().Sub(started).Milliseconds(),
				})
				return true
			}

			// Any upstream event restarts the idle clock.
			resetIdle(idle, limits.StreamIdle)

			if result.err != nil {
				// The decoder's contract: io.EOF is the end of a complete
				// stream, not a failure. The closed channel is handled next.
				if errors.Is(result.err, io.EOF) {
					continue
				}
				if isTimeoutErr(result.err) {
					// The provider or endpoint deadline fired mid-stream.
					// Report a timeout, never a completed answer.
					r.log.Warn("Upstream stream timed out", map[string]any{
						"provider": route.Provider.Name,
						"model":    route.Model.PublicName,
					})
					return fail(http.StatusGatewayTimeout, &ClientError{
						Status:     http.StatusGatewayTimeout,
						Type:       "upstream_error",
						Message:    "upstream stream timed out",
						RetryAfter: 10,
					}, "upstream_stream_timeout", AttemptNetworkError)
				}
				// Say why in the log: the in-band error reaches the one client
				// already reading the stream, the log reaches the operator.
				// An error event can carry a quota verdict (credit gone, window
				// exhausted): record it before failing, so the next request does
				// not pick the same credential. This request cannot rotate —
				// the stream headers are already gone.
				verdict, upstreamStatus := r.applyQuotaError(route, credential, result.err)
				r.log.Warn("Upstream stream error", map[string]any{
					"provider": route.Provider.Name,
					"model":    route.Model.PublicName,
					"error":    result.err.Error(),
				})
				r.amendAttempt(in, verdict, upstreamStatus, AttemptUpstreamError, "upstream_stream_error", http.StatusBadGateway)
				return fail(http.StatusBadGateway,
					NewClientError(http.StatusBadGateway, result.err.Error()),
					"upstream_stream_error", "")
			}

			chunk := result.chunk
			// TTFT is time to first output token of any kind, thinking
			// included: output usage counts reasoning tokens, so excluding
			// the thinking phase would inflate tokensPerSecond.
			switch chunk.Kind {
			case ir.ChunkText, ir.ChunkThinking, ir.ChunkToolCall:
				if ttft == 0 {
					ttft = r.now().Sub(started).Milliseconds()
				}
			case ir.ChunkUsage:
				if chunk.Usage != nil {
					usage = *chunk.Usage
				}
			case ir.ChunkFinish:
				finish = chunk.FinishReason
				// A finish that names a failure ends the answer here: emitting
				// it as a normal finish frame would claim a completion the
				// upstream never delivered.
				if failure := completionFailure(finish); failure != nil {
					r.log.Warn("Upstream stream reported a failed finish", map[string]any{
						"provider": route.Provider.Name,
						"model":    route.Model.PublicName,
						"finish":   finish,
					})
					return fail(failure.Status, failure, "upstream_stream_error", AttemptUpstreamError)
				}
			}
			if chunk.Kind == ir.ChunkDone {
				continue
			}
			if privacySession != nil && privacySession.HasPlaceholders() {
				switch chunk.Kind {
				case ir.ChunkText:
					pending := restorerFor("text/"+itoa(chunk.Index), *chunk)
					chunk.Text = pending.restorer.Push(chunk.Text)
					if chunk.Text == "" {
						continue // held: may be half a placeholder
					}
				case ir.ChunkToolCall:
					key := "tool/" + chunk.ToolCallID + "/" + itoa(chunk.Index)
					pending := restorerFor(key, *chunk)
					if chunk.ArgsComplete != "" {
						chunk.ArgsComplete = pending.restorer.Flush() +
							privacySession.RestoreText(chunk.ArgsComplete)
					} else {
						chunk.ArgsDelta = pending.restorer.Push(chunk.ArgsDelta)
						if chunk.ArgsDelta == "" {
							continue
						}
					}
				case ir.ChunkFinish:
					if !flushRestorers() {
						return false
					}
				}
			}
			if !writeChunk(chunk) {
				return false
			}
		}
	}
}

// completionFailure reports the failure a closed stream ended with, or nil when
// it completed normally. Forwarding the terminator for any other case would
// tell the client the answer is complete when it is not.
func completionFailure(finish string) *ClientError {
	switch finish {
	case "":
		return TruncatedStreamError("missing finish reason")
	case ir.FinishError:
		return TruncatedStreamError("upstream reported an error")
	case ir.FinishUpstreamError:
		return TruncatedStreamError("upstream connection failed")
	default:
		return nil
	}
}

// resetIdle restarts an idle watchdog, draining a tick that fired but was not
// observed before the reset.
func resetIdle(t *time.Timer, d time.Duration) {
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
	t.Reset(d)
}

type chunkResult struct {
	chunk *ir.StreamChunk
	err   error
}

// pumpChunks reads the decoder on a goroutine so the caller can enforce an idle
// timeout and client cancellation. The returned stop function aborts it.
func pumpChunks(ctx context.Context, decoder StreamDecoder) (<-chan chunkResult, func()) {
	out := make(chan chunkResult)
	done := make(chan struct{})
	go func() {
		defer close(out)
		for {
			chunk, err := decoder.Next()
			select {
			case out <- chunkResult{chunk: chunk, err: err}:
			case <-done:
				return
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	var once bool
	return out, func() {
		if once {
			return
		}
		once = true
		close(done)
	}
}

// errBodyIdle means an upstream held a buffered response open past the
// non-streaming watchdog.
var errBodyIdle = errors.New("upstream response body idle timeout")

// isTimeoutErr reports whether a read failed because a deadline passed, however
// the transport wrapped it.
func isTimeoutErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// buffered serves a non-streaming client from the upstream body.
func (r *Relay) buffered(ctx context.Context, w http.ResponseWriter, in CallRequest, route *Route,
	credential Credential, resp *http.Response, req *ir.ChatRequest, started time.Time,
	privacySession *privacy.Session) bool {
	limits := r.currentLimits()
	raw, err := readBodyWithIdle(resp.Body, limits.MaxBodyBytes, limits.NonStreamIdle)
	if err != nil && ctx.Err() != nil {
		r.amendAttempt(in, QuotaVerdict{}, 0, AttemptClientDisconnected, "", 200)
		r.record(in, route, credential, Record{
			TS: started.UnixMilli(), StatusCode: 200, ClientDisconnected: true,
			DurationMs: r.now().Sub(started).Milliseconds(),
		})
		return false
	}
	if errors.Is(err, errBodyIdle) || isTimeoutErr(err) {
		failure := &ClientError{
			Status:     http.StatusGatewayTimeout,
			Type:       "upstream_error",
			Message:    "upstream response timed out",
			RetryAfter: 10,
		}
		r.router.StrikeNetwork(credential.ID)
		r.amendAttempt(in, QuotaVerdict{}, 0, AttemptNetworkError, "upstream_read_timeout", failure.Status)
		r.writeError(w, in.Inbound, failure)
		r.record(in, route, credential, Record{
			TS: started.UnixMilli(), StatusCode: failure.Status, ErrorType: "upstream_read_timeout",
			DurationMs: r.now().Sub(started).Milliseconds(),
		})
		return false
	}
	if err != nil {
		r.router.StrikeNetwork(credential.ID)
		r.amendAttempt(in, QuotaVerdict{}, 0, AttemptNetworkError, "upstream_read_error", http.StatusBadGateway)
		r.writeError(w, in.Inbound, NewClientError(http.StatusBadGateway, "reading upstream response: "+err.Error()))
		r.record(in, route, credential, Record{
			TS: started.UnixMilli(), StatusCode: 502, ErrorType: "upstream_read_error",
			DurationMs: r.now().Sub(started).Milliseconds(),
		})
		return false
	}

	canonical, err := route.Adapter.DecodeResponse(raw, &InvokeRequest{
		Provider: route.Provider, Credential: credential, Model: route.Model, Request: req, Session: in.Session,
	})
	if err != nil {
		// Same bookkeeping as the stream path: an error document inside a
		// 2xx body can still mean the credential is exhausted.
		verdict, upstreamStatus := r.applyQuotaError(route, credential, err)
		failure := TruncatedStreamError(err.Error())
		r.amendAttempt(in, verdict, upstreamStatus, AttemptUpstreamError, failure.Type, failure.Status)
		r.writeError(w, in.Inbound, failure)
		r.record(in, route, credential, Record{
			TS: started.UnixMilli(), StatusCode: failure.Status, ErrorType: failure.Type,
			DurationMs: r.now().Sub(started).Milliseconds(),
		})
		return false
	}

	outCodec, err := codec.Get(in.Inbound)
	if err != nil {
		r.writeError(w, in.Inbound, NewClientError(http.StatusBadRequest, "unsupported inbound protocol"))
		return false
	}
	if privacySession != nil {
		privacySession.RestoreResponse(canonical)
	}
	// Zero-output answers are a retryable upstream failure, not a valid empty
	// response: returning 200 would make clients store an empty turn.
	if canonical.Usage.CompletionTokens == 0 && canonical.Text() == "" && len(canonical.ToolCalls) == 0 {
		failure := &ClientError{
			Status:     http.StatusTooManyRequests,
			Type:       "rate_limit_error",
			Message:    "upstream produced no output",
			RetryAfter: 10,
		}
		r.amendAttempt(in, QuotaVerdict{}, 0, AttemptUpstreamError, failure.Type, failure.Status)
		r.writeError(w, in.Inbound, failure)
		r.record(in, route, credential, Record{
			TS: started.UnixMilli(), StatusCode: failure.Status, ErrorType: failure.Type,
			DurationMs: r.now().Sub(started).Milliseconds(),
		})
		return false
	}

	body, err := outCodec.EncodeResponse(canonical)
	if err != nil {
		r.amendAttempt(in, QuotaVerdict{}, 0, AttemptUpstreamError, "upstream_error", http.StatusBadGateway)
		r.writeError(w, in.Inbound, NewClientError(http.StatusBadGateway, "encoding response: "+err.Error()))
		r.record(in, route, credential, Record{
			TS: started.UnixMilli(), StatusCode: http.StatusBadGateway, ErrorType: "upstream_error",
			DurationMs: r.now().Sub(started).Milliseconds(),
		})
		return false
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Provider", route.Provider.Name)
	w.Header().Set("X-Model", route.Model.PublicName)
	w.Header().Set("X-Usage-Tokens", usageHeader(canonical.Usage))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)

	cost := Cost(route.Model, canonical.Usage)
	r.succeedAttempt(in, route, credential)
	r.record(in, route, credential, Record{
		TS: started.UnixMilli(), StatusCode: 200, Usage: canonical.Usage, Cost: cost,
		FinishReason: canonical.FinishReason,
		DurationMs:   r.now().Sub(started).Milliseconds(),
	})
	return true
}

// readBodyWithIdle buffers at most limit bytes of an upstream body, aborting
// when the upstream goes quiet longer than idle. A provider timeout is optional,
// so without this watchdog a stalled non-streaming response would hang until the
// client gives up.
func readBodyWithIdle(body io.Reader, limit int64, idle time.Duration) ([]byte, error) {
	limited := io.LimitReader(body, limit)
	if idle <= 0 {
		return io.ReadAll(limited)
	}
	type result struct {
		raw []byte
		err error
	}
	done := make(chan result, 1)
	go func() {
		raw, err := io.ReadAll(limited)
		done <- result{raw: raw, err: err}
	}()
	timer := time.NewTimer(idle)
	defer timer.Stop()
	select {
	case res := <-done:
		return res.raw, res.err
	case <-timer.C:
		return nil, errBodyIdle
	}
}

// writeStreamHeaders sets the SSE headers for the client's protocol.
func writeStreamHeaders(w http.ResponseWriter, in ir.Protocol) {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	if in != ir.ProtoOpenAIResponses {
		// Responses streams are also SSE; the header name is kept for clarity.
	}
	w.WriteHeader(http.StatusOK)
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
}

// writeInBandError emits an error frame after the stream has started.
func writeInBandError(w http.ResponseWriter, in ir.Protocol, failure *ClientError) error {
	payload := EncodeClientError(in, failure)
	if in == ir.ProtoAnthropic {
		_, err := w.Write([]byte("event: error\ndata: " + string(payload) + "\n\n"))
		return err
	}
	_, err := w.Write([]byte("data: " + string(payload) + "\n\n"))
	return err
}

// writeError renders a failure with the status still changeable.
func (r *Relay) writeError(w http.ResponseWriter, in ir.Protocol, failure *ClientError) {
	if failure == nil {
		failure = NewClientError(http.StatusInternalServerError, "internal error")
	}
	if failure.RetryAfter > 0 {
		w.Header().Set("Retry-After", itoa(failure.RetryAfter))
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(failure.Status)
	_, _ = w.Write(EncodeClientError(in, failure))
}

// record files one call, never blocking the response on persistence.
func (r *Relay) record(in CallRequest, route *Route, credential Credential, rec Record) {
	if r.recorder == nil {
		return
	}
	rec.PrivacySummary = in.privacySummary
	if in.warnings != nil && len(*in.warnings) > 0 {
		rec.Warnings = append([]string(nil), (*in.warnings)...)
	}
	rec.Endpoint = in.Endpoint
	rec.InProtocol = in.Inbound
	rec.ClientKeyID = in.ClientKeyID
	if route != nil {
		rec.ProviderID = route.Provider.ID
		rec.ProviderKind = string(route.Provider.Kind)
		rec.Model = route.Model.PublicName
	}
	rec.CredentialID = credential.ID
	if in.attempts != nil && len(in.attempts.attempts) > 0 {
		rec.Attempts = append([]Attempt(nil), in.attempts.attempts...)
	}
	if rec.TS == 0 {
		rec.TS = r.now().UnixMilli()
	}
	r.recorder.Record(rec)
}

// capabilityProblem refuses a request the adapter cannot serve before spending an
// upstream call.
func capabilityProblem(req *ir.ChatRequest, route *Route, inbound ir.Protocol) *ClientError {
	caps := route.Adapter.Capabilities()
	if req.ResponseFormat.Constrained() && !caps.StructuredOutput {
		param := "response_format"
		if inbound == ir.ProtoOpenAIResponses {
			param = "text.format"
		}
		return InvalidRequest(param, "the selected model does not support structured output ("+req.ResponseFormat.Type+")")
	}
	if req.Stream && !caps.Stream {
		return InvalidRequest("stream", "the selected model does not support streaming")
	}
	if len(req.Tools) > 0 && (!caps.Tools || !route.Model.SupportsTools) {
		return InvalidRequest("tools", "the selected model does not support tools")
	}
	for _, m := range req.Messages {
		for _, b := range m.Blocks {
			if b.Type == ir.BlockImage && (!caps.Vision || !route.Model.SupportsVision) {
				return InvalidRequest("messages", "the selected model does not support images")
			}
		}
	}
	return nil
}

// routeError maps a resolution failure onto a client error.
func routeError(err error, model string) *ClientError {
	switch {
	case errors.Is(err, ErrModelNotFound), errors.Is(err, ErrRouteModelNotFound):
		return &ClientError{
			Status:  http.StatusNotFound,
			Type:    "not_found_error",
			Message: "model " + model + " is not available",
			Code:    "model_not_found",
		}
	case errors.Is(err, ErrNoCredential):
		retryAfter := 30
		var noCredential *NoCredentialError
		if errors.As(err, &noCredential) && noCredential.RetryAfter > 0 {
			retryAfter = noCredential.RetryAfter
		}
		return &ClientError{
			Status:     http.StatusTooManyRequests,
			Type:       "rate_limit_error",
			Message:    "no upstream credential is currently available",
			RetryAfter: retryAfter,
		}
	case errors.As(err, new(*AdapterError)):
		return NewClientError(http.StatusInternalServerError, err.Error())
	default:
		return NewClientError(http.StatusBadGateway, err.Error())
	}
}

// Cost computes the price of one call from the model's per-million-token prices.
func Cost(model ModelRef, usage ir.Usage) float64 {
	uncached := usage.PromptTokens - usage.CachedTokens
	if uncached < 0 {
		uncached = 0
	}
	cachedPrice := model.CachedInputPrice
	if cachedPrice == 0 {
		cachedPrice = model.InputPrice
	}
	const perMillion = 1_000_000
	return float64(uncached)/perMillion*model.InputPrice +
		float64(usage.CachedTokens)/perMillion*cachedPrice +
		float64(usage.CompletionTokens)/perMillion*model.OutputPrice
}

// usageHeader renders "in,out,cached" for the response headers.
func usageHeader(u ir.Usage) string {
	return itoa(u.PromptTokens) + "," + itoa(u.CompletionTokens) + "," + itoa(u.CachedTokens)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// readLimited reads at most n bytes of a body.
func readLimited(r io.Reader, n int64) string {
	if n <= 0 {
		n = 1 << 20
	}
	raw, err := io.ReadAll(io.LimitReader(r, n))
	if err != nil {
		return string(raw)
	}
	return string(raw)
}

// warningsHeader renders conversion warnings for the X-Prune-Warnings
// response header: a count plus the first warning, truncated. The full
// list lands in the request log.
func warningsHeader(warnings []string) string {
	first := warnings[0]
	if len(first) > 200 {
		first = first[:200]
	}
	// Header values must stay printable ASCII.
	first = strings.Map(func(r rune) rune {
		if r < 0x20 || r > 0x7e {
			return -1
		}
		return r
	}, first)
	return fmt.Sprintf("%d; %s", len(warnings), first)
}
