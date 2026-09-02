// Package catalog ships the initial Beyblade X parts catalog (SPEC R7.2).
// Admins can extend it at runtime; Seed is idempotent and never overrides an
// admin's edits or disables (duplicate type+name rows are skipped).
package catalog

import (
	"context"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

// Part returns one catalog entry.
func Part(typ domain.PartType, name string) domain.BeyPart {
	return domain.BeyPart{ID: slug(string(typ)) + "-" + slug(name), Type: typ, Name: name, Enabled: true}
}

// Parts returns the initial Beyblade X catalog.
func Parts() []domain.BeyPart {
	names := func(typ domain.PartType, ns ...string) []domain.BeyPart {
		out := make([]domain.BeyPart, 0, len(ns))
		for _, n := range ns {
			out = append(out, Part(typ, n))
		}
		return out
	}
	blades := names(domain.PartTypeBlade,
		"Wizard Arrow", "Dagger Dran", "Hells Scythe", "Phoenix Wing",
		"Knight Mail", "Shark Edge", "Cobalt Dragoon", "Viper Tail")
	ratchets := names(domain.PartTypeRatchet,
		"3-60", "4-60", "5-60", "9-60", "1-60", "4-70", "5-70", "3-80")
	bits := names(domain.PartTypeBit,
		"Flat", "Point", "Ball", "Needle", "Taper", "Orb", "Unite", "Hexa")
	out := make([]domain.BeyPart, 0, len(blades)+len(ratchets)+len(bits))
	out = append(out, blades...)
	out = append(out, ratchets...)
	out = append(out, bits...)
	return out
}

// Seed inserts the initial catalog. Already-present entries are left untouched.
func Seed(ctx context.Context, st store.Store) error {
	for _, p := range Parts() {
		if err := st.CreatePart(ctx, p); err != nil {
			if err == domain.ErrPartNameTaken {
				continue // already seeded (or an admin-created name) — keep as-is
			}
			return err
		}
	}
	return nil
}

func slug(s string) string {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z':
			b = append(b, byte(r-'A'+'a'))
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b = append(b, byte(r))
		}
	}
	return string(b)
}
