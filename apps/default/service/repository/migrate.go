package repository

import (
	"context"
	"errors"

	"github.com/pitabwire/frame/v3/datastore"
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
		models()...,
	)
}

// models lists every model the datastore manages; Task 3 fills it in.
func models() []any {
	return nil
}
