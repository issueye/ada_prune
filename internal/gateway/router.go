package gateway

import (
	"fmt"
	"sort"
	"sync"
	"time"
)

// Router answers the one question the data plane asks: given a model name, which
// adapter, provider and credential should serve it?
//
// It owns credential ordering, the in-memory window bookkeeping, the
// weighted round-robin state, session affinity bindings and credential
// cooldowns. Persistence and vendor rules stay behind the Catalog and
// Adapter interfaces.
type Router struct {
	catalog  Catalog
	adapters AdapterResolver
	windows  *Windows
	cooldown *Cooldowns
	affinity *affinityTable

	// affinitySource, when set, supplies the stickiness policy per call
	// so a saved settings change applies to the next request. Nil means
	// DefaultAffinityPolicy.
	affinitySource func() AffinityPolicy

	mu sync.Mutex
	// weighted holds the smooth round-robin current weights per route
	// model, keyed by member id.
	weighted map[int64]map[int64]int64
	now      func() time.Time
}

// NewRouter wires a router.
func NewRouter(catalog Catalog, adapters AdapterResolver) *Router {
	return &Router{
		catalog:  catalog,
		adapters: adapters,
		windows:  NewWindows(),
		cooldown: NewCooldowns(),
		affinity: newAffinityTable(),
		weighted: map[int64]map[int64]int64{},
		now:      time.Now,
	}
}

// Windows exposes the window tracker for status reporting and sweeps.
func (r *Router) Windows() *Windows { return r.windows }

// Cooldowns exposes the cooldown tracker for status reporting and sweeps.
func (r *Router) Cooldowns() *Cooldowns { return r.cooldown }

// SetAffinitySource wires the per-call stickiness policy. A nil source
// (the default) keeps DefaultAffinityPolicy: on, one-hour TTL, and no
// effect at all on calls without a session hint.
func (r *Router) SetAffinitySource(fn func() AffinityPolicy) { r.affinitySource = fn }

func (r *Router) affinityPolicy() AffinityPolicy {
	if r.affinitySource == nil {
		return DefaultAffinityPolicy()
	}
	return r.affinitySource()
}

// SweepAffinity drops expired session bindings, returning how many went.
func (r *Router) SweepAffinity() int { return r.affinity.sweep() }

// AffinityBindings reports how many session bindings are stored.
func (r *Router) AffinityBindings() int { return r.affinity.len() }

// Route is one resolved target, ready to invoke.
type Route struct {
	Adapter  Adapter
	Provider ProviderConfig
	Model    ModelRef
	// Credentials are the candidates for this provider, best first, with
	// window-blocked and cooling credentials already removed. A sticky
	// hit puts the bound credential first.
	Credentials []Credential
	// RouteModelID and MemberID identify the chosen membership; both
	// are 0 for a plain model.
	RouteModelID int64
	MemberID     int64
	// Sticky is StickyHit, StickyReselected, or empty when affinity did
	// not speak for this call.
	Sticky string

	// sessionKey is the hashed affinity key this call may bind on
	// success; empty when affinity is off or the call has no hint.
	sessionKey string
}

// AdapterError means the provider's kind has no built adapter.
type AdapterError struct{ Kind Kind }

func (e *AdapterError) Error() string {
	return fmt.Sprintf("gateway: no adapter registered for kind %q", e.Kind)
}

// ErrNoCredential means every credential of a provider is unavailable.
var ErrNoCredential = fmt.Errorf("gateway: no usable credential for the provider")

// NoCredentialError is ErrNoCredential with the earliest moment a
// cooling credential frees up, so the caller can answer an honest
// Retry-After instead of a guess.
type NoCredentialError struct {
	// RetryAfter is the hint in seconds; 0 means "no better guess
	// than the default".
	RetryAfter int
}

func (e *NoCredentialError) Error() string { return ErrNoCredential.Error() }

// Is lets errors.Is(err, ErrNoCredential) keep working.
func (e *NoCredentialError) Is(target error) bool { return target == ErrNoCredential }

// availableCandidate is one candidate that can serve right now, with
// its usable credentials in routing order.
type availableCandidate struct {
	candidate   Candidate
	adapter     Adapter
	credentials []Credential
}

