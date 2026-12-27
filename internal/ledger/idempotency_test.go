package ledger_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/ugurkorkmaz/tranche/internal/ledger"
)

func TestClaimCommandHashErrorPreservesPrefix(t *testing.T) {
	_, err := ledger.ClaimCommand(context.Background(), nil, "pool", "scope", "key", make(chan int))
	if err == nil {
		t.Fatal("ClaimCommand error = nil, want hash error")
	}
	if !strings.Contains(err.Error(), "pool: hash request: json:") {
		t.Fatalf("ClaimCommand error = %q, want pool hash prefix", err)
	}
}

func TestCompleteCommandEncodeErrorPreservesPrefix(t *testing.T) {
	err := ledger.CompleteCommand(context.Background(), nil, "liquidity", "scope", "key", 200, make(chan int))
	if err == nil {
		t.Fatal("CompleteCommand error = nil, want encode error")
	}
	if !strings.Contains(err.Error(), "liquidity: encode idempotent response: json:") {
		t.Fatalf("CompleteCommand error = %q, want liquidity encode prefix", err)
	}
}

func TestReplayResult(t *testing.T) {
	type response struct {
		ID    string `json:"id"`
		Count int    `json:"count"`
	}

	t.Run("decodes stored body with prefix", func(t *testing.T) {
		claim := ledger.IdempotencyClaim{Replay: &ledger.IdempotencyReplay{
			Body: []byte(`{"id":"p-1","count":2}`),
		}}
		got, err := ledger.ReplayResult[response](claim, "pool")
		if err != nil {
			t.Fatalf("ReplayResult error = %v", err)
		}
		if got.ID != "p-1" || got.Count != 2 {
			t.Fatalf("ReplayResult = %+v, want id p-1 count 2", got)
		}
	})

	t.Run("default prefix supports single-argument call", func(t *testing.T) {
		claim := ledger.IdempotencyClaim{Replay: &ledger.IdempotencyReplay{Body: []byte(`{"id":"p-2"}`)}}
		got, err := ledger.ReplayResult[response](claim)
		if err != nil || got.ID != "p-2" {
			t.Fatalf("ReplayResult = %+v, %v, want id p-2", got, err)
		}
	})

	t.Run("malformed body wraps json error", func(t *testing.T) {
		claim := ledger.IdempotencyClaim{Replay: &ledger.IdempotencyReplay{Body: []byte(`{"id":`)}}
		_, err := ledger.ReplayResult[response](claim, "collateral")
		if err == nil {
			t.Fatal("ReplayResult error = nil, want malformed body error")
		}
		if !strings.HasPrefix(err.Error(), "collateral: decode idempotent response: ") {
			t.Fatalf("ReplayResult error = %q, want collateral decode prefix", err)
		}
		var syntaxErr *json.SyntaxError
		if !errors.As(err, &syntaxErr) {
			t.Fatalf("ReplayResult error = %v, want wrapped *json.SyntaxError", err)
		}
	})

	t.Run("missing replay returns error", func(t *testing.T) {
		_, err := ledger.ReplayResult[response](ledger.IdempotencyClaim{}, "runtime")
		if err == nil {
			t.Fatal("ReplayResult error = nil, want missing replay error")
		}
		if !strings.Contains(err.Error(), "runtime: decode idempotent response: replay is missing") {
			t.Fatalf("ReplayResult error = %q, want missing replay message", err)
		}
	})
}
