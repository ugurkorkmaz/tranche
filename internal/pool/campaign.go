package pool

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

const (
	// CampaignStatusDraft means the campaign can still be edited.
	CampaignStatusDraft = "DRAFT"
	// CampaignStatusActive means the campaign is available for selection.
	CampaignStatusActive = "ACTIVE"
	// CampaignStatusArchived means the campaign is kept for history only.
	CampaignStatusArchived = "ARCHIVED"

	// DefaultProductType is used when a caller omits product_type.
	DefaultProductType = "SAVINGS_POOL"

	// ScopeCreateCampaign is the idempotency scope for CreateCampaign.
	ScopeCreateCampaign = "pool.create_campaign"
	// ScopeUpdateCampaign is the idempotency scope for UpdateCampaign.
	ScopeUpdateCampaign = "pool.update_campaign"
	// ScopeActivateCampaign is the idempotency scope for ActivateCampaign.
	ScopeActivateCampaign = "pool.activate_campaign"
	// ScopeArchiveCampaign is the idempotency scope for ArchiveCampaign.
	ScopeArchiveCampaign = "pool.archive_campaign"
)

var (
	// ErrCampaignNotFound means the campaign id does not exist.
	ErrCampaignNotFound = errors.New("pool: campaign not found")
	// ErrCampaignExists means the campaign code is already in use.
	ErrCampaignExists = errors.New("pool: campaign code already exists")
	// ErrInvalidCampaign means a campaign field or update is invalid.
	ErrInvalidCampaign = errors.New("pool: invalid campaign")
)

const campaignColumns = `
	id::text, code, name, description, product_type, status,
	currency, amount_scale, term_months, installment_amount::bigint,
	target_amount::bigint, target_period, delivery_strategy, split_count,
	early_exit_allowed, transfer_allowed, revision_allowed,
	reserve_target::bigint, bridge_cap::bigint, bridge_fee_bps,
	participation_fee_fixed::bigint, participation_fee_bps,
	policy_version, created_at, updated_at`

// Campaign is one reusable savings campaign/product definition.
type Campaign struct {
	Replayed              bool      `json:"-"`
	ID                    string    `json:"id"`
	Code                  string    `json:"code"`
	Name                  string    `json:"name"`
	Description           string    `json:"description"`
	ProductType           string    `json:"product_type"`
	Status                string    `json:"status"`
	Currency              string    `json:"currency"`
	Scale                 int32     `json:"scale"`
	TermMonths            int32     `json:"term_months"`
	InstallmentAmount     int64     `json:"installment_amount"`
	TargetAmount          int64     `json:"target_amount"`
	TargetPeriod          int32     `json:"target_period"`
	DeliveryStrategy      string    `json:"delivery_strategy"`
	SplitCount            int32     `json:"split_count"`
	EarlyExitAllowed      bool      `json:"early_exit_allowed"`
	TransferAllowed       bool      `json:"transfer_allowed"`
	RevisionAllowed       bool      `json:"revision_allowed"`
	ReserveTarget         int64     `json:"reserve_target"`
	BridgeCap             int64     `json:"bridge_cap"`
	BridgeFeeBps          int32     `json:"bridge_fee_bps"`
	ParticipationFeeFixed int64     `json:"participation_fee_fixed"`
	ParticipationFeeBps   int32     `json:"participation_fee_bps"`
	ParticipationFeeTotal int64     `json:"participation_fee_total"`
	PolicyVersion         string    `json:"policy_version"`
	CreatedAt             time.Time `json:"created_at"`
	UpdatedAt             time.Time `json:"updated_at"`
}

// CreateCampaignInput creates a DRAFT campaign.
type CreateCampaignInput struct {
	IdempotencyKey        string
	Code                  string
	Name                  string
	Description           string
	ProductType           string
	Currency              string
	Scale                 int32
	TermMonths            int32
	InstallmentAmount     int64
	TargetAmount          int64
	TargetPeriod          int32
	DeliveryStrategy      string
	SplitCount            int32
	EarlyExitAllowed      bool
	TransferAllowed       bool
	RevisionAllowed       bool
	ReserveTarget         int64
	BridgeCap             int64
	BridgeFeeBps          int32
	ParticipationFeeFixed int64
	ParticipationFeeBps   int32
	PolicyVersion         string
}

