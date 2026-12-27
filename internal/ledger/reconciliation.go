package ledger

import (
	"context"
	"fmt"
	"time"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

// Period defines a half-open reconciliation window [Start, End) for one currency and scale.
type Period struct {
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	Currency string    `json:"currency"`
	Scale    int32     `json:"scale"`
}

// Validate checks the period bounds, currency, and scale.
func (p Period) Validate() error {
	if p.Start.IsZero() || p.End.IsZero() {
		return fmt.Errorf("ledger: period start and end are required")
	}
	if !p.Start.Before(p.End) {
		return fmt.Errorf("ledger: period start must be before end")
	}
	return validateCurrencyScale(p.Currency, p.Scale)
}

// AccountBalance is one account's debit, credit, and net balance in a report.
type AccountBalance struct {
	AccountID   string `json:"account_id"`
	AccountCode string `json:"account_code"`
	Debit       int64  `json:"debit"`
	Credit      int64  `json:"credit"`
	Net         int64  `json:"net"`
}

// ReconciliationReport is the zero-tolerance trial balance for a period.
type ReconciliationReport struct {
	Period      Period           `json:"period"`
	Accounts    []AccountBalance `json:"accounts"`
	TotalDebit  int64            `json:"total_debit"`
	TotalCredit int64            `json:"total_credit"`
	Balanced    bool             `json:"balanced"`
}

// ReconciliationIssue describes one drift with the account and period attached.
type ReconciliationIssue struct {
	PeriodStart   time.Time `json:"period_start"`
	PeriodEnd     time.Time `json:"period_end"`
	Currency      string    `json:"currency"`
	Scale         int32     `json:"scale"`
	AccountCode   string    `json:"account_code"`
	TransactionID string    `json:"transaction_id,omitempty"`
	Expected      int64     `json:"expected,omitempty"`
	Actual        int64     `json:"actual,omitempty"`
	Difference    int64     `json:"difference,omitempty"`
	Reason        string    `json:"reason"`
}

// ReconciliationError is returned when reconciliation finds any drift.
type ReconciliationError struct {
	Issues []ReconciliationIssue
}

func (e *ReconciliationError) Error() string {
	if e == nil || len(e.Issues) == 0 {
		return "ledger: reconciliation drift"
	}
	issue := e.Issues[0]
	account := issue.AccountCode
	if account == "" {
		account = "(no account)"
	}
	return fmt.Sprintf(
		"ledger: reconciliation drift for account %s in period %s to %s: %s (expected=%d actual=%d difference=%d)",
		account,
		issue.PeriodStart.UTC().Format(time.RFC3339),
		issue.PeriodEnd.UTC().Format(time.RFC3339),
		issue.Reason,
		issue.Expected,
		issue.Actual,
		issue.Difference,
	)
}

// ReconcilePeriod checks every transaction in the period and the period totals
// with zero tolerance. Any imbalance returns *ReconciliationError with the
// affected account codes and period bounds.
func ReconcilePeriod(ctx context.Context, tx *database.ModuleTx, input Period) (ReconciliationReport, error) {
	if err := requireLedgerTx(tx); err != nil {
		return ReconciliationReport{}, err
	}
	if err := input.Validate(); err != nil {
		return ReconciliationReport{}, err
	}
	period := Period{
		Start:    input.Start.UTC(),
		End:      input.End.UTC(),
		Currency: input.Currency,
		Scale:    input.Scale,
	}

	balances, err := queryAccountBalances(ctx, tx, period.Start, period.End, period.Currency, period.Scale)
	if err != nil {
		return ReconciliationReport{}, err
	}
	report := ReconciliationReport{
		Period:   period,
		Accounts: balances,
		Balanced: true,
	}
	for _, balance := range balances {
		report.TotalDebit += balance.Debit
		report.TotalCredit += balance.Credit
	}

	type transactionTotal struct {
		id     string
		debit  int64
		credit int64
		lines  int64
	}
	rows, err := tx.Query(ctx, `
		SELECT t.id::text,
		       COALESCE(SUM(e.debit), 0)::bigint,
		       COALESCE(SUM(e.credit), 0)::bigint,
		       COUNT(e.id)
		FROM transactions t
		LEFT JOIN entries e ON e.transaction_id = t.id
		WHERE t.occurred_at >= $1
		  AND t.occurred_at < $2
		  AND t.currency = $3
		  AND t.amount_scale = $4
		GROUP BY t.id
		ORDER BY t.id`,
		period.Start, period.End, period.Currency, period.Scale)
	if err != nil {
		return ReconciliationReport{}, fmt.Errorf("ledger: query period transactions: %w", err)
	}

	unbalanced := make([]transactionTotal, 0)
	emptyTransactions := make([]string, 0)
	for rows.Next() {
		var total transactionTotal
		if err := rows.Scan(&total.id, &total.debit, &total.credit, &total.lines); err != nil {
			rows.Close()
			return ReconciliationReport{}, fmt.Errorf("ledger: scan period transaction: %w", err)
		}
		if total.lines == 0 {
			emptyTransactions = append(emptyTransactions, total.id)
			continue
		}
		if total.debit != total.credit || total.debit == 0 {
			unbalanced = append(unbalanced, total)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return ReconciliationReport{}, fmt.Errorf("ledger: iterate period transactions: %w", err)
	}
	rows.Close()

	issues := make([]ReconciliationIssue, 0)
	baseIssue := ReconciliationIssue{
		PeriodStart: period.Start,
		PeriodEnd:   period.End,
		Currency:    period.Currency,
		Scale:       period.Scale,
	}
	for _, transactionID := range emptyTransactions {
		issue := baseIssue
		issue.TransactionID = transactionID
		issue.Reason = "transaction has no entries"
		issues = append(issues, issue)
	}
	for _, total := range unbalanced {
		accountCodes, err := transactionAccountCodes(ctx, tx, total.id)
		if err != nil {
			return ReconciliationReport{}, err
		}
		if len(accountCodes) == 0 {
			accountCodes = []string{""}
		}
		for _, accountCode := range accountCodes {
			issue := baseIssue
			issue.AccountCode = accountCode
			issue.TransactionID = total.id
			issue.Expected = total.debit
			issue.Actual = total.credit
			issue.Difference = total.debit - total.credit
			issue.Reason = "unbalanced transaction"
			issues = append(issues, issue)
		}
	}

	if len(issues) == 0 && report.TotalDebit != report.TotalCredit {
		if len(balances) == 0 {
			issue := baseIssue
			issue.Expected = report.TotalDebit
			issue.Actual = report.TotalCredit
			issue.Difference = report.TotalDebit - report.TotalCredit
			issue.Reason = "period debit and credit totals differ"
			issues = append(issues, issue)
		} else {
			for _, balance := range balances {
				issue := baseIssue
				issue.AccountCode = balance.AccountCode
				issue.Expected = report.TotalDebit
				issue.Actual = report.TotalCredit
				issue.Difference = report.TotalDebit - report.TotalCredit
				issue.Reason = "period debit and credit totals differ"
				issues = append(issues, issue)
			}
		}
	}

	if len(issues) > 0 {
		report.Balanced = false
		return report, &ReconciliationError{Issues: issues}
	}
	return report, nil
}

const reconciliationBalancePredicate = "t.occurred_at >= $1 AND t.occurred_at < $2 AND t.currency = $3 AND t.amount_scale = $4"

func queryAccountBalances(ctx context.Context, tx *database.ModuleTx, start, end time.Time, currency string, scale int32) ([]AccountBalance, error) {
	return queryAccountBalancesMatching(ctx, tx, "account", reconciliationBalancePredicate, start, end, currency, scale)
}

func queryAccountBalancesMatching(ctx context.Context, tx *database.ModuleTx, label, predicate string, args ...any) ([]AccountBalance, error) {
	rows, err := tx.Query(ctx, `
		SELECT a.id::text, a.code, SUM(e.debit)::bigint, SUM(e.credit)::bigint
		FROM entries e
		JOIN transactions t ON t.id = e.transaction_id
		JOIN accounts a ON a.id = e.account_id
		WHERE `+predicate+`
		GROUP BY a.id, a.code
		ORDER BY a.code`, args...)
	if err != nil {
		return nil, fmt.Errorf("ledger: query %s balances: %w", label, err)
	}
	defer rows.Close()

	balances := make([]AccountBalance, 0)
	for rows.Next() {
		var balance AccountBalance
		if err := rows.Scan(&balance.AccountID, &balance.AccountCode, &balance.Debit, &balance.Credit); err != nil {
			return nil, fmt.Errorf("ledger: scan %s balance: %w", label, err)
		}
		balance.Net = balance.Debit - balance.Credit
		balances = append(balances, balance)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("ledger: iterate %s balances: %w", label, err)
	}
	return balances, nil
}

func transactionAccountCodes(ctx context.Context, tx *database.ModuleTx, transactionID string) ([]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT a.code
		FROM entries e
		JOIN accounts a ON a.id = e.account_id
		WHERE e.transaction_id = $1::uuid
		ORDER BY a.code`, transactionID)
	if err != nil {
		return nil, fmt.Errorf("ledger: query transaction accounts: %w", err)
	}
	defer rows.Close()

	codes := make([]string, 0)
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, fmt.Errorf("ledger: scan transaction account: %w", err)
		}
		codes = append(codes, code)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("ledger: iterate transaction accounts: %w", err)
	}
	return codes, nil
}
