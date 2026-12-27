package ledger

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

const (
	// ScopeInitializePoolBaseline is the idempotency scope for an opening
	// balance baseline command.
	ScopeInitializePoolBaseline = "ledger.initialize_pool_baseline"

	// Pool attribution kinds.
	KindBaseline         = "BASELINE"
	KindQuotaPayment     = "QUOTA_PAYMENT"
	KindEarlyExit        = "EARLY_EXIT"
	KindBridgeDraw       = "BRIDGE_DRAW"
	KindBridgeRepayment  = "BRIDGE_REPAYMENT"
	KindBridgeFee        = "BRIDGE_FEE"
	KindAllocationPayout = "ALLOCATION_PAYOUT"
	KindReserveUse       = "RESERVE_USE"
	KindReserveRefill    = "RESERVE_REFILL"

	// ReasonCodeOpeningBalance is stored on the opening baseline journal.
	ReasonCodeOpeningBalance = "OPENING_BALANCE"
)

var (
	// ErrInvalidInput means a ledger command field is missing or malformed.
	ErrInvalidInput = errors.New("ledger: invalid input")
	// ErrPoolLedgerNotInitialized means a pool has no ledger state or baseline.
	ErrPoolLedgerNotInitialized = errors.New("ledger: pool ledger is not initialized")
	// ErrPoolLedgerAlreadyInitialized means a baseline was already recorded.
	ErrPoolLedgerAlreadyInitialized = errors.New("ledger: pool ledger is already initialized")
	// ErrSystemAccountRequiresDomainContext means a generic posting touched a
	// system account without a trusted pool command.
	ErrSystemAccountRequiresDomainContext = errors.New("ledger: system account posting requires domain context")
	// ErrPoolAttributedReversalUnsupported means a generic reversal targeted a
	// pool-attributed or system-account transaction.
	ErrPoolAttributedReversalUnsupported = errors.New("ledger: reversal of pool-attributed transaction is not supported")
	// ErrUnclassifiedSystemPosting means a system-account posting has no pool
	// attribution and cannot be classified safely.
	ErrUnclassifiedSystemPosting = errors.New("ledger: untagged system account posting")
	// ErrBaselineMismatch means supplied opening balances do not match the
	// persisted pool reserve or bridge state.
	ErrBaselineMismatch = errors.New("ledger: baseline does not match persisted pool balances")
	// ErrBaselineUnresolvedAllocation means a historical nonterminal allocation
	// blocks a cutover baseline for the requested opening period.
	ErrBaselineUnresolvedAllocation = errors.New("ledger: baseline has unresolved historical allocations")
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

var validAttributionKinds = map[string]bool{
	KindBaseline:         true,
	KindQuotaPayment:     true,
	KindEarlyExit:        true,
	KindBridgeDraw:       true,
	KindBridgeRepayment:  true,
	KindBridgeFee:        true,
	KindAllocationPayout: true,
	KindReserveUse:       true,
	KindReserveRefill:    true,
}

// PoolLedger is the server-owned ledger state of one pool.
type PoolLedger struct {
	PoolID                string
	Currency              string
	Scale                 int32
	OpenPeriod            int32
	BaselineTransactionID string
	CreatedAt             time.Time
}

// PoolBaselineEntry is one supplied balance-sheet opening balance line.
type PoolBaselineEntry struct {
	AccountCode string `json:"account_code"`
	Debit       int64  `json:"debit"`
	Credit      int64  `json:"credit"`
}

// InitializePoolBaselineInput initializes a legacy pool with one balanced
// opening-balance journal. It is a one-time admin command.
type InitializePoolBaselineInput struct {
	IdempotencyKey             string
	PoolID                     string
	Currency                   string
	Scale                      int32
	OpeningPeriod              int32
	ConfirmOpeningTrialBalance bool
	PolicyVersion              string
	ReasonCode                 string
	OccurredAt                 *time.Time
	Entries                    []PoolBaselineEntry
	ActorRef                   string
}

// PoolPeriodSummary is the ledger-derived cash movement summary of one pool
// period before the period close postings are applied.
type PoolPeriodCashSummary struct {
	OpeningCash           int64
	CashIn                int64
	ExitsPaid             int64
	ExitWithheldToReserve int64
	BridgeDrawn           int64
	BridgeRepaid          int64
	BridgeFeesPaid        int64
}

// PoolLedgerBalances is the attributed ledger account balance set checked
// against persisted liquidity state.
type PoolAccountBalances struct {
	PoolCash             int64
	ReserveBuffer        int64
	BridgePayable        int64
	ParticipantSavings   int64
	PoolRetainedSurplus  int64
	OpeningBalanceEquity int64
}

// InsertPoolLedger creates the zero-balance open-period state for a new pool.
func InsertPoolLedger(ctx context.Context, tx *database.ModuleTx, poolID, currency string, scale int32) error {
	if err := requireLedgerTx(tx); err != nil {
		return err
	}
	if err := validatePoolID(poolID); err != nil {
		return err
	}
	if err := (Money{Currency: currency, Scale: scale}).Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO pool_ledgers (pool_id, currency, amount_scale, open_period)
		VALUES ($1::uuid, $2, $3, 1)`, poolID, currency, scale)
	if err != nil {
		return fmt.Errorf("ledger: insert pool ledger: %w", err)
	}
	return nil
}

// LockPoolLedger locks and loads a pool's ledger state. A missing row means
// the pool is legacy and fails closed until an admin baseline is recorded.
func LockPoolLedger(ctx context.Context, tx *database.ModuleTx, poolID string) (PoolLedger, error) {
	if err := requireLedgerTx(tx); err != nil {
		return PoolLedger{}, err
	}
	if err := validatePoolID(poolID); err != nil {
		return PoolLedger{}, err
	}
	var item PoolLedger
	var baseline sql.NullString
	err := tx.QueryRow(ctx, `
		SELECT pool_id::text, currency, amount_scale, open_period,
		       baseline_transaction_id::text, created_at
		FROM pool_ledgers
		WHERE pool_id = $1::uuid
		FOR UPDATE`, poolID).Scan(
		&item.PoolID, &item.Currency, &item.Scale, &item.OpenPeriod,
		&baseline, &item.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PoolLedger{}, fmt.Errorf("%w: %s", ErrPoolLedgerNotInitialized, poolID)
		}
		return PoolLedger{}, fmt.Errorf("ledger: load pool ledger: %w", err)
	}
	if baseline.Valid {
		item.BaselineTransactionID = baseline.String
	}
	return item, nil
}

// AdvancePoolPeriod moves the open period from closedPeriod to the next period.
func AdvancePoolPeriod(ctx context.Context, tx *database.ModuleTx, poolID string, closedPeriod int32) error {
	if err := requireLedgerTx(tx); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
		UPDATE pool_ledgers
		SET open_period = $3 + 1, updated_at = now()
		WHERE pool_id = $1::uuid AND open_period = $2`, poolID, closedPeriod, closedPeriod)
	if err != nil {
		return fmt.Errorf("ledger: advance pool period: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("%w: pool %s open period changed while closing %d",
			ErrPoolLedgerNotInitialized, poolID, closedPeriod)
	}
	return nil
}

