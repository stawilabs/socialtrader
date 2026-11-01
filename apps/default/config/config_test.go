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
	require.Equal(t, "http://localhost:18081", cfg.PublicOrigin)
	domain, uri, err := cfg.SIWEOrigin()
	require.NoError(t, err)
	require.Equal(t, "localhost:18081", domain)
	require.Equal(t, "http://localhost:18081", uri)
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

func TestConfig_PublicOriginMustBeAnAbsoluteURL(t *testing.T) {
	cfg, err := frconfig.FromEnv[config.SocialTraderConfig]()
	require.NoError(t, err)
	cfg.PublicOrigin = "socialtrader.stawi.org"
	err = cfg.Validate()
	require.Error(t, err)
	require.Contains(t, err.Error(), "PUBLIC_ORIGIN")

	cfg.PublicOrigin = "https://socialtrader.stawi.org/"
	require.NoError(t, cfg.Validate())
	domain, uri, err := cfg.SIWEOrigin()
	require.NoError(t, err)
	require.Equal(t, "socialtrader.stawi.org", domain)
	require.Equal(t, "https://socialtrader.stawi.org", uri, "no trailing slash in the SIWE URI")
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
	tests := []struct {
		name string
		uri  string
	}{
		{"unsupported scheme with credentials", "ftp://user:s3cret@queue.internal:21/chat?x=1"},
		{"malformed scheme", "redis:/user:s3cret@host:6379/0?x=1"},
		{"no scheme", "user:s3cret@host:6379/0?x=1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := frconfig.FromEnv[config.SocialTraderConfig]()
			require.NoError(t, err)
			cfg.QueueChatRoomEventsURI = tc.uri

			err = cfg.Validate()
			require.Error(t, err)
			msg := err.Error()
			require.Contains(t, msg, "QueueChatRoomEventsURI")
			for _, secret := range []string{"user", "s3cret", "queue.internal", "host", "6379", "x=1", "/chat", "/0"} {
				require.NotContains(t, msg, secret, "error must not echo userinfo, host, path or query")
			}
		})
	}
}

func TestConfig_ValidateAcceptsSupportedSchemeWithCredentials(t *testing.T) {
	cfg, err := frconfig.FromEnv[config.SocialTraderConfig]()
	require.NoError(t, err)
	cfg.QueueChatRoomEventsURI = "redis://user:secret@host:6379/0?x=1"
	require.NoError(t, cfg.Validate())
}
