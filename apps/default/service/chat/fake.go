package chat

import (
	"context"
	"sync"
)

// Posted is one card the Fake received.
type Posted struct {
	RoomID string
	Card   Card
}

// Fake is an in-memory Poster for tests: it records cards and answers
// subscription lookups from a scripted table.
type Fake struct {
	mu       sync.Mutex
	posts    []Posted
	profiles map[string]map[string]string
	roles    map[string]map[string][]string
	resolves []string
	postErr  error
}

// NewFake creates an empty fake.
func NewFake() *Fake {
	return &Fake{profiles: map[string]map[string]string{}, roles: map[string]map[string][]string{}}
}

// SetProfiles scripts a room's subscription id -> profile id table.
func (f *Fake) SetProfiles(roomID string, subs map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.profiles[roomID] = subs
}

// SetRoles scripts the roles a profile holds in a room.
func (f *Fake) SetRoles(roomID, profileID string, roles []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.roles[roomID] == nil {
		f.roles[roomID] = map[string][]string{}
	}
	f.roles[roomID][profileID] = roles
}

// RoomRoles answers from the scripted table.
func (f *Fake) RoomRoles(_ context.Context, roomID, profileID string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.roles[roomID][profileID], nil
}

// FailPosts makes every PostCard return err (nil restores success).
func (f *Fake) FailPosts(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.postErr = err
}

// Posts returns the cards posted so far.
func (f *Fake) Posts() []Posted {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Posted(nil), f.posts...)
}

// ResolveCalls returns the rooms ResolveProfiles was called for.
func (f *Fake) ResolveCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.resolves...)
}

// PostCard records the card or fails as scripted.
func (f *Fake) PostCard(_ context.Context, roomID string, card Card) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.postErr != nil {
		return f.postErr
	}
	f.posts = append(f.posts, Posted{RoomID: roomID, Card: card})
	return nil
}

// ResolveProfiles answers from the scripted table.
func (f *Fake) ResolveProfiles(_ context.Context, roomID string, subscriptionIDs []string) (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resolves = append(f.resolves, roomID)
	out := map[string]string{}
	for _, id := range subscriptionIDs {
		if p, ok := f.profiles[roomID][id]; ok {
			out[id] = p
		}
	}
	return out, nil
}
