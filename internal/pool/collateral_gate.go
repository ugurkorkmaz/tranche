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

// CollateralGate verifies that collateral and lien requirements for a quota
// transfer are satisfied. It runs inside the transfer transaction; returning a
// non-nil error aborts the transfer.
type CollateralGate interface {
	VerifyTransferCollateral(ctx context.Context, tx *database.Tx, input CollateralCheckInput) error
}

// StubCollateralGate allows every transfer until the collateral module lands in
// issue #9. It does not inspect or move collateral.
type StubCollateralGate struct{}

var _ CollateralGate = StubCollateralGate{}

// VerifyTransferCollateral accepts every transfer.
func (StubCollateralGate) VerifyTransferCollateral(context.Context, *database.Tx, CollateralCheckInput) error {
	return nil
}
