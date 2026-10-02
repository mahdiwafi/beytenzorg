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

// Parts returns the initial Beyblade X catalog (parts.go, generated from the
// wiki's Takara Tomy release lists).
func Parts() []domain.BeyPart {
	total := 0
	for _, g := range beybladeXCatalog {
		total += len(g.Names)
	}
	out := make([]domain.BeyPart, 0, total)
	for _, g := range beybladeXCatalog {
		for _, n := range g.Names {
			out = append(out, Part(g.Type, n))
		}
	}
	return out
}

// Abbr returns the abbreviation a part is written as in product codes ("F" for
// Flat). Only Bits have one; anything else returns "".
func Abbr(name string) string { return bitAbbr[name] }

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

// legacySeedBlades are the Blade names the very first seed shipped (ec85d43) in
// their English/Hasbro spellings. The Takara Tomy catalog (93aef2a) renamed every
// one of them, and Seed never deletes or renames — so a database seeded before
// the scrape keeps BOTH rows and the picker shows a duplicate (SPEC D50).
var legacySeedBlades = []string{
	"Wizard Arrow", "Dagger Dran", "Hells Scythe", "Phoenix Wing",
	"Knight Mail", "Shark Edge", "Cobalt Dragoon", "Viper Tail",
}

// RetireLegacy disables the Blade names superseded by the Takara Tomy catalog
// (D50), so a database that predates the scrape stops offering both spellings.
// It only turns the flag off: nothing is deleted, so beys already recorded
// against a retired part still resolve. Idempotent — missing or already-disabled
// parts are skipped, and an admin-renamed part is left alone.
func RetireLegacy(ctx context.Context, st store.Store) error {
	for _, name := range legacySeedBlades {
		part, err := st.GetPart(ctx, Part(domain.PartTypeBlade, name).ID)
		if err != nil {
			if err == domain.ErrNotFound {
				continue
			}
			return err
		}
		if !part.Enabled {
			continue
		}
		part.Enabled = false
		if err := st.UpdatePart(ctx, part); err != nil {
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
