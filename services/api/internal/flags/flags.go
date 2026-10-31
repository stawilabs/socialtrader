package flags

import (
	"encoding/json"
	"os"
	"sync"
)

// Flags are API/UX feature toggles (settlement features live on-chain FeatureGate).
type Flags struct {
	Trading           bool `json:"trading"`
	Social            bool `json:"social"`
	Copy              bool `json:"copy"`
	Referrals         bool `json:"referrals"`
	MaintenanceMode   bool `json:"maintenance_mode"`
	LeaderboardPublic bool `json:"leaderboard_public"`
	Webhooks          bool `json:"webhooks"`
	GasSponsorship    bool `json:"gas_sponsorship"`
}

// Default LP-1.0 flags: trade on, social/copy off.
func Default() Flags {
	return Flags{
		Trading:           true,
		Social:            false,
		Copy:              false,
		Referrals:         false,
		MaintenanceMode:   false,
		LeaderboardPublic: true,
		Webhooks:          false,
		GasSponsorship:    false,
	}
}

// Store is a concurrency-safe flag container.
type Store struct {
	mu sync.RWMutex
	f  Flags
}

func NewStore(f Flags) *Store {
	return &Store{f: f}
}

func (s *Store) Get() Flags {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.f
}

func (s *Store) Set(f Flags) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.f = f
}

// LoadFromEnvJSON parses FEATURE_FLAGS_JSON if set; otherwise Default.
func LoadFromEnvJSON() (Flags, error) {
	raw := os.Getenv("FEATURE_FLAGS_JSON")
	if raw == "" {
		return Default(), nil
	}
	f := Default()
	if err := json.Unmarshal([]byte(raw), &f); err != nil {
		return Flags{}, err
	}
	return f, nil
}

func (f Flags) Map() map[string]bool {
	return map[string]bool{
		"trading":            f.Trading,
		"social":             f.Social,
		"copy":               f.Copy,
		"referrals":          f.Referrals,
		"maintenance_mode":   f.MaintenanceMode,
		"leaderboard_public": f.LeaderboardPublic,
		"webhooks":           f.Webhooks,
		"gas_sponsorship":    f.GasSponsorship,
	}
}