// UpdateCampaignInput replaces mutable fields of a DRAFT campaign.
type UpdateCampaignInput struct {
	IdempotencyKey        string
	CampaignID            string
	Code                  string
	Name                  string
	Description           string
	ProductType           string
	Currency              string
	Scale                 int32
	TermMonths            int32
	InstallmentAmount     int64
	TargetAmount          int64
	TargetPeriod          int32
	DeliveryStrategy      string
	SplitCount            int32
	EarlyExitAllowed      bool
	TransferAllowed       bool
	RevisionAllowed       bool
	ReserveTarget         int64
	BridgeCap             int64
	BridgeFeeBps          int32
	ParticipationFeeFixed int64
	ParticipationFeeBps   int32
	PolicyVersion         string
}

// CampaignActionInput activates or archives a campaign.
type CampaignActionInput struct {
	IdempotencyKey string
	CampaignID     string
}

// ListCampaignsInput filters the campaign list. Empty status matches every row.
type ListCampaignsInput struct {
	Status string
}

type campaignFields struct {
	Code                  string
	Name                  string
	Description           string
	ProductType           string
	Currency              string
	Scale                 int32
	TermMonths            int32
	InstallmentAmount     int64
	TargetAmount          int64
	TargetPeriod          int32
	DeliveryStrategy      string
	SplitCount            int32
	EarlyExitAllowed      bool
	TransferAllowed       bool
	RevisionAllowed       bool
	ReserveTarget         int64
	BridgeCap             int64
	BridgeFeeBps          int32
	ParticipationFeeFixed int64
	ParticipationFeeBps   int32
	PolicyVersion         string
}

