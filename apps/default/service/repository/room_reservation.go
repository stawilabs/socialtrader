package repository

import (
	"context"
	"time"

	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/datastore/pool"
	"github.com/pitabwire/frame/v3/workerpool"
	"gorm.io/gorm/clause"

	"github.com/stawilabs/socialtrader/apps/default/service/models"
)

// RoomReservationRepository takes and releases room reservations.
type RoomReservationRepository interface {
	datastore.BaseRepository[*models.RoomReservation]
	// Reserve holds roomRef for profileID for ttl. It reports false when the
	// room is held by an unexpired reservation; an expired one is taken over.
	Reserve(ctx context.Context, roomRef, profileID string, ttl time.Duration) (bool, error)
	// Release frees the room.
	Release(ctx context.Context, roomRef string) error
}

type roomReservationRepository struct {
	datastore.BaseRepository[*models.RoomReservation]
}

// NewRoomReservationRepository creates a room reservation repository.
func NewRoomReservationRepository(
	ctx context.Context, dbPool pool.Pool, workMan workerpool.Manager,
) RoomReservationRepository {
	return &roomReservationRepository{
		BaseRepository: datastore.NewBaseRepository[*models.RoomReservation](
			ctx, dbPool, workMan, func() *models.RoomReservation { return &models.RoomReservation{} },
		),
	}
}

func (r *roomReservationRepository) Reserve(
	ctx context.Context, roomRef, profileID string, ttl time.Duration,
) (bool, error) {
	now := time.Now()
	row := &models.RoomReservation{RoomRef: roomRef, ProfileID: profileID, ExpiresAt: now.Add(ttl)}
	row.GenID(ctx)
	// One statement: insert, or take over a reservation that has expired.
	// A live reservation leaves RowsAffected at zero.
	res := r.Pool().DB(ctx, false).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "room_ref"}},
		DoUpdates: clause.Assignments(map[string]any{
			"profile_id": profileID, "expires_at": row.ExpiresAt, colModifiedAt: now,
		}),
		Where: clause.Where{Exprs: []clause.Expression{
			clause.Expr{SQL: "room_reservations.expires_at < ?", Vars: []any{now}},
		}},
	}).Create(row)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (r *roomReservationRepository) Release(ctx context.Context, roomRef string) error {
	return r.Pool().DB(ctx, false).Unscoped().Where("room_ref = ?", roomRef).Delete(&models.RoomReservation{}).Error
}
