// Package chat is how the service talks to the chat platform: it posts
// display-only cards into a pool's room as the service principal and
// resolves room subscriptions to profiles. Nothing here can authorize a
// financial action; cards only prompt a member to sign.
package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	commonv1 "buf.build/gen/go/antinvestor/common/protocolbuffers/go/common/v1"
	"buf.build/gen/go/stawi/chat/connectrpc/go/v2/chat/v1/chatv1connect"
	chatv1 "buf.build/gen/go/stawi/chat/protocolbuffers/go/chat/v1"
	"github.com/antinvestor/common/v3"
	"github.com/antinvestor/common/v3/connection"
	"github.com/antinvestor/common/v3/servicecatalog"
	"github.com/pitabwire/util"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Card kinds, as the chat app matches them.
const (
	KindPoolJoinPrompt  = "pool_join_prompt"
	KindPoolLeavePrompt = "pool_leave_prompt"
	KindPoolNav         = "pool_nav"
	KindPoolFill        = "pool_fill"
	KindPoolNotice      = "pool_notice"

	// CardVersion is the card schema version carried as "v".
	CardVersion = 1

	// cardFormat is the TextContent format of a card body.
	cardFormat = "json"

	// pageSize is how many subscriptions one SearchRoomSubscriptions page asks for.
	pageSize = 100
)

// ErrChatUnavailable marks a transport failure to chat: the caller returns it
// so the queue redelivers.
var ErrChatUnavailable = errors.New("chat unavailable")

// Card is one socialtrader card: a kind and its fields.
type Card struct {
	Kind   string
	Fields map[string]any
}

// Body renders the card as {"socialtrader":{"kind":...,"v":1,...fields}}.
func (c Card) Body() ([]byte, error) {
	inner := make(map[string]any, len(c.Fields)+2)
	for k, v := range c.Fields {
		inner[k] = v
	}
	inner["kind"] = c.Kind
	inner["v"] = CardVersion
	return json.Marshal(map[string]any{"socialtrader": inner})
}

// Poster posts cards into rooms and resolves subscriptions to profiles.
type Poster interface {
	// PostCard posts one card into roomID as the service principal.
	PostCard(ctx context.Context, roomID string, card Card) error
	// ResolveProfiles maps the given subscription ids of a room to profile ids.
	// Subscriptions that are not in the room are absent from the result.
	ResolveProfiles(ctx context.Context, roomID string, subscriptionIDs []string) (map[string]string, error)
	// RoomRoles returns the roles profileID holds in roomID; nil when it is
	// not a member.
	RoomRoles(ctx context.Context, roomID, profileID string) ([]string, error)
}

// Client is the Poster over ChatService.
type Client struct {
	cli chatv1connect.ChatServiceClient
}

// NewClient wraps a ChatService client.
func NewClient(cli chatv1connect.ChatServiceClient) *Client {
	return &Client{cli: cli}
}

// NewServiceClient connects to chat as the service principal (workload
// identity, OAuth2 and retries from cfg).
func NewServiceClient(ctx context.Context, cfg any, endpoint, workloadAPITargetPath string) (*Client, error) {
	cli, err := connection.NewServiceClient(ctx, cfg, common.ServiceTarget{
		Endpoint:              endpoint,
		WorkloadAPITargetPath: workloadAPITargetPath,
		ServiceID:             servicecatalog.ServiceChatDrone,
	}, chatv1connect.NewChatServiceClient)
	if err != nil {
		return nil, err
	}
	return NewClient(cli), nil
}

// PostCard sends the card as a JSON-format text message.
func (c *Client) PostCard(ctx context.Context, roomID string, card Card) error {
	body, err := card.Body()
	if err != nil {
		return fmt.Errorf("render card: %w", err)
	}
	res, err := c.cli.SendEvent(ctx, &chatv1.SendEventRequest{Event: []*chatv1.RoomEvent{{
		Id:     util.IDString(),
		RoomId: roomID,
		Type:   chatv1.RoomEventType_ROOM_EVENT_TYPE_MESSAGE,
		SentAt: timestamppb.New(time.Now().UTC()),
		Payload: &chatv1.Payload{
			Type: chatv1.PayloadType_PAYLOAD_TYPE_TEXT,
			Data: &chatv1.Payload_Text{Text: &chatv1.TextContent{Body: string(body), Format: cardFormat}},
		},
	}}})
	if err != nil {
		return fmt.Errorf("%w: send event: %w", ErrChatUnavailable, err)
	}
	for _, ack := range res.GetAck() {
		if ack.GetError() != nil {
			return fmt.Errorf("%w: chat refused the card: %s", ErrChatUnavailable, ack.GetError().GetMessage())
		}
	}
	return nil
}

// ResolveProfiles pages through the room's subscriptions.
func (c *Client) ResolveProfiles(
	ctx context.Context, roomID string, subscriptionIDs []string,
) (map[string]string, error) {
	wanted := make(map[string]bool, len(subscriptionIDs))
	for _, id := range subscriptionIDs {
		wanted[id] = true
	}
	out := make(map[string]string, len(subscriptionIDs))
	cursor := &commonv1.PageCursor{Limit: pageSize}
	for {
		res, err := c.cli.SearchRoomSubscriptions(ctx, &chatv1.SearchRoomSubscriptionsRequest{
			RoomId: roomID, Cursor: cursor,
		})
		if err != nil {
			return nil, fmt.Errorf("%w: search subscriptions: %w", ErrChatUnavailable, err)
		}
		for _, m := range res.GetMembers() {
			if wanted[m.GetId()] {
				out[m.GetId()] = m.GetMember().GetProfileId()
			}
		}
		if len(out) == len(wanted) || res.GetNextCursor() == "" || len(res.GetMembers()) == 0 {
			return out, nil
		}
		cursor = &commonv1.PageCursor{Limit: pageSize, Page: res.GetNextCursor()}
	}
}

// RoomRoles pages through the room's subscriptions for the profile.
func (c *Client) RoomRoles(ctx context.Context, roomID, profileID string) ([]string, error) {
	cursor := &commonv1.PageCursor{Limit: pageSize}
	for {
		res, err := c.cli.SearchRoomSubscriptions(ctx, &chatv1.SearchRoomSubscriptionsRequest{
			RoomId: roomID, Cursor: cursor,
		})
		if err != nil {
			return nil, fmt.Errorf("%w: search subscriptions: %w", ErrChatUnavailable, err)
		}
		for _, m := range res.GetMembers() {
			if m.GetMember().GetProfileId() == profileID {
				return m.GetRoles(), nil
			}
		}
		if res.GetNextCursor() == "" || len(res.GetMembers()) == 0 {
			return nil, nil
		}
		cursor = &commonv1.PageCursor{Limit: pageSize, Page: res.GetNextCursor()}
	}
}

// Noop is the Poster of a deployment without chat (CHAT_SERVICE_URI empty):
// cards are logged and dropped, nothing is resolved.
type Noop struct{}

// PostCard logs the card.
func (Noop) PostCard(ctx context.Context, roomID string, card Card) error {
	util.Log(ctx).WithFields(map[string]any{"room_id": roomID, "kind": card.Kind}).
		Debug("chat -- no chat endpoint; card dropped")
	return nil
}

// ResolveProfiles resolves nothing.
func (Noop) ResolveProfiles(context.Context, string, []string) (map[string]string, error) {
	return map[string]string{}, nil
}

// RoomRoles knows no rooms.
func (Noop) RoomRoles(context.Context, string, string) ([]string, error) { return nil, nil }