// Resolve turns a public model name into a route. hints carries the
// caller's session clues for affinity; a zero value routes exactly as
// affinity never existed.
func (r *Router) Resolve(name string, hints SessionHints) (*Route, error) {
	candidates, err := r.catalog.Resolve(name)
	if err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return nil, ErrModelNotFound
	}

	// Availability first: strategy and affinity only ever choose among
	// members that can serve now. A member whose credentials are all
	// exhausted, window-blocked or cooling is not a choice, and
	// pretending otherwise would spend the request on a known failure.
	available := make([]availableCandidate, 0, len(candidates))
	var lastErr error = ErrModelNotFound
	var earliestCooldown int64
	for _, candidate := range candidates {
		adapter, ok := r.adapters.Get(candidate.Provider.Kind)
		if !ok {
			lastErr = &AdapterError{Kind: candidate.Provider.Kind}
			continue
		}
		credentials, cooldownUntil := r.credentialsFor(candidate.Provider.ID)
		if cooldownUntil > 0 && (earliestCooldown == 0 || cooldownUntil < earliestCooldown) {
			earliestCooldown = cooldownUntil
		}
		if len(credentials) == 0 {
			lastErr = ErrNoCredential
			continue
		}
		available = append(available, availableCandidate{
			candidate: candidate, adapter: adapter, credentials: credentials,
		})
	}
	if len(available) == 0 {
		if lastErr == ErrNoCredential && earliestCooldown > 0 {
			retry := int((earliestCooldown - r.now().UnixMilli() + 999) / 1000)
			if retry < 1 {
				retry = 1
			}
			return nil, &NoCredentialError{RetryAfter: retry}
		}
		return nil, lastErr
	}

	policy := r.affinityPolicy()
	sessionKey := ""
	if policy.Enabled {
		sessionKey = sessionKeyOf(name, hints)
	}

	// Affinity speaks before strategy: a session that already paid the
	// prompt-cache cost on one member and credential stays there while
	// both can serve. A binding whose target cannot serve is not an
	// error — routing picks again and the success rebinds.
	sticky := ""
	if sessionKey != "" {
		if binding, ok := r.affinity.lookup(sessionKey); ok {
			if route, hit := r.stickyRoute(available, binding, sessionKey); hit {
				return route, nil
			}
			sticky = StickyReselected
		}
	}

	chosen := r.pick(available)
	return &Route{
		Adapter:      chosen.adapter,
		Provider:     chosen.candidate.Provider,
		Model:        chosen.candidate.Model,
		Credentials:  chosen.credentials,
		RouteModelID: chosen.candidate.RouteModelID,
		MemberID:     chosen.candidate.MemberID,
		Sticky:       sticky,
		sessionKey:   sessionKey,
	}, nil
}

// stickyRoute serves the binding when its member and credential are
// both still available. The bound credential goes first; the rest keep
// routing order so a quota rotation inside the member still works.
func (r *Router) stickyRoute(available []availableCandidate, binding sessionBinding, sessionKey string) (*Route, bool) {
	for _, entry := range available {
		candidate := entry.candidate
		if candidate.Provider.ID != binding.providerID || candidate.Model.ID != binding.modelID {
			continue
		}
		// Route members bind by membership; a plain model has no member
		// id, so the model identity above is the whole check there.
		if binding.memberID != 0 && candidate.MemberID != binding.memberID {
			continue
		}
		if binding.memberID == 0 && candidate.MemberID != 0 {
			continue
		}
		for i, cred := range entry.credentials {
			if cred.ID != binding.credentialID {
				continue
			}
			credentials := make([]Credential, 0, len(entry.credentials))
			credentials = append(credentials, cred)
			credentials = append(credentials, entry.credentials[:i]...)
			credentials = append(credentials, entry.credentials[i+1:]...)
			return &Route{
				Adapter:      entry.adapter,
				Provider:     candidate.Provider,
				Model:        candidate.Model,
				Credentials:  credentials,
				RouteModelID: candidate.RouteModelID,
				MemberID:     candidate.MemberID,
				Sticky:       StickyHit,
				sessionKey:   sessionKey,
			}, true
		}
		// The member can serve but the bound credential cannot (spent,
		// blocked or cooling): that is a reselection, not a hit on a
		// neighbouring credential the session never used.
		return nil, false
	}
	return nil, false
}

// pick chooses one available candidate by the chain's strategy. The
// catalog returns members in priority order, so priority is the head;
// weighted advances the smooth round-robin over the available set.
func (r *Router) pick(available []availableCandidate) availableCandidate {
	head := available[0].candidate
	if head.Strategy != StrategyWeighted || len(available) == 1 {
		return available[0]
	}
	return r.pickWeighted(available)
}

