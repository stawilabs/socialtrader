package repository

import (
	"context"
	"errors"
	"time"

	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/datastore/pool"
	"github.com/pitabwire/frame/v3/workerpool"
	"gorm.io/gorm"

	"github.com/stawilabs/socialtrader/apps/default/service/models"
)

// WalletLinkRepository binds profiles to wallets, one to one.
type WalletLinkRepository interface {
	datastore.BaseRepository[*models.WalletLink]
	GetByProfile(ctx context.Context, profileID string) (*models.WalletLink, error)
	GetByWallet(ctx context.Context, wallet string) (*models.WalletLink, error)
	// Link binds the wallet to the profile, replacing any existing link of
	// either the profile or the wallet. When the wallet moves from another
	// profile the new row records that profile and the move time.
	Link(ctx context.Context, profileID, wallet string) (*models.WalletLink, error)
}

type walletLinkRepository struct {
	datastore.BaseRepository[*models.WalletLink]
}

// NewWalletLinkRepository creates a wallet link repository.
func NewWalletLinkRepository(ctx context.Context, dbPool pool.Pool, workMan workerpool.Manager) WalletLinkRepository {
	return &walletLinkRepository{
		BaseRepository: datastore.NewBaseRepository[*models.WalletLink](
			ctx, dbPool, workMan, func() *models.WalletLink { return &models.WalletLink{} },
		),
	}
}

func (r *walletLinkRepository) GetByProfile(ctx context.Context, profileID string) (*models.WalletLink, error) {
	var row models.WalletLink
	err := r.Pool().DB(ctx, true).Where("profile_id = ?", profileID).First(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *walletLinkRepository) GetByWallet(ctx context.Context, wallet string) (*models.WalletLink, error) {
	var row models.WalletLink
	err := r.Pool().DB(ctx, true).Where("wallet_lower = ?", lowerAddr(wallet)).First(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *walletLinkRepository) Link(ctx context.Context, profileID, wallet string) (*models.WalletLink, error) {
	row := &models.WalletLink{
		ProfileID:   profileID,
		Wallet:      checksumAddr(wallet),
		WalletLower: lowerAddr(wallet),
		LinkedAt:    time.Now().UTC(),
	}
	row.GenID(ctx)
	err := r.Pool().DB(ctx, false).Transaction(func(tx *gorm.DB) error {
		var existing models.WalletLink
		found := true
		if err := tx.Where("wallet_lower = ?", row.WalletLower).First(&existing).Error; err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			found = false
		}
		if found {
			if existing.ProfileID == profileID {
				row.PreviousProfileID, row.MovedAt = existing.PreviousProfileID, existing.MovedAt
			} else {
				moved := row.LinkedAt
				row.PreviousProfileID, row.MovedAt = existing.ProfileID, &moved
			}
		}
		// Both sides are unique, so the earlier links of this profile and of
		// this wallet go first; a hard delete keeps the unique indexes free.
		if err := tx.Unscoped().Where("profile_id = ? OR wallet_lower = ?", profileID, row.WalletLower).
			Delete(&models.WalletLink{}).Error; err != nil {
			return err
		}
		return tx.Create(row).Error
	})
	if err != nil {
		return nil, err
	}
	return row, nil
}

// LinkNonceRepository issues and consumes SIWE nonces.
type LinkNonceRepository interface {
	datastore.BaseRepository[*models.LinkNonce]
	// Consume marks the nonce used if it belongs to the profile, is unused and
	// unexpired, and returns it; nil when it cannot be consumed.
	Consume(ctx context.Context, nonce, profileID string, now time.Time) (*models.LinkNonce, error)
	// ConsumeLatest consumes the profile's newest unused, unexpired nonce
	// issued for wallet and returns it; nil when there is none.
	ConsumeLatest(ctx context.Context, profileID, wallet string, now time.Time) (*models.LinkNonce, error)
}

type linkNonceRepository struct {
	datastore.BaseRepository[*models.LinkNonce]
}

// NewLinkNonceRepository creates a link nonce repository.
func NewLinkNonceRepository(ctx context.Context, dbPool pool.Pool, workMan workerpool.Manager) LinkNonceRepository {
	return &linkNonceRepository{
		BaseRepository: datastore.NewBaseRepository[*models.LinkNonce](
			ctx, dbPool, workMan, func() *models.LinkNonce { return &models.LinkNonce{} },
		),
	}
}

// Consume marks the nonce used if it is unused and not expired at now, which
// the caller supplies so that one clock (the service's) decides expiry.
func (r *linkNonceRepository) Consume(ctx context.Context, nonce, profileID string, now time.Time) (*models.LinkNonce, error) {
	var rows []models.LinkNonce
	// One UPDATE … RETURNING so two concurrent consumers cannot both win.
	err := r.Pool().DB(ctx, false).Raw(`UPDATE link_nonces SET used = true, modified_at = ?
		WHERE nonce = ? AND profile_id = ? AND used = false AND expires_at > ? AND deleted_at IS NULL
		RETURNING *`, now, nonce, profileID, now).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil //nolint:nilnil // nil means the nonce could not be consumed; the caller checks it
	}
	return &rows[0], nil
}

// ConsumeLatest consumes the profile's newest nonce for wallet that is unused
// and not expired at now.
func (r *linkNonceRepository) ConsumeLatest(ctx context.Context, profileID, wallet string, now time.Time) (*models.LinkNonce, error) {
	var rows []models.LinkNonce
	err := r.Pool().DB(ctx, false).Raw(`UPDATE link_nonces SET used = true, modified_at = ?
		WHERE id = (SELECT id FROM link_nonces
			WHERE profile_id = ? AND lower(wallet) = ? AND used = false AND expires_at > ? AND deleted_at IS NULL
			ORDER BY created_at DESC LIMIT 1)
		RETURNING *`, now, profileID, lowerAddr(wallet), now).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil //nolint:nilnil // nil means nothing could be consumed; the caller checks it
	}
	return &rows[0], nil
}
