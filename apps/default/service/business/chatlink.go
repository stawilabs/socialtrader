package business

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/util"

	"github.com/stawilabs/socialtrader/apps/default/service/chat"
	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/apps/default/service/repository"
)

// ChatLinkDeps are the chat link's dependencies.
type ChatLinkDeps struct {
	Facts       repository.ChatFactRepository
	Pools       repository.PoolRepository
	Links       repository.WalletLinkRepository
	PoolService *PoolService
	Poster      chat.Poster
}

// ChatLink consumes chat's room facts for rooms bound to a pool and posts
// join and leave prompts. It never enrols anyone: a prompt only asks the
// member to sign.
type ChatLink struct {
	deps ChatLinkDeps
}

// NewChatLink creates the chat link.
func NewChatLink(deps ChatLinkDeps) *ChatLink {
	return &ChatLink{deps: deps}
}

// Handle applies one fact. It returns an error only when chat could not be
// reached, so the queue redelivers; everything else is recorded and dropped.
func (l *ChatLink) Handle(ctx context.Context, fact RoomEventFact) error {
	if fact.EventID == "" {
		return fmt.Errorf("%w: fact has no event_id", ErrValidation)
	}
	action := ""
	if fact.RoomChange != nil {
		action = fact.RoomChange.Action
	}
	row := &models.ChatFact{EventID: fact.EventID, RoomID: fact.RoomID, Action: action, ReceivedAt: time.Now().UTC()}
	inserted, err := l.deps.Facts.InsertIfNew(ctx, row)
	if err != nil {
		return fmt.Errorf("record fact: %w", err)
	}
	if !inserted {
		stored, gerr := l.deps.Facts.GetByEventID(ctx, fact.EventID)
		if gerr != nil {
			return fmt.Errorf("load fact: %w", gerr)
		}
		if stored.Handled {
			return nil
		}
		// An earlier delivery failed on the way to chat: this one retries.
	}

	pool, err := l.resolvePool(ctx, fact)
	if err != nil {
		return err
	}
	if pool == nil {
		return l.deps.Facts.MarkHandled(ctx, fact.EventID, "unknown pool "+fact.GroupID)
	}

	switch action {
	case RoomChangeMemberAdded:
		err = l.memberAdded(ctx, fact, pool)
	case RoomChangeMemberRemoved:
		err = l.memberRemoved(ctx, fact, pool)
	case RoomChangeRoleChanged:
		err = l.deps.Poster.PostCard(ctx, fact.RoomID,
			NoticeCard(pool, "A room role changed. Replacing the pool's leader on chain is a governance action."))
	default:
		return l.deps.Facts.MarkHandled(ctx, fact.EventID, "")
	}
	if err != nil {
		util.Log(ctx).WithError(err).WithFields(map[string]any{"event_id": fact.EventID, "room_id": fact.RoomID}).
			Warn("chat link -- fact not applied; will be retried")
		return err
	}
	return l.deps.Facts.MarkHandled(ctx, fact.EventID, "")
}

// resolvePool finds the pool a fact's group id names: a pool address, or the
// room reference the pool was created with. nil means unknown. Only the
// group id (the room's opt-in metadata) is consulted, never the room id.
func (l *ChatLink) resolvePool(ctx context.Context, fact RoomEventFact) (*models.Pool, error) {
	ref := strings.TrimSpace(fact.GroupID)
	if ref == "" {
		return nil, nil //nolint:nilnil // nil pool means the room is not a trading group
	}
	var (
		pool *models.Pool
		err  error
	)
	if common.IsHexAddress(ref) {
		pool, err = l.deps.Pools.GetByAddress(ctx, ref)
	} else {
		pool, err = l.deps.Pools.GetByRoomRef(ctx, ref)
	}
	if err != nil {
		if data.ErrorIsNoRows(err) {
			return nil, nil //nolint:nilnil // nil pool means the room is not a trading group
		}
		return nil, fmt.Errorf("resolve pool %s: %w", ref, err)
	}
	return pool, nil
}

func (l *ChatLink) memberAdded(ctx context.Context, fact RoomEventFact, pool *models.Pool) error {
	profiles, err := l.deps.Poster.ResolveProfiles(ctx, fact.RoomID, fact.RoomChange.TargetSubscriptionIDs)
	if err != nil {
		return err
	}
	view, err := l.deps.PoolService.Get(ctx, pool.Address)
	if err != nil {
		return err
	}
	symbol := l.marketSymbol(ctx, pool)
	for _, subID := range fact.RoomChange.TargetSubscriptionIDs {
		profileID := profiles[subID]
		if profileID == "" {
			continue
		}
		link, lerr := l.deps.Links.GetByProfile(ctx, profileID)
		if lerr != nil && !data.ErrorIsNoRows(lerr) {
			return fmt.Errorf("load wallet link: %w", lerr)
		}
		walletLinked := link != nil
		if walletLinked {
			m, merr := l.deps.PoolService.Membership(ctx, pool.Address, link.Wallet)
			if merr != nil {
				return merr
			}
			if bigOrZero(m.Shares).Sign() > 0 {
				continue // already committed; nothing to prompt
			}
		}
		if err = l.deps.Poster.PostCard(ctx, fact.RoomID, JoinPromptCard(view, symbol, walletLinked)); err != nil {
			return err
		}
	}
	return nil
}

func (l *ChatLink) memberRemoved(ctx context.Context, fact RoomEventFact, pool *models.Pool) error {
	profiles, err := l.deps.Poster.ResolveProfiles(ctx, fact.RoomID, fact.RoomChange.TargetSubscriptionIDs)
	if err != nil {
		return err
	}
	for _, subID := range fact.RoomChange.TargetSubscriptionIDs {
		profileID := profiles[subID]
		if profileID == "" {
			continue
		}
		link, lerr := l.deps.Links.GetByProfile(ctx, profileID)
		if lerr != nil {
			if data.ErrorIsNoRows(lerr) {
				continue
			}
			return fmt.Errorf("load wallet link: %w", lerr)
		}
		m, merr := l.deps.PoolService.Membership(ctx, pool.Address, link.Wallet)
		if merr != nil {
			return merr
		}
		if bigOrZero(m.Shares).Sign() == 0 {
			continue
		}
		if err = l.deps.Poster.PostCard(ctx, fact.RoomID, LeavePromptCard(m)); err != nil {
			return err
		}
	}
	return nil
}

func (l *ChatLink) marketSymbol(ctx context.Context, pool *models.Pool) string {
	list, err := l.deps.PoolService.markets.List(ctx)
	if err != nil {
		return ""
	}
	for _, m := range list {
		if strings.EqualFold(m.MarketID, pool.MarketID) {
			return m.Symbol
		}
	}
	return ""
}

// IsChatTransportError reports whether err is a failure to reach chat.
func IsChatTransportError(err error) bool {
	return errors.Is(err, chat.ErrChatUnavailable)
}
