package simulator

import (
	"fmt"
	"math"
	"strings"
)

// CampaignSpec is the deterministic campaign subset consumed by the simulator.
type CampaignSpec struct {
	ID                string
	Code              string
	Name              string
	ProductType       string
	Currency          string
	Scale             int32
	TermMonths        int32
	InstallmentAmount int64
	TargetAmount      int64
	TargetPeriod      int32
	DeliveryStrategy  string
	SplitCount        int32
	EarlyExitAllowed  bool
	TransferAllowed   bool
	RevisionAllowed   bool
	ReserveTarget     int64
	BridgeCap         int64
	BridgeFeeBps      int32
	PolicyVersion     string
}

func normalizeCampaignSpec(spec CampaignSpec) (CampaignSpec, error) {
	spec.ID = strings.TrimSpace(spec.ID)
	spec.Code = strings.TrimSpace(spec.Code)
	spec.Name = strings.TrimSpace(spec.Name)
	spec.ProductType = strings.TrimSpace(spec.ProductType)
	spec.Currency = strings.ToUpper(strings.TrimSpace(spec.Currency))
	spec.DeliveryStrategy = strings.ToUpper(strings.TrimSpace(spec.DeliveryStrategy))
	spec.PolicyVersion = strings.TrimSpace(spec.PolicyVersion)
	if spec.ProductType == "" {
		spec.ProductType = "SAVINGS_POOL"
	}
	if spec.Code == "" || spec.Name == "" {
		return CampaignSpec{}, fmt.Errorf("%w: campaign code and name are required", ErrInvalidOptions)
	}
	if len(spec.Currency) != 3 || spec.Scale < 0 || spec.Scale > 9 {
		return CampaignSpec{}, fmt.Errorf("%w: campaign currency or scale is invalid", ErrInvalidOptions)
	}
	if spec.TermMonths <= 0 || spec.TermMonths > 360 {
		return CampaignSpec{}, fmt.Errorf("%w: campaign term_months must be between 1 and 360", ErrInvalidOptions)
	}
	if spec.InstallmentAmount <= 0 || spec.TargetAmount <= 0 {
		return CampaignSpec{}, fmt.Errorf("%w: campaign amounts must be positive", ErrInvalidOptions)
	}
	count := int64(spec.TermMonths)
	if spec.InstallmentAmount > math.MaxInt64/count ||
		spec.InstallmentAmount*count != spec.TargetAmount {
		return CampaignSpec{}, fmt.Errorf("%w: campaign installment_amount x term_months must equal target_amount", ErrInvalidOptions)
	}
	if spec.TargetPeriod <= 0 || spec.TargetPeriod > spec.TermMonths {
		return CampaignSpec{}, fmt.Errorf("%w: campaign target_period must be between 1 and term_months", ErrInvalidOptions)
	}
	switch spec.DeliveryStrategy {
	case "LOTTERY", "SEQUENTIAL", "ACCELERATED", "SPLIT", "REVISED":
	default:
		return CampaignSpec{}, fmt.Errorf("%w: campaign delivery_strategy %q is not supported", ErrInvalidOptions, spec.DeliveryStrategy)
	}
	if spec.SplitCount == 0 {
		spec.SplitCount = 2
	}
	if spec.SplitCount < 1 || spec.SplitCount > 24 {
		return CampaignSpec{}, fmt.Errorf("%w: campaign split_count must be between 1 and 24", ErrInvalidOptions)
	}
	if int64(spec.SplitCount) > spec.TargetAmount {
		return CampaignSpec{}, fmt.Errorf("%w: campaign split_count exceeds target_amount units", ErrInvalidOptions)
	}
	if spec.ReserveTarget < 0 || spec.BridgeCap < 0 {
		return CampaignSpec{}, fmt.Errorf("%w: campaign reserve_target and bridge_cap must not be negative", ErrInvalidOptions)
	}
	if spec.BridgeFeeBps < 0 || spec.BridgeFeeBps > 100000 {
		return CampaignSpec{}, fmt.Errorf("%w: campaign bridge_fee_bps must be between 0 and 100000", ErrInvalidOptions)
	}
	if spec.PolicyVersion == "" {
		return CampaignSpec{}, fmt.Errorf("%w: campaign policy_version is required", ErrInvalidOptions)
	}
	return spec, nil
}