// pickWeighted is smooth weighted round-robin: every member's current
// weight grows by its effective weight, the largest serves and pays
// back the total. The sequence is deterministic and interleaves in
// exact proportion — weights 3:1 yield A A B A, never a burst of three
// followed by a drought the way a plain expanded ring would. Members
// unavailable this round neither grow nor pay, so an outage does not
// bank turns for the recovered member.
func (r *Router) pickWeighted(available []availableCandidate) availableCandidate {
	routeModelID := available[0].candidate.RouteModelID

	r.mu.Lock()
	defer r.mu.Unlock()
	// Member ids are re-minted when a route model is edited, so stale
	// entries accumulate across edits. Route models are operator-sized;
	// a coarse cap that resets rotation state beats unbounded growth,
	// and it can only trigger after a thousand members or edits.
	if len(r.weighted) > 1024 {
		r.weighted = map[int64]map[int64]int64{}
	}
	current := r.weighted[routeModelID]
	if current == nil || len(current) > 1024 {
		current = map[int64]int64{}
		r.weighted[routeModelID] = current
	}
	var total int64
	best := 0
	for i, entry := range available {
		weight := int64(entry.candidate.Weight)
		if weight <= 0 {
			weight = 1
		}
		total += weight
		current[entry.candidate.MemberID] += weight
		if i == 0 || weightedBeats(entry.candidate, current[entry.candidate.MemberID],
			available[best].candidate, current[available[best].candidate.MemberID]) {
			best = i
		}
	}
	current[available[best].candidate.MemberID] -= total
	return available[best]
}

// weightedBeats reports whether candidate a, at current weight ca,
// should serve before b at cb: larger current weight, then higher
// priority, then smaller member id. The tie-breaks keep the sequence
// deterministic even when weights and priorities align.
func weightedBeats(a Candidate, ca int64, b Candidate, cb int64) bool {
	if ca != cb {
		return ca > cb
	}
	if a.Priority != b.Priority {
		return a.Priority > b.Priority
	}
	return a.MemberID < b.MemberID
}

// BindSession records the binding a successful request earned. Only
// success binds: a failed first request must not pin the session to
// the member that just failed it.
func (r *Router) BindSession(route *Route, credentialID int64) {
	if route == nil || route.sessionKey == "" || credentialID <= 0 {
		return
	}
	policy := r.affinityPolicy()
	if !policy.Enabled {
		return
	}
	r.affinity.bind(route.sessionKey, sessionBinding{
		routeModelID: route.RouteModelID,
		memberID:     route.MemberID,
		modelID:      route.Model.ID,
		providerID:   route.Provider.ID,
		credentialID: credentialID,
	}, policy.ttl())
}

// credentialsFor returns the credentials of a provider in routing order:
// the operator's pin first, then priority, then id. Window-blocked and
// cooling credentials are dropped, because neither can serve anyway;
// the earliest cooldown end among the dropped is returned so an
// all-cooling provider can answer an honest Retry-After.
func (r *Router) credentialsFor(providerID int64) ([]Credential, int64) {
	rows, err := r.catalog.Credentials(providerID)
	if err != nil || len(rows) == 0 {
		return nil, 0
	}
	pinned := r.catalog.PinnedCredential()

	out := make([]Credential, 0, len(rows))
	var earliestCooldown int64
	for _, cred := range rows {
		if blocked, _ := r.windows.Blocked(cred.ID); blocked {
			continue
		}
		if cooling, until := r.cooldown.Cooling(cred.ID); cooling {
			if earliestCooldown == 0 || until < earliestCooldown {
				earliestCooldown = until
			}
			continue
		}
		out = append(out, cred)
	}
	if pinned > 0 {
		sort.SliceStable(out, func(i, j int) bool {
			return out[i].ID == pinned && out[j].ID != pinned
		})
	}
	return out, earliestCooldown
}

// MarkCredentialExhausted persists a credit exhaustion and blocks the credential
// for the rest of the call chain.
func (r *Router) MarkCredentialExhausted(credentialID int64) error {
	if r.catalog == nil {
		return nil
	}
	return r.catalog.MarkExhausted(credentialID)
}

// Touch records a credential's use.
func (r *Router) Touch(credentialID int64) {
	if r.catalog != nil {
		r.catalog.Touch(credentialID)
	}
}

// BlockWindow records an exhausted rate window until its reset.
func (r *Router) BlockWindow(credentialID int64, window string, until int64) {
	r.windows.Mark(credentialID, window, until)
}

// CredentialBlocked reports whether a credential is currently windowed.
func (r *Router) CredentialBlocked(credentialID int64) (bool, int64) {
	return r.windows.Blocked(credentialID)
}

// StrikeRateLimit benches a credential after a transient throttle.
func (r *Router) StrikeRateLimit(credentialID int64) {
	r.cooldown.StrikeRateLimit(credentialID)
}

// StrikeNetwork records one transport failure against a credential.
func (r *Router) StrikeNetwork(credentialID int64) {
	r.cooldown.StrikeNetwork(credentialID)
}

// ClearCooldown forgets a credential's failure strikes after a success.
func (r *Router) ClearCooldown(credentialID int64) {
	r.cooldown.Clear(credentialID)
}
