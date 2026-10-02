package catalog

import (
	"testing"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// The catalog is scraped (D49), so pin the shape and the parts the CX rules key
// off. A regeneration that drops a slot or renames a part should fail here
// rather than at the desk.
func TestPartsCoverEverySlot(t *testing.T) {
	got := map[domain.PartType]int{}
	for _, p := range Parts() {
		got[p.Type]++
	}
	want := map[domain.PartType]int{
		domain.PartTypeBlade:        95,
		domain.PartTypeRatchet:      37,
		domain.PartTypeBit:          52,
		domain.PartTypeChip:         28,
		domain.PartTypeMetalBlade:   6,
		domain.PartTypeMainBlade:    16,
		domain.PartTypeOverBlade:    6,
		domain.PartTypeAssistBlade:  19,
		domain.PartTypeRatchetBlade: 6,
		domain.PartTypeRatchetBit:   2,
	}
	for typ, n := range want {
		if got[typ] != n {
			t.Errorf("%s: got %d parts, want %d", typ, got[typ], n)
		}
	}
}

func TestPartIDsAreUnique(t *testing.T) {
	seen := map[string]string{}
	for _, p := range Parts() {
		if prev, dup := seen[p.ID]; dup {
			t.Fatalf("id %q used by both %q and %q", p.ID, prev, p.Name)
		}
		seen[p.ID] = p.Name
		if want := slug(string(p.Type)) + "-" + slug(p.Name); p.ID != want {
			t.Errorf("part %q has id %q, want %q", p.Name, p.ID, want)
		}
	}
}

// The two worked examples from the request, in the parts each bey is built
// from. BahamutBlitz BK1-50I is a CX Expand (it has an Over Blade); WolfHunt
// F0-60DB is a plain CX (it does not).
func TestCXExamplesAreFullyStocked(t *testing.T) {
	cases := []struct {
		name  string
		typ   domain.PartType
		parts []string
	}{
		{"BahamutBlitz BK1-50I", domain.PartTypeChip, []string{"Bahamut"}},
		{"BahamutBlitz BK1-50I", domain.PartTypeMetalBlade, []string{"Blitz"}},
		{"BahamutBlitz BK1-50I", domain.PartTypeOverBlade, []string{"Break"}},
		{"BahamutBlitz BK1-50I", domain.PartTypeAssistBlade, []string{"Knuckle"}},
		{"BahamutBlitz BK1-50I", domain.PartTypeRatchet, []string{"1-50"}},
		{"BahamutBlitz BK1-50I", domain.PartTypeBit, []string{"Ignition"}},
		{"WolfHunt F0-60DB", domain.PartTypeChip, []string{"Wolf"}},
		{"WolfHunt F0-60DB", domain.PartTypeMainBlade, []string{"Hunt"}},
		{"WolfHunt F0-60DB", domain.PartTypeAssistBlade, []string{"Free"}},
		{"WolfHunt F0-60DB", domain.PartTypeRatchet, []string{"0-60"}},
		{"WolfHunt F0-60DB", domain.PartTypeBit, []string{"Disk Ball"}},
	}
	have := map[domain.PartType]map[string]bool{}
	for _, p := range Parts() {
		if have[p.Type] == nil {
			have[p.Type] = map[string]bool{}
		}
		have[p.Type][p.Name] = true
	}
	for _, c := range cases {
		for _, n := range c.parts {
			if !have[c.typ][n] {
				t.Errorf("%s needs %s %q, not in the catalog", c.name, c.typ, n)
			}
		}
	}
	// ClockMirage (R4.5's ratchet restriction) and the ratchet-integrated blade
	// that takes no ratchet at all.
	if !have[domain.PartTypeBlade]["ClockMirage"] {
		t.Error("ClockMirage blade is missing — the ratchet restriction keys off it")
	}
	if !have[domain.PartTypeRatchetBlade]["GloryValkyrie"] {
		t.Error("GloryValkyrie ratchet-integrated blade is missing")
	}
	// The other two-slot parts: a bit that brings its own ratchet.
	for _, n := range []string{"Operate", "Turbo"} {
		if !have[domain.PartTypeRatchetBit][n] {
			t.Errorf("ratchet-integrated bit %q is missing", n)
		}
	}
}

// Only Bits carry an abbreviation, and the seed already proved the point: Flat
// is F, Low Orb is LO.
func TestBitAbbreviations(t *testing.T) {
	if got := Abbr("Flat"); got != "F" {
		t.Errorf("Flat abbreviation = %q, want F", got)
	}
	if got := Abbr("Low Orb"); got != "LO" {
		t.Errorf("Low Orb abbreviation = %q, want LO", got)
	}
	if got := Abbr("Break"); got != "" {
		t.Errorf("Break is an Over Blade and has no abbreviation; got %q", got)
	}
}