func normalizeCampaignFields(
	code, name, description, productType, currency string,
	scale, termMonths int32,
	installmentAmount, targetAmount int64,
	targetPeriod int32,
	deliveryStrategy string,
	splitCount int32,
	earlyExitAllowed, transferAllowed, revisionAllowed bool,
	reserveTarget, bridgeCap int64,
	bridgeFeeBps int32,
	participationFeeFixed int64,
	participationFeeBps int32,
	policyVersion string,
) (campaignFields, error) {
	code = strings.TrimSpace(code)
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)
	productType = strings.TrimSpace(productType)
	currency = strings.ToUpper(strings.TrimSpace(currency))
	deliveryStrategy = strings.TrimSpace(deliveryStrategy)
	policyVersion = strings.TrimSpace(policyVersion)
	if productType == "" {
		productType = DefaultProductType
	}
	if code == "" || name == "" {
		return campaignFields{}, fmt.Errorf("%w: code and name are required", ErrInvalidCampaign)
	}
	if err := validateCurrencyScale(currency, scale); err != nil {
		return campaignFields{}, fmt.Errorf("%w: %v", ErrInvalidCampaign, err)
	}
	if termMonths <= 0 || termMonths > 360 {
		return campaignFields{}, fmt.Errorf("%w: term_months must be between 1 and 360", ErrInvalidCampaign)
	}
	if installmentAmount <= 0 || targetAmount <= 0 {
		return campaignFields{}, fmt.Errorf("%w: installment_amount and target_amount must be positive", ErrInvalidCampaign)
	}
	count := int64(termMonths)
	if installmentAmount > math.MaxInt64/count {
		return campaignFields{}, fmt.Errorf("%w: installment total overflows int64", ErrInvalidCampaign)
	}
	if installmentAmount*count != targetAmount {
		return campaignFields{}, fmt.Errorf(
			"%w: installment_amount %d x %d does not equal target_amount %d",
			ErrInvalidCampaign, installmentAmount, termMonths, targetAmount,
		)
	}
	if targetPeriod <= 0 || targetPeriod > termMonths {
		return campaignFields{}, fmt.Errorf("%w: target_period must be between 1 and term_months", ErrInvalidCampaign)
	}
	if !validStrategy[deliveryStrategy] {
		return campaignFields{}, fmt.Errorf("%w: unsupported delivery_strategy %q", ErrInvalidCampaign, deliveryStrategy)
	}
	if splitCount == 0 {
		splitCount = 2
	}
	if splitCount < 1 || splitCount > 24 {
		return campaignFields{}, fmt.Errorf("%w: split_count must be between 1 and 24", ErrInvalidCampaign)
	}
	if int64(splitCount) > targetAmount {
		return campaignFields{}, fmt.Errorf("%w: split_count exceeds target_amount units", ErrInvalidCampaign)
	}
	if reserveTarget < 0 || bridgeCap < 0 {
		return campaignFields{}, fmt.Errorf("%w: reserve_target and bridge_cap must not be negative", ErrInvalidCampaign)
	}
	if bridgeFeeBps < 0 || bridgeFeeBps > 100000 {
		return campaignFields{}, fmt.Errorf("%w: bridge_fee_bps must be between 0 and 100000", ErrInvalidCampaign)
	}
	if _, err := CalculateParticipationFee(targetAmount, participationFeeFixed, participationFeeBps); err != nil {
		return campaignFields{}, fmt.Errorf("%w: %v", ErrInvalidCampaign, err)
	}
	if policyVersion == "" {
		return campaignFields{}, fmt.Errorf("%w: policy_version is required", ErrInvalidCampaign)
	}
	return campaignFields{
		Code:                  code,
		Name:                  name,
		Description:           description,
		ProductType:           productType,
		Currency:              currency,
		Scale:                 scale,
		TermMonths:            termMonths,
		InstallmentAmount:     installmentAmount,
		TargetAmount:          targetAmount,
		TargetPeriod:          targetPeriod,
		DeliveryStrategy:      deliveryStrategy,
		SplitCount:            splitCount,
		EarlyExitAllowed:      earlyExitAllowed,
		TransferAllowed:       transferAllowed,
		RevisionAllowed:       revisionAllowed,
		ReserveTarget:         reserveTarget,
		BridgeCap:             bridgeCap,
		BridgeFeeBps:          bridgeFeeBps,
		ParticipationFeeFixed: participationFeeFixed,
		ParticipationFeeBps:   participationFeeBps,
		PolicyVersion:         policyVersion,
	}, nil
}

func normalizeCreateCampaignInput(input CreateCampaignInput) (string, campaignFields, error) {
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return "", campaignFields{}, err
	}
	fields, err := normalizeCampaignFields(
		input.Code, input.Name, input.Description, input.ProductType, input.Currency,
		input.Scale, input.TermMonths, input.InstallmentAmount, input.TargetAmount,
		input.TargetPeriod, input.DeliveryStrategy, input.SplitCount,
		input.EarlyExitAllowed, input.TransferAllowed, input.RevisionAllowed,
		input.ReserveTarget, input.BridgeCap, input.BridgeFeeBps,
		input.ParticipationFeeFixed, input.ParticipationFeeBps, input.PolicyVersion,
	)
	if err != nil {
		return "", campaignFields{}, err
	}
	return key, fields, nil
}

func normalizeUpdateCampaignInput(input UpdateCampaignInput) (string, string, campaignFields, error) {
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return "", "", campaignFields{}, err
	}
	campaignID := strings.TrimSpace(input.CampaignID)
	if err := validateUUID("campaign_id", campaignID); err != nil {
		return "", "", campaignFields{}, err
	}
	fields, err := normalizeCampaignFields(
		input.Code, input.Name, input.Description, input.ProductType, input.Currency,
		input.Scale, input.TermMonths, input.InstallmentAmount, input.TargetAmount,
		input.TargetPeriod, input.DeliveryStrategy, input.SplitCount,
		input.EarlyExitAllowed, input.TransferAllowed, input.RevisionAllowed,
		input.ReserveTarget, input.BridgeCap, input.BridgeFeeBps,
		input.ParticipationFeeFixed, input.ParticipationFeeBps, input.PolicyVersion,
	)
	if err != nil {
		return "", "", campaignFields{}, err
	}
	return key, campaignID, fields, nil
}

