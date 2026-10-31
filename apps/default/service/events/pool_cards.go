package events

import (
	"context"
	"errors"

	socialtraderv1 "buf.build/gen/go/stawi/socialtrader/protocolbuffers/go/socialtrader/v1"
	frevents "github.com/pitabwire/frame/v3/events"
	"github.com/pitabwire/util"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/apps/default/service/repository"
)

type poolCardsHandler struct {
	cards  *business.Cards
	events repository.PoolEventRepository
}

// NewPoolCardsHandler consumes pool.event.indexed: a leader order posts a
// pool_fill card and refreshes NAV; deposits and redeems refresh NAV, at most
// once per interval per pool.
func NewPoolCardsHandler(cards *business.Cards, events repository.PoolEventRepository) frevents.EventI {
	return &poolCardsHandler{cards: cards, events: events}
}

func (h *poolCardsHandler) Name() string { return PoolIndexedEventName }

func (h *poolCardsHandler) PayloadType() any { return &socialtraderv1.PoolIndexed{} }

func (h *poolCardsHandler) Validate(_ context.Context, payload any) error {
	if _, ok := payload.(*socialtraderv1.PoolIndexed); !ok {
		return errors.New("invalid payload type, expected *socialtraderv1.PoolIndexed")
	}
	return nil
}

func (h *poolCardsHandler) Execute(ctx context.Context, payload any) error {
	indexed, ok := payload.(*socialtraderv1.PoolIndexed)
	if !ok {
		return errors.New("invalid payload type")
	}
	log := util.Log(ctx).WithFields(map[string]any{"pool": indexed.GetPool(), "kind": indexed.GetKind()})
	switch indexed.GetKind() {
	case models.PoolEventLeaderOrder:
		event, err := h.findEvent(ctx, indexed)
		if err != nil {
			return err
		}
		if event != nil {
			if err = h.cards.PostFill(ctx, event); err != nil {
				return err
			}
		}
		return h.cards.PostNavNow(ctx, indexed.GetPool())
	case models.PoolEventDeposited, models.PoolEventRedeemed, models.PoolEventCreated:
		return h.cards.PostNav(ctx, indexed.GetPool())
	default:
		log.Debug("pool cards -- no card for this event kind")
		return nil
	}
}

func (h *poolCardsHandler) findEvent(ctx context.Context, indexed *socialtraderv1.PoolIndexed) (*models.PoolEvent, error) {
	rows, err := h.events.ListByPool(ctx, indexed.GetPool(), 50)
	if err != nil {
		return nil, err
	}
	for _, e := range rows {
		if e.EventKey == indexed.GetEventKey() {
			return e, nil
		}
	}
	return nil, nil //nolint:nilnil // the event may have been rewound; nothing to post
}
