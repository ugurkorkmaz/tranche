package api

import (
	"context"
	"fmt"
	"strings"

	ledgerv1 "github.com/ugurkorkmaz/tranche/internal/contracts/ledger/v1"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

// LedgerHandler implements the generated LedgerService server.
type LedgerHandler struct {
	ledgerv1.UnimplementedLedgerServiceServer
}

var _ ledgerv1.LedgerServiceServer = (*LedgerHandler)(nil)

func (h *LedgerHandler) PostTransaction(ctx context.Context, req *ledgerv1.PostTransactionRequest) (*ledgerv1.PostTransactionResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	ledgerTx, err := tx.Scoped(database.Ledger)
	if err != nil {
		return nil, err
	}
	currency, scale, err := requireCurrency("currency", req.Currency)
	if err != nil {
		return nil, err
	}
	if err := (ledger.Money{Currency: currency, Scale: scale}).Validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	if strings.TrimSpace(req.Description) == "" {
		return nil, fmt.Errorf("%w: description is required", ErrInvalidInput)
	}
	if reasonCodeFromProto(req.ReasonCode) == "" {
		return nil, fmt.Errorf("%w: reason_code is required", ErrInvalidInput)
	}
	if len(req.Postings) < 2 {
		return nil, fmt.Errorf("%w: at least two postings are required", ErrInvalidInput)
	}
	postings := make([]ledger.PostingInput, 0, len(req.Postings))
	for i, posting := range req.Postings {
		if posting == nil {
			return nil, fmt.Errorf("%w: posting %d is required", ErrInvalidInput, i+1)
		}
		if strings.TrimSpace(posting.AccountCode) == "" || posting.Debit < 0 || posting.Credit < 0 ||
			(posting.Debit > 0) == (posting.Credit > 0) {
			return nil, fmt.Errorf("%w: posting %d is invalid", ErrInvalidInput, i+1)
		}
		postings = append(postings, ledger.PostingInput{
			AccountCode: posting.AccountCode,
			Debit:       posting.Debit,
			Credit:      posting.Credit,
		})
	}
	result, err := ledger.PostTransaction(ctx, ledgerTx, ledger.PostTransactionInput{
		IdempotencyKey: req.IdempotencyKey,
		TransactionInput: ledger.TransactionInput{
			Reference:     req.Reference,
			Description:   req.Description,
			Currency:      currency,
			Scale:         scale,
			PolicyVersion: req.PolicyVersion,
			ReasonCode:    reasonCodeFromProto(req.ReasonCode),
			Postings:      postings,
		},
	})
	if err != nil {
		return nil, err
	}
	return &ledgerv1.PostTransactionResponse{
		Transaction: toProtoLedgerTransaction(result.Transaction),
	}, nil
}

func (h *LedgerHandler) GetTransaction(ctx context.Context, req *ledgerv1.GetTransactionRequest) (*ledgerv1.GetTransactionResponse, error) {
	if strings.TrimSpace(req.TransactionId) == "" {
		return nil, fmt.Errorf("%w: transaction_id is required", ErrInvalidInput)
	}
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	ledgerTx, err := tx.Scoped(database.Ledger)
	if err != nil {
		return nil, err
	}
	item, err := ledger.GetTransaction(ctx, ledgerTx, req.TransactionId)
	if err != nil {
		return nil, err
	}
	return &ledgerv1.GetTransactionResponse{
		Transaction: toProtoLedgerTransaction(item),
	}, nil
}

func (h *LedgerHandler) ListAccounts(ctx context.Context, _ *ledgerv1.ListAccountsRequest) (*ledgerv1.ListAccountsResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	ledgerTx, err := tx.Scoped(database.Ledger)
	if err != nil {
		return nil, err
	}
	accounts, err := ledger.ListAccounts(ctx, ledgerTx)
	if err != nil {
		return nil, err
	}
	response := &ledgerv1.ListAccountsResponse{
		Accounts: make([]*ledgerv1.Account, 0, len(accounts)),
	}
	for _, account := range accounts {
		response.Accounts = append(response.Accounts, toProtoAccount(account))
	}
	return response, nil
}

func (h *LedgerHandler) InitializePoolBaseline(ctx context.Context, req *ledgerv1.InitializePoolBaselineRequest) (*ledgerv1.InitializePoolBaselineResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	parentPool, err := pool.GetPool(ctx, tx, req.PoolId)
	if err != nil {
		return nil, err
	}
	entries := make([]ledger.PoolBaselineEntry, 0, len(req.Entries))
	for i, entry := range req.Entries {
		if entry == nil {
			return nil, fmt.Errorf("%w: entry %d is required", ErrInvalidInput, i+1)
		}
		entries = append(entries, ledger.PoolBaselineEntry{
			AccountCode: entry.AccountCode,
			Debit:       entry.Debit,
			Credit:      entry.Credit,
		})
	}
	actorRef := "api"
	if identity, ok := IdentityFromContext(ctx); ok && strings.TrimSpace(identity.Subject) != "" {
		actorRef = identity.Subject
	}
	transaction, err := ledger.InitializePoolBaseline(ctx, tx, ledger.InitializePoolBaselineInput{
		IdempotencyKey:             req.IdempotencyKey,
		PoolID:                     parentPool.ID,
		Currency:                   parentPool.Currency,
		Scale:                      parentPool.Scale,
		OpeningPeriod:              req.OpeningPeriod,
		ConfirmOpeningTrialBalance: req.ConfirmOpeningTrialBalance,
		PolicyVersion:              req.PolicyVersion,
		OccurredAt:                 timeFromProto(req.OccurredAt),
		Entries:                    entries,
		ActorRef:                   actorRef,
	})
	if err != nil {
		return nil, err
	}
	return &ledgerv1.InitializePoolBaselineResponse{
		Transaction: toProtoLedgerTransaction(transaction),
	}, nil
}

func (h *LedgerHandler) ReverseTransaction(ctx context.Context, req *ledgerv1.ReverseTransactionRequest) (*ledgerv1.ReverseTransactionResponse, error) {
	if strings.TrimSpace(req.TransactionId) == "" {
		return nil, fmt.Errorf("%w: transaction_id is required", ErrInvalidInput)
	}
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	ledgerTx, err := tx.Scoped(database.Ledger)
	if err != nil {
		return nil, err
	}
	result, err := ledger.ReverseTransaction(ctx, ledgerTx, ledger.ReverseTransactionInput{
		IdempotencyKey: req.IdempotencyKey,
		TransactionID:  req.TransactionId,
		Reference:      req.Reference,
		Description:    req.Description,
		PolicyVersion:  req.PolicyVersion,
		ReasonCode:     reasonCodeFromProto(req.ReasonCode),
		OccurredAt:     timeFromProto(req.OccurredAt),
	})
	if err != nil {
		return nil, err
	}
	return &ledgerv1.ReverseTransactionResponse{Transaction: toProtoLedgerTransaction(result.Transaction)}, nil
}