// PostPoolTransactionInCommand posts a ledger transaction attributed to the
// pool's current open period. The caller must already have claimed (scope,key)
// and must hold the pool lock.
func PostPoolTransactionInCommand(
	ctx context.Context,
	tx *database.ModuleTx,
	scope, key, poolID, kind string,
	input TransactionInput,
) (Transaction, error) {
	if err := requireLedgerTx(tx); err != nil {
		return Transaction{}, err
	}
	if !validAttributionKinds[kind] {
		return Transaction{}, fmt.Errorf("%w: unknown attribution kind %q", ErrInvalidInput, kind)
	}
	if err := validateTransactionInput(input); err != nil {
		return Transaction{}, err
	}
	poolLedger, err := LockPoolLedger(ctx, tx, poolID)
	if err != nil {
		return Transaction{}, err
	}
	if input.Currency != poolLedger.Currency || input.Scale != poolLedger.Scale {
		return Transaction{}, fmt.Errorf(
			"%w: transaction %s/%d does not match pool %s/%d",
			ErrInvalidInput, input.Currency, input.Scale, poolLedger.Currency, poolLedger.Scale,
		)
	}
	posted, err := postClaimedTransaction(ctx, tx, scope, key, input)
	if err != nil {
		return Transaction{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO transaction_attributions (transaction_id, pool_id, period, kind)
		VALUES ($1::uuid, $2::uuid, $3, $4)`,
		posted.ID, poolID, poolLedger.OpenPeriod, kind); err != nil {
		return Transaction{}, fmt.Errorf("ledger: attribute pool transaction: %w", err)
	}
	return posted, nil
}

// InitializePoolBaseline records a one-time admin opening-balance journal for a
// legacy or not-yet-used pool, writes the audit row, and opens the supplied
// cutover period.
func InitializePoolBaseline(ctx context.Context, tx *database.Tx, input InitializePoolBaselineInput) (Transaction, error) {
	if tx == nil {
		return Transaction{}, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	ledgerTx, err := tx.Scoped(database.Ledger)
	if err != nil {
		return Transaction{}, err
	}
	key := strings.TrimSpace(input.IdempotencyKey)
	if key == "" {
		return Transaction{}, fmt.Errorf("%w: idempotency_key is required", ErrInvalidInput)
	}
	poolID := strings.TrimSpace(input.PoolID)
	if err := validatePoolID(poolID); err != nil {
		return Transaction{}, err
	}
	currency := strings.TrimSpace(input.Currency)
	scale := input.Scale
	if err := (Money{Currency: currency, Scale: scale}).Validate(); err != nil {
		return Transaction{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	if input.OpeningPeriod <= 0 {
		return Transaction{}, fmt.Errorf("%w: opening_period must be positive", ErrInvalidInput)
	}
	if !input.ConfirmOpeningTrialBalance {
		return Transaction{}, fmt.Errorf("%w: confirm_opening_trial_balance must be true", ErrInvalidInput)
	}
	openPeriod := input.OpeningPeriod
	policyVersion := strings.TrimSpace(input.PolicyVersion)
	reasonCode := strings.TrimSpace(input.ReasonCode)
	if reasonCode == "" {
		reasonCode = ReasonCodeOpeningBalance
	}
	actorRef := strings.TrimSpace(input.ActorRef)
	if actorRef == "" {
		return Transaction{}, fmt.Errorf("%w: actor_ref is required", ErrInvalidInput)
	}
	if len(input.Entries) < 2 {
		return Transaction{}, fmt.Errorf("%w: baseline needs at least two entries", ErrInvalidInput)
	}
	postings := make([]PostingInput, 0, len(input.Entries))
	seen := make(map[string]bool, len(input.Entries))
	codes := make([]string, 0, len(input.Entries))
	for i, entry := range input.Entries {
		code := strings.TrimSpace(entry.AccountCode)
		if code == "" {
			return Transaction{}, fmt.Errorf("%w: baseline entry %d account_code is required", ErrInvalidInput, i+1)
		}
		if seen[code] {
			return Transaction{}, fmt.Errorf("%w: duplicate baseline account %q", ErrInvalidInput, code)
		}
		seen[code] = true
		codes = append(codes, code)
		postings = append(postings, PostingInput{
			AccountCode: code, Debit: entry.Debit, Credit: entry.Credit,
		})
	}
	if err := validateBaselineAccounts(ctx, ledgerTx, codes); err != nil {
		return Transaction{}, err
	}
	transactionInput := TransactionInput{
		Description:   "Opening balance baseline for pool " + poolID,
		Currency:      currency,
		Scale:         scale,
		PolicyVersion: policyVersion,
		ReasonCode:    reasonCode,
		OccurredAt:    input.OccurredAt,
		Postings:      postings,
	}
	if err := validateTransactionInput(transactionInput); err != nil {
		return Transaction{}, err
	}
	hashOccurredAt := input.OccurredAt
	if hashOccurredAt != nil {
		utc := hashOccurredAt.UTC()
		hashOccurredAt = &utc
	}
	hashInput := struct {
		PoolID                     string              `json:"pool_id"`
		Currency                   string              `json:"currency"`
		Scale                      int32               `json:"scale"`
		OpeningPeriod              int32               `json:"opening_period"`
		ConfirmOpeningTrialBalance bool                `json:"confirm_opening_trial_balance"`
		PolicyVersion              string              `json:"policy_version,omitempty"`
		ReasonCode                 string              `json:"reason_code"`
		OccurredAt                 *time.Time          `json:"occurred_at,omitempty"`
		Entries                    []PoolBaselineEntry `json:"entries"`
	}{
		PoolID:                     poolID,
		Currency:                   currency,
		Scale:                      scale,
		OpeningPeriod:              openPeriod,
		ConfirmOpeningTrialBalance: input.ConfirmOpeningTrialBalance,
		PolicyVersion:              policyVersion,
		ReasonCode:                 reasonCode,
		OccurredAt:                 hashOccurredAt,
		Entries:                    input.Entries,
	}
	raw, err := json.Marshal(hashInput)
	if err != nil {
		return Transaction{}, fmt.Errorf("ledger: hash baseline: %w", err)
	}
	sum := sha256.Sum256(raw)
	claim, err := ClaimIdempotency(ctx, ledgerTx, ScopeInitializePoolBaseline, key, sum[:])
	if err != nil {
		return Transaction{}, err
	}
	if claim.Replay != nil {
		var stored Transaction
		if err := json.Unmarshal(claim.Replay.Body, &stored); err != nil {
			return Transaction{}, fmt.Errorf("ledger: decode idempotent baseline: %w", err)
		}
		return stored, nil
	}

	if err := lockBaselinePool(ctx, tx, poolID, currency, scale); err != nil {
		return Transaction{}, err
	}

	var (
		existingBaseline sql.NullString
		existingPeriod   int32
		existingCurrency string
		existingScale    int32
	)
	err = ledgerTx.QueryRow(ctx, `
		SELECT baseline_transaction_id::text, open_period, currency, amount_scale
		FROM pool_ledgers
		WHERE pool_id = $1::uuid
		FOR UPDATE`, poolID).Scan(&existingBaseline, &existingPeriod, &existingCurrency, &existingScale)
	switch {
	case err == nil:
		if existingBaseline.Valid {
			return Transaction{}, fmt.Errorf("%w: %s already has a baseline", ErrPoolLedgerAlreadyInitialized, poolID)
		}
		if existingCurrency != currency || existingScale != scale {
			return Transaction{}, fmt.Errorf("%w: baseline %s/%d does not match pool ledger %s/%d",
				ErrInvalidInput, currency, scale, existingCurrency, existingScale)
		}
		if existingPeriod != openPeriod {
			return Transaction{}, fmt.Errorf(
				"%w: opening_period %d must equal existing pool ledger open_period %d",
				ErrInvalidInput, openPeriod, existingPeriod,
			)
		}
		var attributed int
		if err := ledgerTx.QueryRow(ctx, `
			SELECT count(*) FROM transaction_attributions WHERE pool_id = $1::uuid`, poolID).Scan(&attributed); err != nil {
			return Transaction{}, fmt.Errorf("ledger: count pool attributions: %w", err)
		}
		if attributed > 0 {
			return Transaction{}, fmt.Errorf("%w: %s already has ledger activity", ErrPoolLedgerAlreadyInitialized, poolID)
		}
	case errors.Is(err, pgx.ErrNoRows):
		// Legacy pool: create the state row together with its baseline.
	default:
		return Transaction{}, fmt.Errorf("ledger: load pool ledger: %w", err)
	}
	if err := validateBaselinePersistedState(ctx, tx, poolID, currency, scale, input.Entries); err != nil {
		return Transaction{}, err
	}
	if err := validateBaselineHistoricalAllocations(ctx, tx, poolID, openPeriod); err != nil {
		return Transaction{}, err
	}

	posted, err := postClaimedTransaction(ctx, ledgerTx, ScopeInitializePoolBaseline, key, transactionInput)
	if err != nil {
		return Transaction{}, err
	}
	if _, err := ledgerTx.Exec(ctx, `
		INSERT INTO transaction_attributions (transaction_id, pool_id, period, kind)
		VALUES ($1::uuid, $2::uuid, $3, $4)`, posted.ID, poolID, openPeriod, KindBaseline); err != nil {
		return Transaction{}, fmt.Errorf("ledger: attribute baseline: %w", err)
	}
	if existingBaseline.Valid || existingCurrency != "" {
		if _, err := ledgerTx.Exec(ctx, `
			UPDATE pool_ledgers
			SET baseline_transaction_id = $2::uuid, updated_at = now()
			WHERE pool_id = $1::uuid`, poolID, posted.ID); err != nil {
			return Transaction{}, fmt.Errorf("ledger: set baseline transaction: %w", err)
		}
	} else {
		if _, err := ledgerTx.Exec(ctx, `
			INSERT INTO pool_ledgers (
				pool_id, currency, amount_scale, open_period, baseline_transaction_id
			)
			VALUES ($1::uuid, $2, $3, $4, $5::uuid)`,
			poolID, currency, scale, openPeriod, posted.ID); err != nil {
			return Transaction{}, fmt.Errorf("ledger: insert pool ledger baseline: %w", err)
		}
	}

	body, err := json.Marshal(posted)
	if err != nil {
		return Transaction{}, fmt.Errorf("ledger: encode baseline response: %w", err)
	}
	if err := CompleteIdempotency(ctx, ledgerTx, ScopeInitializePoolBaseline, key, idempotencyStatusCreated, body); err != nil {
		return Transaction{}, err
	}
	metadata, err := json.Marshal(struct {
		TransactionID              string              `json:"transaction_id"`
		OpeningPeriod              int32               `json:"opening_period"`
		ConfirmOpeningTrialBalance bool                `json:"confirm_opening_trial_balance"`
		ActorRef                   string              `json:"actor_ref"`
		Entries                    []PoolBaselineEntry `json:"entries"`
	}{
		TransactionID:              posted.ID,
		OpeningPeriod:              openPeriod,
		ConfirmOpeningTrialBalance: input.ConfirmOpeningTrialBalance,
		ActorRef:                   actorRef,
		Entries:                    input.Entries,
	})
	if err != nil {
		return Transaction{}, fmt.Errorf("ledger: encode baseline audit metadata: %w", err)
	}
	runtimeTx, err := tx.Scoped(database.Runtime)
	if err != nil {
		return Transaction{}, err
	}
	if _, err := runtimeTx.Exec(ctx, `
		INSERT INTO audit_logs (
			actor_ref, action, entity_type, entity_id,
			policy_version, reason_code, metadata
		)
		VALUES ($1, 'POOL_LEDGER_BASELINE_INITIALIZED', 'pool', $2::uuid, NULLIF($3, ''), $4, $5::jsonb)`,
		actorRef, poolID, policyVersion, reasonCode, metadata); err != nil {
		return Transaction{}, fmt.Errorf("ledger: audit baseline: %w", err)
	}
	return posted, nil
}

// PoolPeriodSummary derives one pool period's pre-close cash components from
// attributed ledger entries and rejects untagged system-account postings made
// after the pool ledger was created.
func PoolPeriodSummary(ctx context.Context, tx *database.ModuleTx, poolID string, period int32) (PoolPeriodCashSummary, error) {
	if err := requireLedgerTx(tx); err != nil {
		return PoolPeriodCashSummary{}, err
	}
	if err := validatePoolID(poolID); err != nil {
		return PoolPeriodCashSummary{}, err
	}
	if period <= 0 {
		return PoolPeriodCashSummary{}, fmt.Errorf("%w: period must be positive", ErrInvalidInput)
	}
	var (
		currency  string
		scale     int32
		createdAt time.Time
	)
	if err := tx.QueryRow(ctx, `
		SELECT currency, amount_scale, created_at
		FROM pool_ledgers
		WHERE pool_id = $1::uuid`, poolID).Scan(&currency, &scale, &createdAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PoolPeriodCashSummary{}, fmt.Errorf("%w: %s", ErrPoolLedgerNotInitialized, poolID)
		}
		return PoolPeriodCashSummary{}, fmt.Errorf("ledger: load pool ledger: %w", err)
	}
	var unclassified int
	if err := tx.QueryRow(ctx, `
		SELECT count(*)
		FROM transactions t
		JOIN entries e ON e.transaction_id = t.id
		JOIN accounts a ON a.id = e.account_id
		WHERE a.is_system
		  AND t.currency = $1
		  AND t.amount_scale = $2
		  AND t.created_at >= $3
		  AND NOT EXISTS (
			SELECT 1 FROM transaction_attributions ta WHERE ta.transaction_id = t.id
		  )`, currency, scale, createdAt).Scan(&unclassified); err != nil {
		return PoolPeriodCashSummary{}, fmt.Errorf("ledger: check unclassified system postings: %w", err)
	}
	if unclassified > 0 {
		return PoolPeriodCashSummary{}, fmt.Errorf("%w: %d system-account posting(s) have no pool attribution",
			ErrUnclassifiedSystemPosting, unclassified)
	}

	var opening int64
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(e.debit - e.credit), 0)::bigint
		FROM entries e
		JOIN transactions t ON t.id = e.transaction_id
		JOIN accounts a ON a.id = e.account_id
		JOIN transaction_attributions ta ON ta.transaction_id = t.id
		WHERE ta.pool_id = $1::uuid
		  AND a.code = 'pool_cash'
		  AND (ta.period < $2 OR (ta.period = $2 AND ta.kind = 'BASELINE'))`,
		poolID, period).Scan(&opening); err != nil {
		return PoolPeriodCashSummary{}, fmt.Errorf("ledger: derive opening cash: %w", err)
	}

	var cashIn, exitCashOut, exitWithheld, bridgeDrawn, bridgeRepaid, bridgeFees int64
	if err := tx.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN ta.kind = 'QUOTA_PAYMENT' AND a.code = 'pool_cash' THEN e.debit - e.credit ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN ta.kind = 'EARLY_EXIT' AND a.code = 'pool_cash' THEN e.credit - e.debit ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN ta.kind = 'EARLY_EXIT' AND a.code = 'reserve_buffer' THEN e.debit - e.credit ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN ta.kind = 'BRIDGE_DRAW' AND a.code = 'pool_cash' THEN e.debit - e.credit ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN ta.kind = 'BRIDGE_REPAYMENT' AND a.code = 'bridge_payable' THEN e.debit - e.credit ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN ta.kind = 'BRIDGE_FEE' AND a.code = 'bridge_fee_expense' THEN e.debit - e.credit ELSE 0 END), 0)::bigint
		FROM entries e
		JOIN transactions t ON t.id = e.transaction_id
		JOIN accounts a ON a.id = e.account_id
		JOIN transaction_attributions ta ON ta.transaction_id = t.id
		WHERE ta.pool_id = $1::uuid
		  AND ta.period = $2
		  AND a.is_system`, poolID, period).Scan(
		&cashIn, &exitCashOut, &exitWithheld, &bridgeDrawn, &bridgeRepaid, &bridgeFees,
	); err != nil {
		return PoolPeriodCashSummary{}, fmt.Errorf("ledger: derive period cash components: %w", err)
	}
	return PoolPeriodCashSummary{
		OpeningCash:           opening,
		CashIn:                cashIn,
		ExitsPaid:             exitCashOut - exitWithheld,
		ExitWithheldToReserve: exitWithheld,
		BridgeDrawn:           bridgeDrawn,
		BridgeRepaid:          bridgeRepaid,
		BridgeFeesPaid:        bridgeFees,
	}, nil
}

// PoolLedgerBalances returns attributed ledger account balances for a pool.
func PoolLedgerBalances(ctx context.Context, tx *database.ModuleTx, poolID string) (PoolAccountBalances, error) {
	if err := requireLedgerTx(tx); err != nil {
		return PoolAccountBalances{}, err
	}
	if err := validatePoolID(poolID); err != nil {
		return PoolAccountBalances{}, err
	}
	var balances PoolAccountBalances
	err := tx.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN a.code = 'pool_cash' THEN e.debit - e.credit ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN a.code = 'reserve_buffer' THEN e.debit - e.credit ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN a.code = 'bridge_payable' THEN e.credit - e.debit ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN a.code = 'participant_savings' THEN e.credit - e.debit ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN a.code = 'pool_retained_surplus' THEN e.credit - e.debit ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN a.code = 'opening_balance_equity' THEN e.credit - e.debit ELSE 0 END), 0)::bigint
		FROM entries e
		JOIN accounts a ON a.id = e.account_id
		JOIN transaction_attributions ta ON ta.transaction_id = e.transaction_id
		WHERE ta.pool_id = $1::uuid`, poolID).Scan(
		&balances.PoolCash, &balances.ReserveBuffer, &balances.BridgePayable,
		&balances.ParticipantSavings, &balances.PoolRetainedSurplus, &balances.OpeningBalanceEquity,
	)
	if err != nil {
		return PoolAccountBalances{}, fmt.Errorf("ledger: load pool ledger balances: %w", err)
	}
	return balances, nil
}

