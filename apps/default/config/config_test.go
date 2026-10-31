package config_test

import (
	"testing"

	frconfig "github.com/pitabwire/frame/v3/config"
	"github.com/stretchr/testify/require"

	"github.com/stawilabs/socialtrader/apps/default/config"
)

func TestConfig_DefaultsAreLocal(t *testing.T) {
	cfg, err := frconfig.FromEnv[config.SocialTraderConfig]()
	require.NoError(t, err)

	require.Equal(t, int64(14601), cfg.ChainID, "Sonic testnet is the default chain")
	require.Equal(t, 3, cfg.IndexerPollSeconds)
	require.Equal(t, uint64(10), cfg.IndexerReorgDepth)
	require.Equal(t, "chat.room.event.published", cfg.QueueChatRoomEventsName)
	require.Equal(t, "mem://chat.room.event.published", cfg.QueueChatRoomEventsURI)
	require.Equal(t, 3600, cfg.NavCardIntervalSeconds)
	require.NoError(t, cfg.Validate(), "local defaults validate")
}

func TestConfig_ValidateRejectsMemQueueWhenDeployed(t *testing.T) {
	cfg, err := frconfig.FromEnv[config.SocialTraderConfig]()
	require.NoError(t, err)

	cfg.ServiceEnvironment = "production"
	cfg.ChatServiceURI = "chat.internal:7000"

	err = cfg.Validate()
	require.Error(t, err)
	require.Contains(t, err.Error(), "QUEUE_CHAT_ROOM_EVENTS_URI")
}

func TestConfig_ValidateRequiresChatURIWhenDeployed(t *testing.T) {
	cfg, err := frconfig.FromEnv[config.SocialTraderConfig]()
	require.NoError(t, err)

	cfg.ServiceEnvironment = "staging"
	cfg.QueueChatRoomEventsURI = "nats://nats:4222/chat.room.event.published"

	err = cfg.Validate()
	require.Error(t, err)
	require.Contains(t, err.Error(), "CHAT_SERVICE_URI")
}

func TestConfig_ValidateRejectsNonPositiveIntervals(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(c *config.SocialTraderConfig)
		want   string
	}{
		{"poll", func(c *config.SocialTraderConfig) { c.IndexerPollSeconds = 0 }, "IndexerPollSeconds"},
		{"reorg", func(c *config.SocialTraderConfig) { c.IndexerReorgDepth = 0 }, "IndexerReorgDepth"},
		{"nav", func(c *config.SocialTraderConfig) { c.NavCardIntervalSeconds = -1 }, "NavCardIntervalSeconds"},
		{"queue name", func(c *config.SocialTraderConfig) { c.QueueChatRoomEventsName = "" }, "QueueChatRoomEventsName"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := frconfig.FromEnv[config.SocialTraderConfig]()
			require.NoError(t, err)
			tc.mutate(&cfg)
			err = cfg.Validate()
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestConfig_ValidateNeverEchoesQueueCredentials(t *testing.T) {
	cfg, err := frconfig.FromEnv[config.SocialTraderConfig]()
	require.NoError(t, err)

	cfg.QueueChatRoomEventsURI = "ftp://user:s3cret@queue.internal:21/chat"

	err = cfg.Validate()
	require.Error(t, err)
	require.Contains(t, err.Error(), "QueueChatRoomEventsURI")
	require.NotContains(t, err.Error(), "s3cret", "credentials must never reach logs")
	require.NotContains(t, err.Error(), cfg.QueueChatRoomEventsURI)
}