func scanCampaign(row rowScanner) (Campaign, error) {
	var item Campaign
	err := row.Scan(
		&item.ID,
		&item.Code,
		&item.Name,
		&item.Description,
		&item.ProductType,
		&item.Status,
		&item.Currency,
		&item.Scale,
		&item.TermMonths,
		&item.InstallmentAmount,
		&item.TargetAmount,
		&item.TargetPeriod,
		&item.DeliveryStrategy,
		&item.SplitCount,
		&item.EarlyExitAllowed,
		&item.TransferAllowed,
		&item.RevisionAllowed,
		&item.ReserveTarget,
		&item.BridgeCap,
		&item.BridgeFeeBps,
		&item.ParticipationFeeFixed,
		&item.ParticipationFeeBps,
		&item.PolicyVersion,
		&item.CreatedAt,
		&item.UpdatedAt,
	)
	if err != nil {
		return Campaign{}, err
	}
	total, err := CalculateParticipationFee(
		item.TargetAmount, item.ParticipationFeeFixed, item.ParticipationFeeBps,
	)
	if err != nil {
		return Campaign{}, err
	}
	item.ParticipationFeeTotal = total
	return item, nil
}

func loadCampaign(ctx context.Context, poolTx *database.ModuleTx, campaignID string, lock bool) (Campaign, error) {
	query := `SELECT ` + campaignColumns + ` FROM campaigns WHERE id = $1::uuid`
	if lock {
		query += ` FOR UPDATE`
	}
	item, err := scanCampaign(poolTx.QueryRow(ctx, query, campaignID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Campaign{}, fmt.Errorf("%w: %s", ErrCampaignNotFound, campaignID)
		}
		return Campaign{}, fmt.Errorf("pool: load campaign: %w", err)
	}
	return item, nil
}

