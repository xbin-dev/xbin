package push

import (
	"sync"
	"time"
)

// Rate is a token-bucket rate: Burst tokens, refilled at PerHour tokens an
// hour. A zero Rate never limits.
type Rate struct {
	PerHour float64
	Burst   float64
}

// limiter is a set of token buckets keyed by string (a workspace id, a
// handle, a client IP). Idle buckets that have refilled completely are
// forgotten, so the map stays bounded by the keys active within the refill
// time.
type limiter struct {
	mu      sync.Mutex
	rate    Rate
	buckets map[string]*bucket
	now     func() time.Time
	sweep   time.Time
}

type bucket struct {
	tokens float64
	at     time.Time
}

func newLimiter(r Rate, now func() time.Time) *limiter {
	return &limiter{rate: r, buckets: map[string]*bucket{}, now: now}
}

// allow takes a token for key; when none is left it reports how long until
// one is.
func (l *limiter) allow(key string) (bool, time.Duration) { return l.allowN(key, 1) }

// allowFor is allowN, but for a quiet note only while more than half of the
// burst is left after it: a quiet push never costs one that isn't its place.
func (l *limiter) allowFor(key string, n int, quiet bool) (bool, time.Duration) {
	if !quiet || l == nil {
		return l.allowN(key, n)
	}
	return l.take(key, n, l.rate.Burst/2)
}

// allowN takes n tokens for key at once (a note fanned out to n devices
// costs n relay posts), or none; n is capped at the burst, so a cost the
// bucket can never hold waits for a full one instead of failing forever.
func (l *limiter) allowN(key string, n int) (bool, time.Duration) { return l.take(key, n, 0) }

// take takes n tokens for key and leaves at least keep, or takes none.
func (l *limiter) take(key string, n int, keep float64) (bool, time.Duration) {
	if l == nil || l.rate.PerHour <= 0 || l.rate.Burst <= 0 || n <= 0 {
		return true, 0
	}
	need := min(float64(n), l.rate.Burst-keep)
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	perSec := l.rate.PerHour / 3600
	if now.Sub(l.sweep) > 10*time.Minute {
		l.sweep = now
		for k, b := range l.buckets {
			if b.tokens+now.Sub(b.at).Seconds()*perSec >= l.rate.Burst {
				delete(l.buckets, k)
			}
		}
	}
	b := l.buckets[key]
	if b == nil {
		b = &bucket{tokens: l.rate.Burst, at: now}
		l.buckets[key] = b
	}
	b.tokens = min(l.rate.Burst, b.tokens+now.Sub(b.at).Seconds()*perSec)
	b.at = now
	if b.tokens-keep >= need {
		b.tokens -= need
		return true, 0
	}
	wait := time.Duration((need + keep - b.tokens) / perSec * float64(time.Second))
	return false, wait
}
