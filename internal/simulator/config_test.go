package simulator_test

import (
	"testing"

	"github.com/ugurkorkmaz/tranche/internal/simulator"
)

func TestSameDatabaseNormalizesEquivalentURLs(t *testing.T) {
	base := "postgres://postgres:postgres@localhost:5432/tranche"
	equivalent := []string{
		base,
		"postgres://postgres:postgres@127.0.0.1:5432/tranche",
		"postgres://postgres:postgres@localhost/tranche",
		"postgres://postgres:postgres@localhost:5432/tranche?sslmode=disable",
		"postgres://postgres:postgres@[::1]:5432/tranche",
	}
	for _, other := range equivalent {
		same, err := simulator.SameDatabase(base, other)
		if err != nil || !same {
			t.Errorf("SameDatabase(%q, %q) = %v, %v; want true, nil", base, other, same, err)
		}
	}
	distinct := []string{
		"postgres://postgres:postgres@localhost:5432/tranche_sim",
		"postgres://postgres:postgres@localhost:5433/tranche",
		"postgres://postgres:postgres@db.internal:5432/tranche",
	}
	for _, other := range distinct {
		same, err := simulator.SameDatabase(base, other)
		if err != nil || same {
			t.Errorf("SameDatabase(%q, %q) = %v, %v; want false, nil", base, other, same, err)
		}
	}
}
