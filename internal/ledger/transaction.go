package ledger

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

const (
	// ScopePostTransaction is the idempotency scope used by PostTransaction.
	ScopePostTransaction = "ledger.post_transaction"
	// ScopeReverseTransaction is the idempotency scope used by ReverseTransaction.
	ScopeReverseTransaction = "ledger.reverse_transaction"
	// ScopeReverseTransactionOriginal is the canonical reversal scope keyed by
	// original transaction ID so each transaction can be reversed only once.
	ScopeReverseTransactionOriginal = "ledger.reverse_transaction.original"
	// ReasonCodeReversal is the default reason code for a reversing transaction.
	ReasonCodeReversal = "REVERSAL"

	idempotencyStatusCreated = 201
)

var (
	// ErrUnbalancedTransaction means total debit and credit do not match.
	ErrUnbalancedTransaction = errors.New("ledger: transaction is not balanced")
	// ErrAccountNotFound means a posting references an unknown account code.
	ErrAccountNotFound = errors.New("ledger: account not found")
	// ErrTransactionNotFound means the requested ledger transaction does not exist.
	ErrTransactionNotFound = errors.New("ledger: transaction not found")
)

// PostingInput is one debit or credit line in a transaction.
type PostingInput struct {
	AccountCode string `json:"account_code"`
	Debit       int64  `json:"debit"`
	Credit      int64  `json:"credit"`
}

// TransactionInput describes one balanced double-entry transaction.
type TransactionInput struct {
	Reference     string         `json:"reference,omitempty"`
	Description   string         `json:"description"`
	Currency      string         `json:"currency"`
	Scale         int32          `json:"scale"`
	PolicyVersion string         `json:"policy_version,omitempty"`
	ReasonCode    string         `json:"reason_code"`
	OccurredAt    *time.Time     `json:"occurred_at,omitempty"`
	Postings      []PostingInput `json:"postings"`
}

// PostTransactionInput is the command input for PostTransaction.
type PostTransactionInput struct {
	IdempotencyKey string `json:"idempotency_key"`
	TransactionInput
}

// ReverseTransactionInput is the command input for reversing an existing transaction.
type ReverseTransactionInput struct {
	IdempotencyKey string     `json:"idempotency_key"`
	TransactionID  string     `json:"transaction_id"`
	Reference      string     `json:"reference,omitempty"`
	Description    string     `json:"description,omitempty"`
	PolicyVersion  string     `json:"policy_version,omitempty"`
	ReasonCode     string     `json:"reason_code,omitempty"`
	OccurredAt     *time.Time `json:"occurred_at,omitempty"`
}

// Account is a chart-of-accounts row.
type Account struct {
	ID            string    `json:"id"`
	Code          string    `json:"code"`
	Name          string    `json:"name"`
	AccountType   string    `json:"account_type"`
	NormalBalance string    `json:"normal_balance"`
	IsSystem      bool      `json:"is_system"`
	CreatedAt     time.Time `json:"created_at"`
}

// Entry is one immutable ledger line.
type Entry struct {
	ID            string    `json:"id"`
	TransactionID string    `json:"transaction_id"`
	AccountID     string    `json:"account_id"`
	AccountCode   string    `json:"account_code"`
	EntryNo       int       `json:"entry_no"`
	Debit         int64     `json:"debit"`
	Credit        int64     `json:"credit"`
	Currency      string    `json:"currency"`
	Scale         int32     `json:"scale"`
	CreatedAt     time.Time `json:"created_at"`
}

// Transaction is an immutable balanced journal entry with its lines.
type Transaction struct {
	ID               string    `json:"id"`
	IdempotencyScope string    `json:"idempotency_scope"`
	IdempotencyKey   string    `json:"idempotency_key"`
	Reference        string    `json:"reference,omitempty"`
	Description      string    `json:"description"`
	Currency         string    `json:"currency"`
	Scale            int32     `json:"scale"`
	PolicyVersion    string    `json:"policy_version,omitempty"`
	ReasonCode       string    `json:"reason_code"`
	OccurredAt       time.Time `json:"occurred_at"`
	CreatedAt        time.Time `json:"created_at"`
	Entries          []Entry   `json:"entries"`
}

