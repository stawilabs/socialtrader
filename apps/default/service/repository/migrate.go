package repository

import (
	"context"
	"errors"

	"github.com/pitabwire/frame/v3/datastore"

	"github.com/stawilabs/socialtrader/apps/default/service/models"
)

// Migrate applies the SQL migrations under migrationPath and auto-migrates
// the service's models.
func Migrate(ctx context.Context, dbManager datastore.Manager, migrationPath string) error {
	pool := dbManager.GetPool(ctx, datastore.DefaultMigrationPoolName)
	if pool == nil {
		return errors.New("datastore pool is not initialised")
	}

	return dbManager.Migrate(
		ctx,
		pool,
		migrationPath,
		&models.Market{},
		&models.Pool{},
		&models.PoolMembership{},
		&models.PoolEvent{},
		&models.NavSnapshot{},
		&models.Fill{},
		&models.IndexCursor{},
		&models.WalletLink{},
		&models.LinkNonce{},
		&models.ChatFact{},
		&models.RoomReservation{},
	)
}
