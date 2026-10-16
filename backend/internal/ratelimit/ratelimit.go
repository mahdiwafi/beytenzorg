// Package ratelimit is the small in-process limiter in front of the three
// endpoints a bot actually hammers (R1.8/D60): register, login and the
// password-reset request.
//
// Each key gets its own token bucket, so one IP running dry never touches
// another IP's tokens — the AC is explicit that a limited caller must leave
// everyone else unaffected. The state lives in process memory, which is the
// point: the app runs as a single instance (SPEC architecture), so a shared
// store would put a database round trip in front of every login and buy
// nothing. A restart refills every bucket — the honest limit of a limiter that
// keeps no disk state.
package ratelimit

import (
	"sync"
	"time"
)

// Limiter hands out tokens per key with a token bucket: `burst` requests may go
// through immediately, and tokens come back at `rate` per second after that.
type Limiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	burst   float64
	rate    float64 // tokens per second
	now     func() time.Time
	swept   time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

// New builds a limiter that allows `burst` requests at once and then refills at
// `burst` per `per` — New(10, time.Minute) is "ten a minute".
func New(burst int, per time.Duration) *Limiter {
	if burst < 1 {
		burst = 1
	}
	if per <= 0 {
		per = time.Minute
	}
	return &Limiter{
		buckets: map[string]*bucket{},
		burst:   float64(burst),
		rate:    float64(burst) / per.Seconds(),
		now:     time.Now,
	}
}

// Allow reports whether this request for key may proceed, and if it may not,
// how long until the next token — the number that goes into Retry-After.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	l.sweep(now)

	b, ok := l.buckets[key]
	if !ok {
		// A key's first sight starts it full, so an ordinary caller is never
		// penalised for arriving during someone else's burst.
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	}
	if elapsed := now.Sub(b.last).Seconds(); elapsed > 0 {
		b.tokens = min(l.burst, b.tokens+elapsed*l.rate)
		b.last = now
	}
	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	wait := time.Duration((1 - b.tokens) / l.rate * float64(time.Second))
	return false, wait
}

// sweep forgets buckets that have been idle long enough to be full again: a
// bucket in that state behaves exactly like a fresh one, so dropping it costs
// nothing and keeps the map from growing once per IP that ever called. It is
// amortised — at most once per minute, and only when the map is non-empty.
func (l *Limiter) sweep(now time.Time) {
	if now.Sub(l.swept) < time.Minute || len(l.buckets) == 0 {
		return
	}
	l.swept = now
	idle := time.Duration(l.burst/l.rate*float64(time.Second)) + time.Second
	for k, b := range l.buckets {
		if now.Sub(b.last) > idle {
			delete(l.buckets, k)
		}
	}
}