// PostTransactionResult reports the posted or replayed transaction.
type PostTransactionResult struct {
	Transaction Transaction `json:"transaction"`
	Replayed    bool        `json:"replayed"`
}

// PostTransaction validates and posts a balanced transaction and owns its
// idempotency claim in the ledger.idempotency_keys table. A repeated key with
// the same request returns the stored transaction and adds no rows.
func PostTransaction(ctx context.Context, tx *database.ModuleTx, input PostTransactionInput) (PostTransactionResult, error) {
	if err := requireLedgerTx(tx); err != nil {
		return PostTransactionResult{}, err
	}
	key := strings.TrimSpace(input.IdempotencyKey)
	if key == "" {
		return PostTransactionResult{}, fmt.Errorf("ledger: idempotency_key is required")
	}
	if err := validateTransactionInput(input.TransactionInput); err != nil {
		return PostTransactionResult{}, err
	}
	if err := validateGenericPostings(ctx, tx, input.Postings); err != nil {
		return PostTransactionResult{}, err
	}

	requestHash, err := transactionRequestHash(input.TransactionInput)
	if err != nil {
		return PostTransactionResult{}, err
	}
	claim, err := ClaimIdempotency(ctx, tx, ScopePostTransaction, key, requestHash)
	if err != nil {
		return PostTransactionResult{}, err
	}
	if claim.Replay != nil {
		var stored Transaction
		if err := json.Unmarshal(claim.Replay.Body, &stored); err != nil {
			return PostTransactionResult{}, fmt.Errorf("ledger: decode idempotent transaction: %w", err)
		}
		return PostTransactionResult{Transaction: stored, Replayed: true}, nil
	}

	posted, err := postClaimedTransaction(ctx, tx, ScopePostTransaction, key, input.TransactionInput)
	if err != nil {
		return PostTransactionResult{}, err
	}
	body, err := json.Marshal(posted)
	if err != nil {
		return PostTransactionResult{}, fmt.Errorf("ledger: encode transaction response: %w", err)
	}
	if err := CompleteIdempotency(ctx, tx, ScopePostTransaction, key, idempotencyStatusCreated, body); err != nil {
		return PostTransactionResult{}, err
	}
	return PostTransactionResult{Transaction: posted}, nil
}

// PostTransactionInCommand posts a transaction inside a caller-owned
// idempotency claim. The caller must claim (scope, key) in the same transaction
// and complete that claim before commit.
func PostTransactionInCommand(ctx context.Context, tx *database.ModuleTx, scope, key string, input TransactionInput) (Transaction, error) {
	if err := requireLedgerTx(tx); err != nil {
		return Transaction{}, err
	}
	scope = strings.TrimSpace(scope)
	key = strings.TrimSpace(key)
	if scope == "" {
		return Transaction{}, fmt.Errorf("ledger: idempotency scope is required")
	}
	if key == "" {
		return Transaction{}, fmt.Errorf("ledger: idempotency key is required")
	}
	if err := validateTransactionInput(input); err != nil {
		return Transaction{}, err
	}
	if err := validateGenericPostings(ctx, tx, input.Postings); err != nil {
		return Transaction{}, err
	}
	return postClaimedTransaction(ctx, tx, scope, key, input)
}

