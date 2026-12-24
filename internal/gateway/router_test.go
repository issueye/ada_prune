package gateway

import (
	"errors"
	"testing"
	"time"
)

// mapCatalog is a Catalog over fixed candidates and credentials, mutable
// between resolves so tests can take a member or credential away.
type mapCatalog struct {
	candidates  []Candidate
	credentials map[int64][]Credential
	pinned      int64
	exhausted   []int64
}

func (c *mapCatalog) Resolve(name string) ([]Candidate, error) {
	if len(c.candidates) == 0 {
		return nil, ErrModelNotFound
	}
	return c.candidates, nil
}

func (c *mapCatalog) Credentials(providerID int64) ([]Credential, error) {
	return c.credentials[providerID], nil
}

func (c *mapCatalog) MarkExhausted(credentialID int64) error {
	c.exhausted = append(c.exhausted, credentialID)
	return nil
}

func (c *mapCatalog) Touch(credentialID int64) {}

func (c *mapCatalog) PinnedCredential() int64 { return c.pinned }

// member builds one route candidate: provider and model share the id for
// readability, credential ids are providerID*10+1, +2.
func member(memberID int64, priority, weight int, strategy string) Candidate {
	return Candidate{
		Model:        ModelRef{ID: memberID, PublicName: "m", UpstreamName: "up"},
		Provider:     ProviderConfig{ID: memberID, Name: "p", Kind: "echo"},
		RouteModelID: 99,
		MemberID:     memberID,
		Strategy:     strategy,
		Priority:     priority,
		Weight:       weight,
	}
}

func credsFor(ids ...int64) map[int64][]Credential {
	out := map[int64][]Credential{}
	for _, id := range ids {
		out[id] = []Credential{{ID: id*10 + 1, Secret: "fake"}, {ID: id*10 + 2, Secret: "fake"}}
	}
	return out
}

func testRouter(catalog *mapCatalog) *Router {
	return NewRouter(catalog, fakeResolver{adapter: &echoAdapter{}})
}

// TestWeightedSmoothDistribution pins the deterministic sequence: 3:1
// interleaves A A B A and repeats in exact proportion, never bursting.
func TestWeightedSmoothDistribution(t *testing.T) {
	catalog := &mapCatalog{
		candidates:  []Candidate{member(1, 2, 3, StrategyWeighted), member(2, 1, 1, StrategyWeighted)},
		credentials: credsFor(1, 2),
	}
	router := testRouter(catalog)

	var got []int64
	for i := 0; i < 8; i++ {
		route, err := router.Resolve("fast", SessionHints{})
		if err != nil {
			t.Fatalf("resolve %d: %v", i, err)
		}
		got = append(got, route.MemberID)
	}
	want := []int64{1, 1, 2, 1, 1, 1, 2, 1}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sequence = %v, want %v", got, want)
		}
	}
}

// TestWeightedEqualWeightsAlternate pins the tie-break: equal weights
// and priorities alternate by member id, starting with the smaller.
func TestWeightedEqualWeightsAlternate(t *testing.T) {
	catalog := &mapCatalog{
		candidates:  []Candidate{member(1, 1, 1, StrategyWeighted), member(2, 1, 1, StrategyWeighted)},
		credentials: credsFor(1, 2),
	}
	router := testRouter(catalog)
	for i, want := range []int64{1, 2, 1, 2} {
		route, err := router.Resolve("fast", SessionHints{})
		if err != nil || route.MemberID != want {
			t.Fatalf("pick %d = %+v, %v; want member %d", i, route, err, want)
		}
	}
}

// TestWeightedSkipsUnavailableMember: a member with no usable credential
// does not consume turns, and the survivor serves every request.
func TestWeightedSkipsUnavailableMember(t *testing.T) {
	catalog := &mapCatalog{
		candidates:  []Candidate{member(1, 2, 3, StrategyWeighted), member(2, 1, 1, StrategyWeighted)},
		credentials: credsFor(2), // member 1 has no credentials
	}
	router := testRouter(catalog)
	for i := 0; i < 4; i++ {
		route, err := router.Resolve("fast", SessionHints{})
		if err != nil || route.MemberID != 2 {
			t.Fatalf("pick %d = %+v, %v; want member 2", i, route, err)
		}
	}
	// Member 1 returns: it must not have banked turns while away, so
	// the rotation resumes from a clean proportion rather than a burst.
	catalog.credentials = credsFor(1, 2)
	counts := map[int64]int{}
	for i := 0; i < 4; i++ {
		route, err := router.Resolve("fast", SessionHints{})
		if err != nil {
			t.Fatalf("resolve after return: %v", err)
		}
		counts[route.MemberID]++
	}
	if counts[1] != 3 || counts[2] != 1 {
		t.Fatalf("after return counts = %v, want 3:1", counts)
	}
}

