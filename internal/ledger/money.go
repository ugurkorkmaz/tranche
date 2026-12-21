package ledger

import (
	"fmt"
	"math"
	"regexp"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

// Money is a scaled integer amount with an explicit currency and scale.
// It never uses floating-point types.
type Money struct {
	Currency string `json:"currency"`
	Amount   int64  `json:"amount"`
	Scale    int32  `json:"scale"`
}

// Validate checks the currency, scale, and non-negative amount rules.
func (m Money) Validate() error {
	if !currencyPattern.MatchString(m.Currency) {
		return fmt.Errorf("ledger: invalid currency %q", m.Currency)
	}
	if m.Scale < 0 || m.Scale > 9 {
		return fmt.Errorf("ledger: scale %d is outside 0-9", m.Scale)
	}
	if m.Amount < 0 {
		return fmt.Errorf("ledger: amount must not be negative")
	}
	return nil
}

// Add adds two amounts with the same currency and scale and checks int64 overflow.
func (m Money) Add(other Money) (Money, error) {
	if err := m.Validate(); err != nil {
		return Money{}, err
	}
	if err := other.Validate(); err != nil {
		return Money{}, err
	}
	if m.Currency != other.Currency || m.Scale != other.Scale {
		return Money{}, fmt.Errorf(
			"ledger: cannot add %s/%d and %s/%d",
			m.Currency, m.Scale, other.Currency, other.Scale,
		)
	}
	if other.Amount > math.MaxInt64-m.Amount {
		return Money{}, fmt.Errorf("ledger: amount overflow")
	}
	return Money{Currency: m.Currency, Amount: m.Amount + other.Amount, Scale: m.Scale}, nil
}

func validateCurrencyScale(currency string, scale int32) error {
	return Money{Currency: currency, Scale: scale}.Validate()
}

func requireLedgerTx(tx *database.ModuleTx) error {
	if tx == nil {
		return fmt.Errorf("ledger: transaction is nil")
	}
	if tx.Module() != database.Ledger {
		return fmt.Errorf("ledger: requires the ledger module, got %q", tx.Module())
	}
	return nil
}
