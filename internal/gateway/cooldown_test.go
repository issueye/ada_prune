package gateway

import (
	"testing"
	"time"
)

// fakeClock drives a Cooldowns tracker deterministically.
type fakeClock struct{ now time.Time }

func (c *fakeClock) advance(d time.Duration) { c.now = c.now.Add(d) }

func testCooldowns() (*Cooldowns, *fakeClock) {
	clock := &fakeClock{now: time.Unix(1_793_500_000, 0)}
	cooldowns := NewCooldowns()
	cooldowns.now = func() time.Time { return clock.now }
	return cooldowns, clock
}

// TestCooldownBackoffEscalatesAndCaps: 30s, 60s, 120s, 240s, then the
// five-minute cap, each measured from the failure that earned it.
func TestCooldownBackoffEscalatesAndCaps(t *testing.T) {
	cooldowns, clock := testCooldowns()
	for i, want := range []time.Duration{
		30 * time.Second, 60 * time.Second, 120 * time.Second,
		240 * time.Second, 300 * time.Second, 300 * time.Second,
	} {
		until := cooldowns.StrikeRateLimit(1)
		if got := time.UnixMilli(until).Sub(clock.now); got != want {
			t.Fatalf("strike %d cooldown = %v, want %v", i+1, got, want)
		}
		if cooling, _ := cooldowns.Cooling(1); !cooling {
			t.Fatalf("strike %d: not cooling", i+1)
		}
		clock.advance(want + time.Second)
		if cooling, _ := cooldowns.Cooling(1); cooling {
			t.Fatalf("strike %d: still cooling after %v", i+1, want)
		}
	}
}

// TestCooldownNetworkThreshold: transport failures bench only once
// consecutive, then escalate like throttles.
func TestCooldownNetworkThreshold(t *testing.T) {
	cooldowns, clock := testCooldowns()
	for i := 1; i < CooldownNetworkThreshold; i++ {
		if until := cooldowns.StrikeNetwork(1); until != 0 {
			t.Fatalf("network strike %d benched early until %d", i, until)
		}
		if cooling, _ := cooldowns.Cooling(1); cooling {
			t.Fatalf("network strike %d: cooling below threshold", i)
		}
	}
	until := cooldowns.StrikeNetwork(1)
	if got := time.UnixMilli(until).Sub(clock.now); got != CooldownBase {
		t.Fatalf("threshold cooldown = %v, want %v", got, CooldownBase)
	}
	clock.advance(CooldownBase + time.Second)
	until = cooldowns.StrikeNetwork(1)
	if got := time.UnixMilli(until).Sub(clock.now); got != 2*CooldownBase {
		t.Fatalf("escalated network cooldown = %v, want %v", got, 2*CooldownBase)
	}
}

// TestCooldownClearAndDecay: success forgives everything; thirty quiet
// minutes forget strikes without needing a success.
func TestCooldownClearAndDecay(t *testing.T) {
	cooldowns, clock := testCooldowns()
	cooldowns.StrikeRateLimit(1)
	clock.advance(CooldownBase + time.Second)
	cooldowns.Clear(1)
	until := cooldowns.StrikeRateLimit(1)
	if got := time.UnixMilli(until).Sub(clock.now); got != CooldownBase {
		t.Fatalf("after clear cooldown = %v, want base %v", got, CooldownBase)
	}

	clock.advance(CooldownDecay + time.Minute)
	until = cooldowns.StrikeRateLimit(1)
	if got := time.UnixMilli(until).Sub(clock.now); got != CooldownBase {
		t.Fatalf("after decay cooldown = %v, want base %v", got, CooldownBase)
	}

	// Sweep drops decayed entries but keeps a recently-failed one whose
	// level must survive its cooldown ending.
	cooldowns.StrikeRateLimit(2)
	clock.advance(CooldownBase + time.Second)
	if dropped := cooldowns.Sweep(); dropped != 0 {
		t.Fatalf("sweep dropped %d live entries", dropped)
	}
	clock.advance(CooldownDecay)
	if dropped := cooldowns.Sweep(); dropped != 2 {
		t.Fatalf("sweep dropped %d decayed entries, want 2", dropped)
	}
	if cooldowns.Len() != 0 {
		t.Fatalf("len = %d after sweep", cooldowns.Len())
	}
}

// TestCooldownSnapshot: only currently-cooling credentials are listed,
// with their end times.
func TestCooldownSnapshot(t *testing.T) {
	cooldowns, clock := testCooldowns()
	cooldowns.StrikeRateLimit(1)
	cooldowns.StrikeNetwork(2) // below threshold: not cooling
	snapshot := cooldowns.Snapshot()
	if len(snapshot) != 1 {
		t.Fatalf("snapshot = %v, want one entry", snapshot)
	}
	if want := clock.now.Add(CooldownBase).UnixMilli(); snapshot[1] != want {
		t.Fatalf("snapshot[1] = %d, want %d", snapshot[1], want)
	}
	clock.advance(CooldownBase + time.Second)
	if len(cooldowns.Snapshot()) != 0 {
		t.Fatal("expired cooldown still in snapshot")
	}
}
