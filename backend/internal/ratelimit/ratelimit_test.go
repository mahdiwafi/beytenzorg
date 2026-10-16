package ratelimit

import (
	"testing"
	"time"
)

// R1.8 — the bucket: burst through, then refused with a positive Retry-After;
// one key running dry leaves every other key alone; time refills, never past
// the burst; and idle buckets are forgotten so the map cannot grow forever.
func TestLimiter(t *testing.T) {
	l := New(3, time.Minute) // three a minute: one token every 20s
	now := time.Unix(1_700_000_000, 0).UTC()
	l.now = func() time.Time { return now }

	for i := 1; i <= 3; i++ {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("attempt %d of the burst should be allowed", i)
		}
	}
	ok, retry := l.Allow("a")
	if ok {
		t.Fatal("the fourth attempt in the burst should be refused")
	}
	if retry <= 0 || retry > time.Minute {
		t.Fatalf("retry-after = %v, want (0, 1m]", retry)
	}

	// Another key is untouched — that is what makes the limit per IP.
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("a second key must be unaffected by the first running dry")
	}

	// Exactly one token comes back after 20 seconds, and no more.
	now = now.Add(20 * time.Second)
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("one token should have refilled after 20s")
	}
	if ok, _ := l.Allow("a"); ok {
		t.Fatal("only one token should have refilled")
	}

	// A long idle refills to the burst, not beyond it.
	now = now.Add(time.Hour)
	for i := 1; i <= 3; i++ {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("after an idle hour attempt %d should be allowed", i)
		}
	}
	if ok, _ := l.Allow("a"); ok {
		t.Fatal("the burst cap must hold after an idle refill")
	}

	// Idle buckets are swept: by now both "a" and "b" are stale, so only the
	// key this call touches is left.
	now = now.Add(time.Hour)
	if ok, _ := l.Allow("c"); !ok {
		t.Fatal("a fresh key starts full")
	}
	if len(l.buckets) != 1 {
		t.Fatalf("buckets = %d, want 1 after the sweep", len(l.buckets))
	}
}
