package database_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

func TestIsUniqueViolation(t *testing.T) {
	if !database.IsUniqueViolation(fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: "23505"})) {
		t.Fatal("wrapped unique violation not detected")
	}
	if database.IsUniqueViolation(&pgconn.PgError{Code: "23503"}) {
		t.Fatal("foreign key violation reported as unique violation")
	}
	if database.IsUniqueViolation(errors.New("other")) {
		t.Fatal("plain error reported as unique violation")
	}
	if database.IsUniqueViolation(nil) {
		t.Fatal("nil error reported as unique violation")
	}
}
