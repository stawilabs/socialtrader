// Package queues holds the service's queue subscribers.
package queues

import (
	"context"
	"encoding/json"

	"github.com/pitabwire/frame/v3/queue"
	"github.com/pitabwire/util"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
	"github.com/stawilabs/socialtrader/apps/default/service/metrics"
)

// FactHandler applies one chat room fact.
type FactHandler interface {
	Handle(ctx context.Context, fact business.RoomEventFact) error
}

type chatFactsHandler struct {
	link    FactHandler
	metrics *metrics.Metrics
}

// NewChatFactsHandler subscribes the chat link to chat.room.event.published.
// Each message is the JSON RoomEventFact chat's outbox relay publishes; a
// payload without an event_id is dropped. An error is returned, and the
// message redelivered, only when chat could not be reached.
func NewChatFactsHandler(link FactHandler, m *metrics.Metrics) queue.SubscribeWorker {
	return &chatFactsHandler{link: link, metrics: m}
}

func (h *chatFactsHandler) Handle(ctx context.Context, _ map[string]string, payload []byte) error {
	var fact business.RoomEventFact
	if err := json.Unmarshal(payload, &fact); err != nil {
		util.Log(ctx).WithError(err).Warn("chat facts: skipping a message that is not a room fact")
		h.metrics.FactDropped(ctx, "bad_payload")
		return nil
	}
	if fact.EventID == "" {
		util.Log(ctx).WithField("room_id", fact.RoomID).Warn("chat facts: skipping a fact without event_id")
		h.metrics.FactDropped(ctx, "no_event_id")
		return nil
	}
	return h.link.Handle(ctx, fact)
}