func lockBaselinePool(ctx context.Context, tx *database.Tx, poolID, currency string, scale int32) error {
	poolTx, err := tx.Scoped(database.Pool)
	if err != nil {
		return err
	}
	var poolCurrency string
	var poolScale int32
	err = poolTx.QueryRow(ctx, `
		SELECT currency, amount_scale
		FROM pools
		WHERE id = $1::uuid
		FOR UPDATE`, poolID).Scan(&poolCurrency, &poolScale)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: pool %s not found", ErrInvalidInput, poolID)
		}
		return fmt.Errorf("ledger: lock pool for baseline: %w", err)
	}
	if poolCurrency != currency || poolScale != scale {
		return fmt.Errorf(
			"%w: pool unit %s/%d does not match baseline %s/%d",
			ErrInvalidInput, poolCurrency, poolScale, currency, scale,
		)
	}
	return nil
}

func validateBaselinePersistedState(
	ctx context.Context,
	tx *database.Tx,
	poolID, currency string,
	scale int32,
	entries []PoolBaselineEntry,
) error {
	liquidityTx, err := tx.Scoped(database.Liquidity)
	if err != nil {
		return err
	}
	var (
		reserveAvailable int64
		reserveCurrency  = currency
		reserveScale     = scale
	)
	err = liquidityTx.QueryRow(ctx, `
		SELECT available_amount::bigint, currency, amount_scale
		FROM reserves
		WHERE pool_id = $1::uuid
		FOR UPDATE`, poolID).Scan(&reserveAvailable, &reserveCurrency, &reserveScale)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("ledger: read persisted reserve for baseline: %w", err)
	}
	if reserveCurrency != currency || reserveScale != scale {
		return fmt.Errorf(
			"%w: reserve unit %s/%d does not match baseline %s/%d",
			ErrBaselineMismatch, reserveCurrency, reserveScale, currency, scale,
		)
	}
	var bridgeOutstanding int64
	rows, err := liquidityTx.Query(ctx, `
		SELECT outstanding_amount::bigint, currency, amount_scale
		FROM bridge_tranches
		WHERE pool_id = $1::uuid
		  AND state IN ('DRAWN', 'PARTIALLY_REPAID', 'OVERDUE_ESCALATED')
		FOR UPDATE`, poolID)
	if err != nil {
		return fmt.Errorf("ledger: read persisted bridge outstanding for baseline: %w", err)
	}
	for rows.Next() {
		var amount int64
		var trancheCurrency string
		var trancheScale int32
		if err := rows.Scan(&amount, &trancheCurrency, &trancheScale); err != nil {
			rows.Close()
			return fmt.Errorf("ledger: scan persisted bridge outstanding for baseline: %w", err)
		}
		if trancheCurrency != currency || trancheScale != scale {
			rows.Close()
			return fmt.Errorf(
				"%w: bridge tranche unit %s/%d does not match baseline %s/%d",
				ErrBaselineMismatch, trancheCurrency, trancheScale, currency, scale,
			)
		}
		bridgeOutstanding += amount
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("ledger: iterate persisted bridge outstanding for baseline: %w", err)
	}
	rows.Close()
	var reserveBalance, bridgeBalance int64
	for _, entry := range entries {
		switch strings.TrimSpace(entry.AccountCode) {
		case "reserve_buffer":
			reserveBalance += entry.Debit - entry.Credit
		case "bridge_payable":
			bridgeBalance += entry.Credit - entry.Debit
		}
	}
	if reserveBalance != reserveAvailable || bridgeBalance != bridgeOutstanding {
		return fmt.Errorf(
			"%w: reserve_buffer %d want %d, bridge_payable %d want %d",
			ErrBaselineMismatch, reserveBalance, reserveAvailable, bridgeBalance, bridgeOutstanding,
		)
	}
	return nil
}

