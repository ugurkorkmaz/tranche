package ledger_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ugurkorkmaz/tranche/internal/ledger"
)

func TestMoney(t *testing.T) {
	sum, err := (ledger.Money{Currency: "TRY", Amount: 1000, Scale: 2}).
		Add(ledger.Money{Currency: "TRY", Amount: 250, Scale: 2})
	if err != nil {
		t.Fatalf("add money: %v", err)
	}
	if sum.Currency != "TRY" || sum.Scale != 2 || sum.Amount != 1250 {
		t.Errorf("sum = %+v, want TRY/2 1250", sum)
	}

	for _, invalid := range []ledger.Money{
		{Currency: "try", Amount: 1, Scale: 2},
		{Currency: "TRY", Amount: 1, Scale: 10},
		{Currency: "TRY", Amount: -1, Scale: 2},
	} {
		if err := invalid.Validate(); err == nil {
			t.Errorf("invalid money %+v passed validation", invalid)
		}
	}

	if _, err := (ledger.Money{Currency: "TRY", Amount: 1, Scale: 2}).
		Add(ledger.Money{Currency: "USD", Amount: 1, Scale: 2}); err == nil {
		t.Error("adding different currencies succeeded")
	}
	if _, err := (ledger.Money{Currency: "TRY", Amount: math.MaxInt64, Scale: 2}).
		Add(ledger.Money{Currency: "TRY", Amount: 1, Scale: 2}); err == nil {
		t.Error("overflowing money addition succeeded")
	}
}

func TestLedgerCodeHasNoFloatingPointTypes(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("list Go files: %v", err)
	}
	for _, filename := range files {
		if strings.HasSuffix(filename, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), filename, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", filename, err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.Ident:
				if n.Name == "float32" || n.Name == "float64" {
					t.Errorf("%s uses floating-point type %s", filename, n.Name)
				}
			case *ast.BasicLit:
				if n.Kind == token.FLOAT {
					t.Errorf("%s uses floating-point literal %s", filename, n.Value)
				}
			}
			return true
		})
	}
}
