package flags

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDefault_LP1TradingOnSocialOff(t *testing.T) {
	f := Default()
	require.True(t, f.Trading)
	require.False(t, f.Social)
	require.False(t, f.Copy)
	require.False(t, f.Referrals)
	require.True(t, f.LeaderboardPublic)
}

func TestStore_ConcurrentGetSet(t *testing.T) {
	s := NewStore(Default())
	done := make(chan struct{})
	go func() {
		for i := 0; i < 1000; i++ {
			f := s.Get()
			f.Social = i%2 == 0
			s.Set(f)
		}
		close(done)
	}()
	for i := 0; i < 1000; i++ {
		_ = s.Get()
	}
	<-done
	_ = s.Get()
}

func TestLoadFromEnvJSON_EmptyUsesDefault(t *testing.T) {
	t.Setenv("FEATURE_FLAGS_JSON", "")
	f, err := LoadFromEnvJSON()
	require.NoError(t, err)
	require.Equal(t, Default(), f)
}

func TestLoadFromEnvJSON_Overrides(t *testing.T) {
	t.Setenv("FEATURE_FLAGS_JSON", `{"social":true,"trading":false}`)
	f, err := LoadFromEnvJSON()
	require.NoError(t, err)
	require.True(t, f.Social)
	require.False(t, f.Trading)
	// unspecified fields keep zero value from unmarshal into Default() base —
	// we unmarshal into Default() so leaderboard stays true
	require.True(t, f.LeaderboardPublic)
}

func TestLoadFromEnvJSON_InvalidJSON(t *testing.T) {
	t.Setenv("FEATURE_FLAGS_JSON", `{not json`)
	_, err := LoadFromEnvJSON()
	require.Error(t, err)
}

func TestMap_KeysStable(t *testing.T) {
	m := Default().Map()
	require.Contains(t, m, "trading")
	require.Contains(t, m, "copy")
	require.Len(t, m, 8)
	_ = os.Getenv // silence unused in some tooling
}
