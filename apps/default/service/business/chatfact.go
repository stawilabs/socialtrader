package business

import "encoding/json"

// RoomEventFact is the JSON body of chat.room.event.published, as chat's
// events.RoomEventPublishedFact renders it. It describes one durable room
// event and deliberately carries no role, permission, claim, token or
// signature: the service may prompt from it, never authorize.
type RoomEventFact struct {
	EventID        string `json:"event_id"`
	RoomID         string `json:"room_id"`
	GroupID        string `json:"group_id"`
	SubscriptionID string `json:"subscription_id"`
	ProfileID      string `json:"profile_id,omitempty"`
	ParentID       string `json:"parent_id,omitempty"`
	RoomEventType  string `json:"room_event_type"`
	PayloadType    string `json:"payload_type"`
	SentAt         string `json:"sent_at"`
	PublishedAt    string `json:"published_at"`

	RoomChange *RoomChangeFact `json:"room_change,omitempty"`

	Payload          json.RawMessage `json:"payload,omitempty"`
	PayloadTruncated bool            `json:"payload_truncated,omitempty"`
}

// RoomChangeFact is a membership or room change.
type RoomChangeFact struct {
	Action                string   `json:"action"`
	ActorSubscriptionID   string   `json:"actor_subscription_id,omitempty"`
	TargetSubscriptionIDs []string `json:"target_subscription_ids,omitempty"`
}

// Room change actions, as chat.v1.RoomChangeAction renders them.
const (
	RoomChangeMemberAdded   = "ROOM_CHANGE_ACTION_MEMBER_ADDED"
	RoomChangeMemberRemoved = "ROOM_CHANGE_ACTION_MEMBER_REMOVED"
	RoomChangeRoleChanged   = "ROOM_CHANGE_ACTION_ROLE_CHANGED"
)
