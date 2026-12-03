package auth

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

// AC-R1.5/R1.3 — "the first account becomes admin" is a race, not a sequence.
// The count and the insert used to be two statements, so two people signing up
// at the same moment on a fresh club could both read "no admins" and both be
// created as admin — the one rule that hands out superuser.
func TestAC_R1_5_ConcurrentFirstRegistrationsPromoteExactlyOne(t *testing.T) {
	st := store.NewMemoryStore()
	svc := testService(t, st, fakeGoogle{})

	const n = 8
	results := make([]domain.User, n)
	errs := make([]error, n)
	var start sync.WaitGroup
	start.Add(1)
	var done sync.WaitGroup
	for i := 0; i < n; i++ {
		done.Add(1)
		go func(i int) {
			defer done.Done()
			start.Wait()
			results[i], _, errs[i] = svc.Register(context.Background(), RegisterInput{
				Email:    fmt.Sprintf("player%d@example.com", i),
				Password: "password123",
				Username: fmt.Sprintf("player_%d", i),
			})
		}(i)
	}
	start.Done()
	done.Wait()

	admins := 0
	for i, err := range errs {
		if err != nil {
			t.Fatalf("register %d: %v", i, err)
		}
		if results[i].Role == domain.RoleAdmin {
			admins++
		}
	}
	if admins != 1 {
		t.Fatalf("concurrent first registrations produced %d admins, want exactly 1", admins)
	}

	// And the store agrees with the answers the callers were given.
	count, err := st.CountAdmins(context.Background())
	if err != nil {
		t.Fatalf("count admins: %v", err)
	}
	if count != 1 {
		t.Fatalf("store has %d admins, want 1", count)
	}
}
