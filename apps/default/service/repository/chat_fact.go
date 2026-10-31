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

// ChatFactRepository is the inbox of consumed chat facts.
type ChatFactRepository interface {
	datastore.BaseRepository[*models.ChatFact]
	// InsertIfNew records the fact once by event_id; it reports whether it was new.
	InsertIfNew(ctx context.Context, f *models.ChatFact) (bool, error)
	// MarkHandled marks the fact handled, remembering the last error if any.
	MarkHandled(ctx context.Context, eventID, lastError string) error
	GetByEventID(ctx context.Context, eventID string) (*models.ChatFact, error)
}

type chatFactRepository struct {
	datastore.BaseRepository[*models.ChatFact]
}

// NewChatFactRepository creates a chat fact repository.
func NewChatFactRepository(ctx context.Context, dbPool pool.Pool, workMan workerpool.Manager) ChatFactRepository {
	return &chatFactRepository{
		BaseRepository: datastore.NewBaseRepository[*models.ChatFact](
			ctx, dbPool, workMan, func() *models.ChatFact { return &models.ChatFact{} },
		),
	}
}

func (r *chatFactRepository) InsertIfNew(ctx context.Context, f *models.ChatFact) (bool, error) {
	f.PoolAddress = lowerAddr(f.PoolAddress)
	f.GenID(ctx)
	res := r.Pool().DB(ctx, false).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "event_id"}},
		DoNothing: true,
	}).Create(f)
	return res.RowsAffected == 1, res.Error
}

func (r *chatFactRepository) MarkHandled(ctx context.Context, eventID, lastError string) error {
	// Table, not Model: BaseModel's save hook would mint an id for the empty
	// model and the update would then match nothing.
	return r.Pool().DB(ctx, false).Table("chat_facts").Where("event_id = ?", eventID).
		Updates(map[string]any{"handled": true, "last_error": lastError, colModifiedAt: time.Now()}).Error
}

func (r *chatFactRepository) GetByEventID(ctx context.Context, eventID string) (*models.ChatFact, error) {
	var row models.ChatFact
	err := r.Pool().DB(ctx, true).Where("event_id = ?", eventID).First(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}