// ReverseTransaction posts a new transaction with debit and credit swapped for
// every entry of the original transaction. The original rows are not changed.
func ReverseTransaction(ctx context.Context, tx *database.ModuleTx, input ReverseTransactionInput) (PostTransactionResult, error) {
	if err := requireLedgerTx(tx); err != nil {
		return PostTransactionResult{}, err
	}
	key := strings.TrimSpace(input.IdempotencyKey)
	transactionID := strings.TrimSpace(input.TransactionID)
	if key == "" {
		return PostTransactionResult{}, fmt.Errorf("ledger: idempotency_key is required")
	}
	if transactionID == "" {
		return PostTransactionResult{}, fmt.Errorf("ledger: transaction_id is required")
	}

	normalizedOccurredAt := input.OccurredAt
	if normalizedOccurredAt != nil {
		utc := normalizedOccurredAt.UTC()
		normalizedOccurredAt = &utc
	}
	hashInput := struct {
		TransactionID string     `json:"transaction_id"`
		Reference     string     `json:"reference,omitempty"`
		Description   string     `json:"description,omitempty"`
		PolicyVersion string     `json:"policy_version,omitempty"`
		ReasonCode    string     `json:"reason_code,omitempty"`
		OccurredAt    *time.Time `json:"occurred_at,omitempty"`
	}{
		TransactionID: transactionID,
		Reference:     input.Reference,
		Description:   input.Description,
		PolicyVersion: input.PolicyVersion,
		ReasonCode:    input.ReasonCode,
		OccurredAt:    normalizedOccurredAt,
	}
	requestHash, err := hashRequest(hashInput)
	if err != nil {
		return PostTransactionResult{}, err
	}
	claim, err := ClaimIdempotency(ctx, tx, ScopeReverseTransaction, key, requestHash)
	if err != nil {
		return PostTransactionResult{}, err
	}
	if claim.Replay != nil {
		var stored Transaction
		if err := json.Unmarshal(claim.Replay.Body, &stored); err != nil {
			return PostTransactionResult{}, fmt.Errorf("ledger: decode idempotent reversal: %w", err)
		}
		return PostTransactionResult{Transaction: stored, Replayed: true}, nil
	}

	canonicalClaim, err := ClaimIdempotency(ctx, tx, ScopeReverseTransactionOriginal, transactionID, requestHash)
	if err != nil {
		return PostTransactionResult{}, err
	}
	if canonicalClaim.Replay != nil {
		var stored Transaction
		if err := json.Unmarshal(canonicalClaim.Replay.Body, &stored); err != nil {
			return PostTransactionResult{}, fmt.Errorf("ledger: decode idempotent reversal: %w", err)
		}
		if err := CompleteIdempotency(ctx, tx, ScopeReverseTransaction, key, canonicalClaim.Replay.Status, canonicalClaim.Replay.Body); err != nil {
			return PostTransactionResult{}, err
		}
		return PostTransactionResult{Transaction: stored, Replayed: true}, nil
	}

	linked, found, err := getLinkedReversal(ctx, tx, transactionID)
	if err != nil {
		return PostTransactionResult{}, err
	}
	if found {
		var storedHash []byte
		err := tx.QueryRow(ctx, `
			SELECT request_hash
			FROM idempotency_keys
			WHERE scope = $1 AND idempotency_key = $2`,
			linked.IdempotencyScope, linked.IdempotencyKey).Scan(&storedHash)
		if err != nil {
			return PostTransactionResult{}, fmt.Errorf("ledger: read reversal idempotency hash: %w", err)
		}
		if !bytes.Equal(storedHash, requestHash) {
			return PostTransactionResult{}, ErrIdempotencyConflict
		}
		body, err := json.Marshal(linked)
		if err != nil {
			return PostTransactionResult{}, fmt.Errorf("ledger: encode reversal response: %w", err)
		}
		if err := CompleteIdempotency(ctx, tx, ScopeReverseTransactionOriginal, transactionID, idempotencyStatusCreated, body); err != nil {
			return PostTransactionResult{}, err
		}
		if err := CompleteIdempotency(ctx, tx, ScopeReverseTransaction, key, idempotencyStatusCreated, body); err != nil {
			return PostTransactionResult{}, err
		}
		return PostTransactionResult{Transaction: linked, Replayed: true}, nil
	}

	original, err := getTransaction(ctx, tx, transactionID)
	if err != nil {
		return PostTransactionResult{}, err
	}
	var poolAttributed bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM transaction_attributions WHERE transaction_id = $1::uuid
		) OR EXISTS (
			SELECT 1
			FROM entries e
			JOIN accounts a ON a.id = e.account_id
			WHERE e.transaction_id = $1::uuid AND a.is_system
		)`, transactionID).Scan(&poolAttributed); err != nil {
		return PostTransactionResult{}, fmt.Errorf("ledger: check reversal eligibility: %w", err)
	}
	if poolAttributed {
		return PostTransactionResult{}, fmt.Errorf(
			"%w: %s", ErrPoolAttributedReversalUnsupported, transactionID,
		)
	}

	reversalInput := TransactionInput{
		Reference:     strings.TrimSpace(input.Reference),
		Description:   strings.TrimSpace(input.Description),
		Currency:      original.Currency,
		Scale:         original.Scale,
		PolicyVersion: strings.TrimSpace(input.PolicyVersion),
		ReasonCode:    strings.TrimSpace(input.ReasonCode),
		OccurredAt:    normalizedOccurredAt,
		Postings:      make([]PostingInput, 0, len(original.Entries)),
	}
	if reversalInput.Reference == "" {
		reversalInput.Reference = "reversal:" + original.ID
	}
	if reversalInput.Description == "" {
		reversalInput.Description = "Reversal of transaction " + original.ID
	}
	if reversalInput.PolicyVersion == "" {
		reversalInput.PolicyVersion = original.PolicyVersion
	}
	if reversalInput.ReasonCode == "" {
		reversalInput.ReasonCode = ReasonCodeReversal
	}
	for _, entry := range original.Entries {
		reversalInput.Postings = append(reversalInput.Postings, PostingInput{
			AccountCode: entry.AccountCode,
			Debit:       entry.Credit,
			Credit:      entry.Debit,
		})
	}
	if err := validateTransactionInput(reversalInput); err != nil {
		return PostTransactionResult{}, err
	}

	posted, err := postClaimedTransaction(ctx, tx, ScopeReverseTransaction, key, reversalInput)
	if err != nil {
		return PostTransactionResult{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO reversal_links (original_transaction_id, reversal_transaction_id)
		VALUES ($1::uuid, $2::uuid)`, transactionID, posted.ID); err != nil {
		return PostTransactionResult{}, fmt.Errorf("ledger: link reversal: %w", err)
	}
	body, err := json.Marshal(posted)
	if err != nil {
		return PostTransactionResult{}, fmt.Errorf("ledger: encode reversal response: %w", err)
	}
	if err := CompleteIdempotency(ctx, tx, ScopeReverseTransaction, key, idempotencyStatusCreated, body); err != nil {
		return PostTransactionResult{}, err
	}
	if err := CompleteIdempotency(ctx, tx, ScopeReverseTransactionOriginal, transactionID, idempotencyStatusCreated, body); err != nil {
		return PostTransactionResult{}, err
	}
	return PostTransactionResult{Transaction: posted}, nil
}