// TestPriorityStrategyUnchanged: priority ignores weight entirely and
// falls through to the next member when the head cannot serve.
func TestPriorityStrategyUnchanged(t *testing.T) {
	catalog := &mapCatalog{
		candidates:  []Candidate{member(1, 2, 1, StrategyPriority), member(2, 1, 100, StrategyPriority)},
		credentials: credsFor(1, 2),
	}
	router := testRouter(catalog)
	for i := 0; i < 3; i++ {
		route, err := router.Resolve("fast", SessionHints{})
		if err != nil || route.MemberID != 1 {
			t.Fatalf("pick %d = %+v, %v; want member 1 despite weight", i, route, err)
		}
	}
	catalog.credentials = credsFor(2)
	route, err := router.Resolve("fast", SessionHints{})
	if err != nil || route.MemberID != 2 {
		t.Fatalf("fallthrough = %+v, %v; want member 2", route, err)
	}
}

// TestAffinityHitReselectAndExpiry walks the binding lifecycle: bind on
// success, hit while the target serves, reselect when the bound
// credential cools, expire after the TTL.
func TestAffinityHitReselectAndExpiry(t *testing.T) {
	catalog := &mapCatalog{
		candidates:  []Candidate{member(1, 2, 1, StrategyWeighted), member(2, 1, 1, StrategyWeighted)},
		credentials: credsFor(1, 2),
	}
	router := testRouter(catalog)
	now := time.Now()
	router.affinity.now = func() time.Time { return now }
	hints := SessionHints{SessionID: "session-raw-id", ClientKeyID: 7}

	route, err := router.Resolve("fast", hints)
	if err != nil {
		t.Fatalf("first resolve: %v", err)
	}
	if route.Sticky != "" {
		t.Fatalf("first resolve sticky = %q, want empty", route.Sticky)
	}
	boundMember, boundCred := route.MemberID, route.Credentials[0].ID
	router.BindSession(route, boundCred)

	// The raw session id is never a stored key.
	for key := range router.affinity.entries {
		if key == "session-raw-id" || len(key) != 64 {
			t.Fatalf("binding key %q is not a hash", key)
		}
	}

	for i := 0; i < 3; i++ {
		route, err = router.Resolve("fast", hints)
		if err != nil || route.MemberID != boundMember || route.Sticky != StickyHit ||
			route.Credentials[0].ID != boundCred {
			t.Fatalf("hit %d = member %d sticky %q cred %d, %v; want %d/hit/%d",
				i, route.MemberID, route.Sticky, route.Credentials[0].ID, err, boundMember, boundCred)
		}
	}

	// The bound credential cools: the session reselects instead of
	// waiting, and the mark says so.
	router.StrikeRateLimit(boundCred)
	route, err = router.Resolve("fast", hints)
	if err != nil || route.Sticky != StickyReselected || route.Credentials[0].ID == boundCred {
		t.Fatalf("reselect = %+v, %v; want reselected onto another credential", route, err)
	}
	// Success on the reselected target rebinds the session there.
	router.BindSession(route, route.Credentials[0].ID)
	rebound := route.Credentials[0].ID
	route, err = router.Resolve("fast", hints)
	if err != nil || route.Sticky != StickyHit || route.Credentials[0].ID != rebound {
		t.Fatalf("rebound hit = %+v, %v", route, err)
	}

	// Past the TTL the binding is simply gone: no hit, no reselect mark.
	now = now.Add(DefaultAffinityTTL + time.Minute)
	route, err = router.Resolve("fast", hints)
	if err != nil || route.Sticky != "" {
		t.Fatalf("expired resolve sticky = %q, %v; want empty", route.Sticky, err)
	}
}

