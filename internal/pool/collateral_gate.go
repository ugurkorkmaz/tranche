package pool

import (
	"context"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

// CollateralCheckInput is the transfer view passed to the collateral gate.
type CollateralCheckInput struct {
	TransferID        string
	Pool              Pool
	Quota             Quota
	FromParticipantID string
	ToParticipantID   string
	TransferFee       int64
	FeePayer          string
}

// DeliveryCollateralCheckInput is the accelerated delivery view passed to the
// collateral gate.
type DeliveryCollateralCheckInput struct {
	Pool   Pool
	Quota  Quota
	Period int32
	Amount int64
}

// ExitCollateralCheckInput is the early exit view passed to the collateral gate.
type ExitCollateralCheckInput struct {
	Quota            Quota
	PrincipalBase    int64
	SettlementAmount int64
	WithheldAmount   int64
	SettlementMode   string
}

// CollateralGate verifies collateral and lien requirements inside the caller's
// transaction. Returning a non-nil error aborts the pool command.
type CollateralGate interface {
	VerifyTransferCollateral(ctx context.Context, tx *database.Tx, input CollateralCheckInput) error
	VerifyDeliveryCollateral(ctx context.Context, tx *database.Tx, input DeliveryCollateralCheckInput) error
	VerifyExitCollateral(ctx context.Context, tx *database.Tx, input ExitCollateralCheckInput) error
}

// StubCollateralGate allows every operation. It is useful for isolated tests
// that do not exercise collateral rules.
type StubCollateralGate struct{}

var _ CollateralGate = StubCollateralGate{}

// VerifyTransferCollateral accepts every transfer.
func (StubCollateralGate) VerifyTransferCollateral(context.Context, *database.Tx, CollateralCheckInput) error {
	return nil
}

// VerifyDeliveryCollateral accepts every accelerated delivery.
func (StubCollateralGate) VerifyDeliveryCollateral(context.Context, *database.Tx, DeliveryCollateralCheckInput) error {
	return nil
}

// VerifyExitCollateral accepts every early exit.
func (StubCollateralGate) VerifyExitCollateral(context.Context, *database.Tx, ExitCollateralCheckInput) error {
	return nil
}
