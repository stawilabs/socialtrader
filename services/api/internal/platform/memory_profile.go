package platform

import (
	"context"
	"strings"
	"sync"
	"time"
)

// MemoryProfileStore is a production-safe in-process profile registry for LP-1.
// Swap for antinvestor profile Connect without changing handlers.
type MemoryProfileStore struct {
	mu       sync.RWMutex
	byWallet map[string]*Profile
	byHandle map[string]*Profile
}

func NewMemoryProfileStore() *MemoryProfileStore {
	return &MemoryProfileStore{
		byWallet: map[string]*Profile{},
		byHandle: map[string]*Profile{},
	}
}

func (s *MemoryProfileStore) GetByWallet(_ context.Context, wallet string) (*Profile, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.byWallet[strings.ToLower(wallet)]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *p
	return &cp, nil
}

func (s *MemoryProfileStore) GetByHandle(_ context.Context, handle string) (*Profile, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.byHandle[strings.ToLower(handle)]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *p
	return &cp, nil
}

func (s *MemoryProfileStore) UpsertLocalCache(_ context.Context, p *Profile) error {
	if p == nil || p.Wallet == "" {
		return ErrNotConfigured
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *p
	if cp.CreatedAt.IsZero() {
		cp.CreatedAt = time.Now().UTC()
	}
	cp.Wallet = strings.ToLower(cp.Wallet)
	if old, ok := s.byWallet[cp.Wallet]; ok && old.Handle != "" && old.Handle != cp.Handle {
		delete(s.byHandle, strings.ToLower(old.Handle))
	}
	s.byWallet[cp.Wallet] = &cp
	if cp.Handle != "" {
		s.byHandle[strings.ToLower(cp.Handle)] = &cp
	}
	return nil
}

// EnsureBundleWithMemoryProfiles returns a Bundle with real profile store.
func EnsureBundleWithMemoryProfiles(b Bundle) Bundle {
	if _, ok := b.Profile.(NoopProfile); ok || b.Profile == nil {
		b.Profile = NewMemoryProfileStore()
	}
	return b
}