// TestAffinityNoHintAndDisabled: without a hint, or with the switch
// off, weighted rotation proceeds untouched and nothing binds.
func TestAffinityNoHintAndDisabled(t *testing.T) {
	catalog := &mapCatalog{
		candidates:  []Candidate{member(1, 1, 1, StrategyWeighted), member(2, 1, 1, StrategyWeighted)},
		credentials: credsFor(1, 2),
	}
	router := testRouter(catalog)
	for i, want := range []int64{1, 2, 1, 2} {
		route, err := router.Resolve("fast", SessionHints{})
		if err != nil || route.MemberID != want || route.Sticky != "" {
			t.Fatalf("no-hint pick %d = %+v, %v", i, route, err)
		}
		router.BindSession(route, route.Credentials[0].ID)
	}
	if router.AffinityBindings() != 0 {
		t.Fatalf("no-hint calls bound %d sessions", router.AffinityBindings())
	}

	router.SetAffinitySource(func() AffinityPolicy {
		return AffinityPolicy{Enabled: false, TTL: time.Hour}
	})
	hints := SessionHints{SessionID: "s1"}
	first, err := router.Resolve("fast", hints)
	if err != nil {
		t.Fatalf("disabled resolve: %v", err)
	}
	router.BindSession(first, first.Credentials[0].ID)
	second, err := router.Resolve("fast", hints)
	if err != nil || second.Sticky != "" || second.MemberID == first.MemberID {
		t.Fatalf("disabled affinity still stuck: %+v -> %+v", first, second)
	}
	if router.AffinityBindings() != 0 {
		t.Fatalf("disabled affinity bound %d sessions", router.AffinityBindings())
	}
}

// TestAffinityCapacityEvictsOldest: the table is bounded, oldest first.
func TestAffinityCapacityEvictsOldest(t *testing.T) {
	table := newAffinityTable()
	table.cap = 3
	for _, key := range []string{"a", "b", "c", "d"} {
		table.bind(key, sessionBinding{credentialID: 1}, time.Hour)
	}
	if table.len() != 3 {
		t.Fatalf("len = %d, want 3", table.len())
	}
	if _, ok := table.lookup("a"); ok {
		t.Fatal("oldest binding survived eviction")
	}
	if _, ok := table.lookup("d"); !ok {
		t.Fatal("newest binding missing")
	}
	// Renewing moves a binding out of eviction's way.
	table.bind("b", sessionBinding{credentialID: 2}, time.Hour)
	table.bind("e", sessionBinding{credentialID: 1}, time.Hour)
	if _, ok := table.lookup("b"); !ok {
		t.Fatal("renewed binding was evicted")
	}
	if _, ok := table.lookup("c"); ok {
		t.Fatal("stale binding survived eviction")
	}
}

// TestCooldownSkipsAndAllCooling: cooling credentials are skipped while
// another can serve; when every credential cools, resolution fails
// with an honest Retry-After instead of silently using one.
func TestCooldownSkipsAndAllCooling(t *testing.T) {
	catalog := &mapCatalog{
		candidates:  []Candidate{member(1, 1, 1, StrategyPriority)},
		credentials: credsFor(1),
	}
	router := testRouter(catalog)

	router.StrikeRateLimit(11)
	route, err := router.Resolve("fast", SessionHints{})
	if err != nil || route.Credentials[0].ID != 12 {
		t.Fatalf("cooling skip = %+v, %v; want credential 12 first", route, err)
	}
	if len(route.Credentials) != 1 {
		t.Fatalf("cooling credential still offered: %+v", route.Credentials)
	}

	router.StrikeRateLimit(12)
	_, err = router.Resolve("fast", SessionHints{})
	if !errors.Is(err, ErrNoCredential) {
		t.Fatalf("all cooling err = %v, want ErrNoCredential", err)
	}
	var noCredential *NoCredentialError
	if !errors.As(err, &noCredential) || noCredential.RetryAfter < 1 || noCredential.RetryAfter > 30 {
		t.Fatalf("retry-after = %+v, want 1..30", noCredential)
	}
}

// TestCooldownWindowAndExhaustedStayDistinct: a window block does not
// create a cooldown, and a cooldown does not mark exhaustion.
func TestCooldownWindowAndExhaustedStayDistinct(t *testing.T) {
	catalog := &mapCatalog{
		candidates:  []Candidate{member(1, 1, 1, StrategyPriority)},
		credentials: credsFor(1),
	}
	router := testRouter(catalog)
	router.BlockWindow(11, "fiveHour", time.Now().Add(time.Hour).UnixMilli())
	if cooling, _ := router.Cooldowns().Cooling(11); cooling {
		t.Fatal("window block recorded a cooldown")
	}
	router.StrikeRateLimit(12)
	if len(catalog.exhausted) != 0 {
		t.Fatalf("cooldown marked exhaustion: %v", catalog.exhausted)
	}
	if blocked, _ := router.CredentialBlocked(12); blocked {
		t.Fatal("cooldown recorded a window block")
	}
}
