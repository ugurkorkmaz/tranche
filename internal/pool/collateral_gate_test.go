package pool_test

import (
	"context"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

type rejectingDeliveryCollateralGate struct {
	pool.StubCollateralGate
	err error
}

func (g rejectingDeliveryCollateralGate) VerifyDeliveryCollateral(
	_ context.Context,
	_ *database.Tx,
	_ pool.DeliveryCollateralCheckInput,
) error {
	return g.err
}