// GetTransaction loads one transaction with its entries and account codes.
func GetTransaction(ctx context.Context, tx *database.ModuleTx, transactionID string) (Transaction, error) {
	if err := requireLedgerTx(tx); err != nil {
		return Transaction{}, err
	}
	transactionID = strings.TrimSpace(transactionID)
	if transactionID == "" {
		return Transaction{}, fmt.Errorf("ledger: transaction_id is required")
	}
	return getTransaction(ctx, tx, transactionID)
}

// ListAccounts lists the chart of accounts ordered by code.
func ListAccounts(ctx context.Context, tx *database.ModuleTx) ([]Account, error) {
	if err := requireLedgerTx(tx); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text, code, name, account_type, normal_balance, is_system, created_at
		FROM accounts
		ORDER BY code`)
	if err != nil {
		return nil, fmt.Errorf("ledger: list accounts: %w", err)
	}
	defer rows.Close()

	accounts := make([]Account, 0)
	for rows.Next() {
		var account Account
		if err := rows.Scan(
			&account.ID,
			&account.Code,
			&account.Name,
			&account.AccountType,
			&account.NormalBalance,
			&account.IsSystem,
			&account.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("ledger: scan account: %w", err)
		}
		accounts = append(accounts, account)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("ledger: iterate accounts: %w", err)
	}
	return accounts, nil
}

func validateTransactionInput(input TransactionInput) error {
	if err := validateCurrencyScale(input.Currency, input.Scale); err != nil {
		return err
	}
	if strings.TrimSpace(input.Description) == "" {
		return fmt.Errorf("ledger: description is required")
	}
	if strings.TrimSpace(input.ReasonCode) == "" {
		return fmt.Errorf("ledger: reason_code is required")
	}
	if len(input.Postings) < 2 {
		return fmt.Errorf("ledger: transaction needs at least two postings")
	}

	totalDebit := Money{Currency: input.Currency, Scale: input.Scale}
	totalCredit := Money{Currency: input.Currency, Scale: input.Scale}
	for i, posting := range input.Postings {
		line := i + 1
		if strings.TrimSpace(posting.AccountCode) == "" {
			return fmt.Errorf("ledger: posting %d account_code is required", line)
		}
		if posting.Debit < 0 || posting.Credit < 0 {
			return fmt.Errorf("ledger: posting %d amount must not be negative", line)
		}
		if (posting.Debit > 0) == (posting.Credit > 0) {
			return fmt.Errorf("ledger: posting %d needs exactly one positive debit or credit", line)
		}

		var err error
		if posting.Debit > 0 {
			totalDebit, err = totalDebit.Add(Money{
				Currency: input.Currency,
				Amount:   posting.Debit,
				Scale:    input.Scale,
			})
		} else {
			totalCredit, err = totalCredit.Add(Money{
				Currency: input.Currency,
				Amount:   posting.Credit,
				Scale:    input.Scale,
			})
		}
		if err != nil {
			return fmt.Errorf("ledger: posting %d: %w", line, err)
		}
	}

	if totalDebit.Amount == 0 || totalDebit.Amount != totalCredit.Amount {
		return fmt.Errorf(
			"%w: debit %d, credit %d",
			ErrUnbalancedTransaction, totalDebit.Amount, totalCredit.Amount,
		)
	}
	return nil
}

func transactionRequestHash(input TransactionInput) ([]byte, error) {
	normalized := input
	normalized.Postings = append([]PostingInput(nil), input.Postings...)
	if input.OccurredAt != nil {
		occurredAt := input.OccurredAt.UTC()
		normalized.OccurredAt = &occurredAt
	}
	return hashRequest(normalized)
}

func hashRequest(value any) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("ledger: hash request: %w", err)
	}
	sum := sha256.Sum256(raw)
	return sum[:], nil
}

type resolvedPosting struct {
	posting   PostingInput
	accountID string
}

func postClaimedTransaction(ctx context.Context, tx *database.ModuleTx, scope, key string, input TransactionInput) (Transaction, error) {
	resolved := make([]resolvedPosting, 0, len(input.Postings))
	for _, posting := range input.Postings {
		var accountID string
		err := tx.QueryRow(ctx, `
			SELECT id::text FROM accounts WHERE code = $1`, posting.AccountCode).Scan(&accountID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return Transaction{}, fmt.Errorf("%w: %q", ErrAccountNotFound, posting.AccountCode)
			}
			return Transaction{}, fmt.Errorf("ledger: resolve account %q: %w", posting.AccountCode, err)
		}
		resolved = append(resolved, resolvedPosting{posting: posting, accountID: accountID})
	}

	occurredAt := time.Now().UTC()
	if input.OccurredAt != nil {
		occurredAt = input.OccurredAt.UTC()
	}
	var referenceArg, policyVersionArg any
	if strings.TrimSpace(input.Reference) != "" {
		referenceArg = input.Reference
	}
	if strings.TrimSpace(input.PolicyVersion) != "" {
		policyVersionArg = input.PolicyVersion
	}

	var transactionID string
	err := tx.QueryRow(ctx, `
		INSERT INTO transactions (
			idempotency_scope, idempotency_key, reference, description,
			currency, amount_scale, policy_version, reason_code, occurred_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id::text`,
		scope, key, referenceArg, input.Description,
		input.Currency, input.Scale, policyVersionArg, input.ReasonCode, occurredAt,
	).Scan(&transactionID)
	if err != nil {
		return Transaction{}, fmt.Errorf("ledger: insert transaction: %w", err)
	}

	for i, item := range resolved {
		if _, err := tx.Exec(ctx, `
			INSERT INTO entries (
				transaction_id, account_id, entry_no, debit, credit, currency, amount_scale
			)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7)`,
			transactionID, item.accountID, i+1,
			item.posting.Debit, item.posting.Credit, input.Currency, input.Scale,
		); err != nil {
			return Transaction{}, fmt.Errorf("ledger: insert entry %d: %w", i+1, err)
		}
	}
	return getTransaction(ctx, tx, transactionID)
}

func getLinkedReversal(ctx context.Context, tx *database.ModuleTx, originalTransactionID string) (Transaction, bool, error) {
	var reversalID string
	err := tx.QueryRow(ctx, `
		SELECT reversal_transaction_id::text
		FROM reversal_links
		WHERE original_transaction_id = $1::uuid`, originalTransactionID).Scan(&reversalID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Transaction{}, false, nil
		}
		return Transaction{}, false, fmt.Errorf("ledger: get reversal link: %w", err)
	}
	reversal, err := getTransaction(ctx, tx, reversalID)
	if err != nil {
		return Transaction{}, false, err
	}
	return reversal, true, nil
}

func getTransaction(ctx context.Context, tx *database.ModuleTx, transactionID string) (Transaction, error) {
	var transaction Transaction
	err := tx.QueryRow(ctx, `
		SELECT id::text, idempotency_scope, idempotency_key,
		       COALESCE(reference, ''), description, currency, amount_scale,
		       COALESCE(policy_version, ''), reason_code, occurred_at, created_at
		FROM transactions
		WHERE id = $1::uuid`, transactionID).Scan(
		&transaction.ID,
		&transaction.IdempotencyScope,
		&transaction.IdempotencyKey,
		&transaction.Reference,
		&transaction.Description,
		&transaction.Currency,
		&transaction.Scale,
		&transaction.PolicyVersion,
		&transaction.ReasonCode,
		&transaction.OccurredAt,
		&transaction.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Transaction{}, fmt.Errorf("%w: %s", ErrTransactionNotFound, transactionID)
		}
		return Transaction{}, fmt.Errorf("ledger: get transaction: %w", err)
	}

	rows, err := tx.Query(ctx, `
		SELECT e.id::text, e.transaction_id::text, e.account_id::text, a.code,
		       e.entry_no, e.debit::bigint, e.credit::bigint,
		       e.currency, e.amount_scale, e.created_at
		FROM entries e
		JOIN accounts a ON a.id = e.account_id
		WHERE e.transaction_id = $1::uuid
		ORDER BY e.entry_no`, transactionID)
	if err != nil {
		return Transaction{}, fmt.Errorf("ledger: get entries: %w", err)
	}
	defer rows.Close()

	transaction.Entries = make([]Entry, 0)
	for rows.Next() {
		var entry Entry
		if err := rows.Scan(
			&entry.ID,
			&entry.TransactionID,
			&entry.AccountID,
			&entry.AccountCode,
			&entry.EntryNo,
			&entry.Debit,
			&entry.Credit,
			&entry.Currency,
			&entry.Scale,
			&entry.CreatedAt,
		); err != nil {
			return Transaction{}, fmt.Errorf("ledger: scan entry: %w", err)
		}
		transaction.Entries = append(transaction.Entries, entry)
	}
	if err := rows.Err(); err != nil {
		return Transaction{}, fmt.Errorf("ledger: iterate entries: %w", err)
	}
	return transaction, nil
}
