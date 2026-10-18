package store

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// The columns and the placeholders are two halves of one INSERT. When a column
// is added they must grow together; a mismatch is a Postgres error that the
// in-memory store never produces, so this is the one check that catches it.
func TestMatchInsertColumnsMatchPlaceholders(t *testing.T) {
	cols := strings.Split(strings.Trim(matchInsertCols, "()"), ",")
	placeholders := regexp.MustCompile(`\$\d+`).FindAllString(matchInsertValues, -1)
	if len(cols) != len(placeholders) {
		t.Fatalf("match insert has %d columns but %d placeholders", len(cols), len(placeholders))
	}
	for i, p := range placeholders {
		if want := fmt.Sprintf("$%d", i+1); p != want {
			t.Fatalf("placeholder %d = %s, want %s", i, p, want)
		}
	}
}