// CreateCampaign stores a DRAFT campaign using caller-owned idempotency.
func CreateCampaign(ctx context.Context, tx *database.Tx, input CreateCampaignInput) (Campaign, error) {
	ledgerTx, poolTx, err := poolScopes(tx)
	if err != nil {
		return Campaign{}, err
	}
	key, fields, err := normalizeCreateCampaignInput(input)
	if err != nil {
		return Campaign{}, err
	}
	claim, err := claimCommand(ctx, ledgerTx, ScopeCreateCampaign, key, struct {
		CampaignID string `json:"campaign_id,omitempty"`
		campaignFields
	}{campaignFields: fields})
	if err != nil {
		return Campaign{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[Campaign](claim)
		if err != nil {
			return Campaign{}, err
		}
		result.Replayed = true
		return result, nil
	}
	item, err := scanCampaign(poolTx.QueryRow(ctx, `
		INSERT INTO campaigns (
			code, name, description, product_type, status,
			currency, amount_scale, term_months, installment_amount,
			target_amount, target_period, delivery_strategy, split_count,
			early_exit_allowed, transfer_allowed, revision_allowed,
			reserve_target, bridge_cap, bridge_fee_bps,
			participation_fee_fixed, participation_fee_bps, policy_version
		)
		VALUES (
			$1, $2, $3, $4, 'DRAFT',
			$5, $6, $7, $8,
			$9, $10, $11, $12,
			$13, $14, $15,
			$16, $17, $18, $19, $20, $21
		)
		RETURNING `+campaignColumns,
		fields.Code, fields.Name, fields.Description, fields.ProductType,
		fields.Currency, fields.Scale, fields.TermMonths, fields.InstallmentAmount,
		fields.TargetAmount, fields.TargetPeriod, fields.DeliveryStrategy, fields.SplitCount,
		fields.EarlyExitAllowed, fields.TransferAllowed, fields.RevisionAllowed,
		fields.ReserveTarget, fields.BridgeCap, fields.BridgeFeeBps,
		fields.ParticipationFeeFixed, fields.ParticipationFeeBps, fields.PolicyVersion,
	))
	if err != nil {
		if isUniqueViolation(err) {
			return Campaign{}, fmt.Errorf("%w: %s", ErrCampaignExists, fields.Code)
		}
		return Campaign{}, fmt.Errorf("pool: insert campaign: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeCreateCampaign, key, statusCreated, item); err != nil {
		return Campaign{}, err
	}
	return item, nil
}

// UpdateCampaign replaces fields on a DRAFT campaign.
func UpdateCampaign(ctx context.Context, tx *database.Tx, input UpdateCampaignInput) (Campaign, error) {
	ledgerTx, poolTx, err := poolScopes(tx)
	if err != nil {
		return Campaign{}, err
	}
	key, campaignID, fields, err := normalizeUpdateCampaignInput(input)
	if err != nil {
		return Campaign{}, err
	}
	claim, err := claimCommand(ctx, ledgerTx, ScopeUpdateCampaign, key, struct {
		CampaignID string `json:"campaign_id"`
		campaignFields
	}{CampaignID: campaignID, campaignFields: fields})
	if err != nil {
		return Campaign{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[Campaign](claim)
		if err != nil {
			return Campaign{}, err
		}
		result.Replayed = true
		return result, nil
	}
	current, err := loadCampaign(ctx, poolTx, campaignID, true)
	if err != nil {
		return Campaign{}, err
	}
	if current.Status != CampaignStatusDraft {
		return Campaign{}, fmt.Errorf(
			"%w: campaign %s is %s and only DRAFT campaigns can be updated",
			ErrInvalidTransition, current.ID, current.Status,
		)
	}
	updated, err := scanCampaign(poolTx.QueryRow(ctx, `
		UPDATE campaigns
		SET code = $2, name = $3, description = $4, product_type = $5,
		    currency = $6, amount_scale = $7, term_months = $8,
		    installment_amount = $9, target_amount = $10, target_period = $11,
		    delivery_strategy = $12, split_count = $13,
		    early_exit_allowed = $14, transfer_allowed = $15, revision_allowed = $16,
		    reserve_target = $17, bridge_cap = $18, bridge_fee_bps = $19,
		    participation_fee_fixed = $20, participation_fee_bps = $21,
		    policy_version = $22, updated_at = now()
		WHERE id = $1::uuid
		RETURNING `+campaignColumns,
		campaignID,
		fields.Code, fields.Name, fields.Description, fields.ProductType,
		fields.Currency, fields.Scale, fields.TermMonths, fields.InstallmentAmount,
		fields.TargetAmount, fields.TargetPeriod, fields.DeliveryStrategy, fields.SplitCount,
		fields.EarlyExitAllowed, fields.TransferAllowed, fields.RevisionAllowed,
		fields.ReserveTarget, fields.BridgeCap, fields.BridgeFeeBps,
		fields.ParticipationFeeFixed, fields.ParticipationFeeBps, fields.PolicyVersion,
	))
	if err != nil {
		if isUniqueViolation(err) {
			return Campaign{}, fmt.Errorf("%w: %s", ErrCampaignExists, fields.Code)
		}
		return Campaign{}, fmt.Errorf("pool: update campaign: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeUpdateCampaign, key, statusOK, updated); err != nil {
		return Campaign{}, err
	}
	return updated, nil
}

// ActivateCampaign moves a DRAFT campaign to ACTIVE.
func ActivateCampaign(ctx context.Context, tx *database.Tx, input CampaignActionInput) (Campaign, error) {
	ledgerTx, poolTx, err := poolScopes(tx)
	if err != nil {
		return Campaign{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return Campaign{}, err
	}
	campaignID := strings.TrimSpace(input.CampaignID)
	if err := validateUUID("campaign_id", campaignID); err != nil {
		return Campaign{}, err
	}
	claim, err := claimCommand(ctx, ledgerTx, ScopeActivateCampaign, key, struct {
		CampaignID string `json:"campaign_id"`
	}{CampaignID: campaignID})
	if err != nil {
		return Campaign{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[Campaign](claim)
		if err != nil {
			return Campaign{}, err
		}
		result.Replayed = true
		return result, nil
	}
	current, err := loadCampaign(ctx, poolTx, campaignID, true)
	if err != nil {
		return Campaign{}, err
	}
	if current.Status != CampaignStatusDraft {
		return Campaign{}, fmt.Errorf(
			"%w: campaign %s is %s and cannot be activated",
			ErrInvalidTransition, current.ID, current.Status,
		)
	}
	updated, err := scanCampaign(poolTx.QueryRow(ctx, `
		UPDATE campaigns
		SET status = 'ACTIVE', updated_at = now()
		WHERE id = $1::uuid
		RETURNING `+campaignColumns, campaignID))
	if err != nil {
		return Campaign{}, fmt.Errorf("pool: activate campaign: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeActivateCampaign, key, statusOK, updated); err != nil {
		return Campaign{}, err
	}
	return updated, nil
}

// ArchiveCampaign moves a DRAFT or ACTIVE campaign to ARCHIVED.
func ArchiveCampaign(ctx context.Context, tx *database.Tx, input CampaignActionInput) (Campaign, error) {
	ledgerTx, poolTx, err := poolScopes(tx)
	if err != nil {
		return Campaign{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return Campaign{}, err
	}
	campaignID := strings.TrimSpace(input.CampaignID)
	if err := validateUUID("campaign_id", campaignID); err != nil {
		return Campaign{}, err
	}
	claim, err := claimCommand(ctx, ledgerTx, ScopeArchiveCampaign, key, struct {
		CampaignID string `json:"campaign_id"`
	}{CampaignID: campaignID})
	if err != nil {
		return Campaign{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[Campaign](claim)
		if err != nil {
			return Campaign{}, err
		}
		result.Replayed = true
		return result, nil
	}
	current, err := loadCampaign(ctx, poolTx, campaignID, true)
	if err != nil {
		return Campaign{}, err
	}
	if current.Status == CampaignStatusArchived {
		return Campaign{}, fmt.Errorf(
			"%w: campaign %s is already archived", ErrInvalidTransition, current.ID,
		)
	}
	updated, err := scanCampaign(poolTx.QueryRow(ctx, `
		UPDATE campaigns
		SET status = 'ARCHIVED', updated_at = now()
		WHERE id = $1::uuid
		RETURNING `+campaignColumns, campaignID))
	if err != nil {
		return Campaign{}, fmt.Errorf("pool: archive campaign: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeArchiveCampaign, key, statusOK, updated); err != nil {
		return Campaign{}, err
	}
	return updated, nil
}

// GetCampaign loads one campaign by id.
func GetCampaign(ctx context.Context, tx *database.Tx, campaignID string) (Campaign, error) {
	_, poolTx, err := poolScopes(tx)
	if err != nil {
		return Campaign{}, err
	}
	campaignID = strings.TrimSpace(campaignID)
	if err := validateUUID("campaign_id", campaignID); err != nil {
		return Campaign{}, err
	}
	return loadCampaign(ctx, poolTx, campaignID, false)
}

// ListCampaigns returns campaigns ordered by creation time descending, then id.
func ListCampaigns(ctx context.Context, tx *database.Tx, input ListCampaignsInput) ([]Campaign, error) {
	_, poolTx, err := poolScopes(tx)
	if err != nil {
		return nil, err
	}
	query := `SELECT ` + campaignColumns + ` FROM campaigns`
	args := make([]any, 0, 1)
	if status := strings.TrimSpace(input.Status); status != "" {
		switch status {
		case CampaignStatusDraft, CampaignStatusActive, CampaignStatusArchived:
		default:
			return nil, fmt.Errorf("%w: unknown campaign status %q", ErrInvalidInput, status)
		}
		args = append(args, status)
		query += ` WHERE status = $1`
	}
	query += ` ORDER BY created_at DESC, id`
	rows, err := poolTx.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("pool: list campaigns: %w", err)
	}
	defer rows.Close()
	campaigns := make([]Campaign, 0)
	for rows.Next() {
		item, err := scanCampaign(rows)
		if err != nil {
			return nil, fmt.Errorf("pool: scan campaign: %w", err)
		}
		campaigns = append(campaigns, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pool: iterate campaigns: %w", err)
	}
	return campaigns, nil
}
