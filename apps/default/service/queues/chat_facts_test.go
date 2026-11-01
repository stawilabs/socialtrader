package queues_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
	"github.com/stawilabs/socialtrader/apps/default/service/queues"
)

type recordingLink struct {
	facts []business.RoomEventFact
	err   error
}

func (r *recordingLink) Handle(_ context.Context, fact business.RoomEventFact) error {
	r.facts = append(r.facts, fact)
	return r.err
}

func TestChatFactsHandler_SkipsPayloadsWithoutEventID(t *testing.T) {
	tests := []struct {
		name    string
		payload string
		handled int
	}{
		{"valid fact", `{"event_id":"ev-1","room_id":"room-1","group_id":"0xabc","room_change":{"action":"ROOM_CHANGE_ACTION_MEMBER_ADDED","target_subscription_ids":["s1"]}}`, 1},
		{"no event id", `{"room_id":"room-1"}`, 0},
		{"not json", `nope`, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			link := &recordingLink{}
			h := queues.NewChatFactsHandler(link, nil)
			require.NoError(t, h.Handle(t.Context(), map[string]string{}, []byte(tc.payload)))
			require.Len(t, link.facts, tc.handled)
			if tc.handled == 1 {
				require.Equal(t, "ev-1", link.facts[0].EventID)
				require.Equal(t, []string{"s1"}, link.facts[0].RoomChange.TargetSubscriptionIDs)
			}
		})
	}
}

func TestChatFactsHandler_ReturnsLinkErrorForRedelivery(t *testing.T) {
	link := &recordingLink{err: errors.New("chat down")}
	h := queues.NewChatFactsHandler(link, nil)
	require.Error(t, h.Handle(t.Context(), nil, []byte(`{"event_id":"ev-1"}`)))
}
