package api

import (
	"context"
	"fmt"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

func txFromContext(ctx context.Context) (*database.Tx, error) {
	tx, ok := TxFromContext(ctx)
	if !ok {
		return nil, fmt.Errorf("api: transaction missing from context")
	}
	return tx, nil
}
