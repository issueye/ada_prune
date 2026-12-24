package gateway

import (
	"sync"
	"time"
)

// Credential cooldown bounds. The first cooldown is short enough that a
// transient throttle costs half a minute of one credential, and the cap
// keeps a persistently failing credential from vanishing for longer
// than five minutes without a fresh failure to justify it.
const (
	// CooldownBase is the first cooldown's length.
	CooldownBase = 30 * time.Second
	// CooldownMax caps the exponential backoff.
	CooldownMax = 5 * time.Minute
	// CooldownNetworkThreshold is how many consecutive transport
	// failures (no success between) start a cooldown. One network
	// error is as likely the local proxy or DNS as the credential, so
	// it earns a strike, not a benching; a throttle verdict names the
	// credential itself and cools immediately.
	CooldownNetworkThreshold = 3
	// CooldownDecay forgets strikes after this long without a new
	// failure, so last week's trouble does not lengthen today's first
	// cooldown.
	CooldownDecay = 30 * time.Minute
)

// cooldownEntry is one credential's failure bookkeeping.
type cooldownEntry struct {
	// level counts cooldowns earned since the last success or decay;
	// the next cooldown lasts CooldownBase << (level-1), capped.
	level int
	// networkStrikes counts consecutive transport failures.
	networkStrikes int
	// until is when the current cooldown ends; zero when not cooling.
	until time.Time
	// lastFailure drives decay.
	lastFailure time.Time
}

// Cooldowns tracks credentials benched briefly after a transient
// throttle or repeated transport failures.
//
// It is deliberately separate from the two older mechanisms: credit
// exhaustion is durable and stored on the credential, a rate window is
// the upstream's own reset time held in Windows. A cooldown is the
// gateway's own short memory that a credential just failed, so the
// next request prefers another one. It never retries the current
// request and never persists.
type Cooldowns struct {
	mu      sync.Mutex
	entries map[int64]*cooldownEntry
	now     func() time.Time
}

// NewCooldowns returns an empty tracker.
func NewCooldowns() *Cooldowns {
	return &Cooldowns{entries: map[int64]*cooldownEntry{}, now: time.Now}
}

// Cooling reports whether the credential is cooling and until when, in
// Unix milliseconds.
func (c *Cooldowns) Cooling(credentialID int64) (bool, int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[credentialID]
	if !ok || entry.until.IsZero() {
		return false, 0
	}
	if !c.now().Before(entry.until) {
		return false, 0
	}
	return true, entry.until.UnixMilli()
}

// StrikeRateLimit benches the credential after a transient throttle
// verdict and returns the cooldown end in Unix milliseconds.
func (c *Cooldowns) StrikeRateLimit(credentialID int64) int64 {
	return c.strike(credentialID, true)
}

// StrikeNetwork records one transport failure. The credential is
// benched once the failures are consecutive enough to name it rather
// than the network; the return is the cooldown end in Unix
// milliseconds, or 0 when this strike did not bench it.
func (c *Cooldowns) StrikeNetwork(credentialID int64) int64 {
	return c.strike(credentialID, false)
}

func (c *Cooldowns) strike(credentialID int64, immediate bool) int64 {
	if credentialID <= 0 {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	entry := c.entries[credentialID]
	if entry == nil {
		entry = &cooldownEntry{}
		c.entries[credentialID] = entry
	}
	if !entry.lastFailure.IsZero() && now.Sub(entry.lastFailure) > CooldownDecay {
		*entry = cooldownEntry{}
	}
	entry.lastFailure = now
	if !immediate {
		entry.networkStrikes++
		if entry.networkStrikes < CooldownNetworkThreshold {
			return 0
		}
	}
	entry.level++
	duration := CooldownBase << (entry.level - 1)
	if duration > CooldownMax || duration <= 0 {
		duration = CooldownMax
	}
	// A failure during an existing cooldown (a concurrent request that
	// started before the benching) extends from now, never shortens.
	if until := now.Add(duration); until.After(entry.until) {
		entry.until = until
	}
	return entry.until.UnixMilli()
}

// Clear forgets a credential's strikes and cooldown after a success.
func (c *Cooldowns) Clear(credentialID int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, credentialID)
}

// Snapshot returns the credentials currently cooling, id to cooldown
// end in Unix milliseconds, for the control plane.
func (c *Cooldowns) Snapshot() map[int64]int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	out := map[int64]int64{}
	for id, entry := range c.entries {
		if !entry.until.IsZero() && now.Before(entry.until) {
			out[id] = entry.until.UnixMilli()
		}
	}
	return out
}

// Sweep drops entries whose cooldown ended and whose strikes have
// decayed, returning how many went. An entry that merely stopped
// cooling keeps its level: failing again right after recovery is
// exactly what the backoff escalation is for.
func (c *Cooldowns) Sweep() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	dropped := 0
	for id, entry := range c.entries {
		cooling := !entry.until.IsZero() && now.Before(entry.until)
		if !cooling && now.Sub(entry.lastFailure) > CooldownDecay {
			delete(c.entries, id)
			dropped++
		}
	}
	return dropped
}

// Len returns the number of credentials currently cooling.
func (c *Cooldowns) Len() int {
	return len(c.Snapshot())
}