func validateBaselineHistoricalAllocations(ctx context.Context, tx *database.Tx, poolID string, openingPeriod int32) error {
	poolTx, err := tx.Scoped(database.Pool)
	if err != nil {
		return err
	}
	var (
		allocationID string
		period       int32
		state        string
	)
	err = poolTx.QueryRow(ctx, `
		SELECT id::text, period, state
		FROM allocations
		WHERE pool_id = $1::uuid
		  AND period < $2
		  AND state NOT IN ('SETTLED', 'COMPENSATED', 'SLIPPED_RESCHEDULED')
		ORDER BY period, id
		LIMIT 1`, poolID, openingPeriod).Scan(&allocationID, &period, &state)
	if err == nil {
		return fmt.Errorf(
			"%w: allocation %s period %d state %s is nonterminal; manual reconciliation is required",
			ErrBaselineUnresolvedAllocation, allocationID, period, state,
		)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("ledger: check historical allocations for baseline: %w", err)
	}
	return nil
}

func validateBaselineAccounts(ctx context.Context, tx *database.ModuleTx, codes []string) error {
	rows, err := tx.Query(ctx, `
		SELECT code, account_type, is_system
		FROM accounts
		WHERE code = ANY($1)`, codes)
	if err != nil {
		return fmt.Errorf("ledger: validate baseline accounts: %w", err)
	}
	defer rows.Close()
	found := make(map[string]string, len(codes))
	for rows.Next() {
		var code, accountType string
		var isSystem bool
		if err := rows.Scan(&code, &accountType, &isSystem); err != nil {
			return fmt.Errorf("ledger: scan baseline account: %w", err)
		}
		found[code] = accountType
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("ledger: iterate baseline accounts: %w", err)
	}
	for _, code := range codes {
		accountType, ok := found[code]
		if !ok {
			return fmt.Errorf("%w: %q", ErrAccountNotFound, code)
		}
		switch accountType {
		case "asset", "liability", "equity":
		default:
			return fmt.Errorf("%w: baseline account %q is %s, want a balance-sheet account",
				ErrInvalidInput, code, accountType)
		}
	}
	return nil
}

func validatePoolID(poolID string) error {
	if !uuidPattern.MatchString(strings.TrimSpace(poolID)) {
		return fmt.Errorf("%w: pool_id must be a UUID", ErrInvalidInput)
	}
	return nil
}

func validateGenericPostings(ctx context.Context, tx *database.ModuleTx, postings []PostingInput) error {
	for _, posting := range postings {
		var isSystem bool
		err := tx.QueryRow(ctx, `
			SELECT is_system FROM accounts WHERE code = $1`, posting.AccountCode).Scan(&isSystem)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w: %q", ErrAccountNotFound, posting.AccountCode)
			}
			return fmt.Errorf("ledger: resolve account %q: %w", posting.AccountCode, err)
		}
		if isSystem {
			return fmt.Errorf("%w: %s", ErrSystemAccountRequiresDomainContext, posting.AccountCode)
		}
	}
	return nil
}
