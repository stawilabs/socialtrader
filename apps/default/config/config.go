//nolint:golines // Env-tagged config structs intentionally keep long single-line struct tags.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/pitabwire/frame/v3/config"
)

// SocialTraderConfig is the socialtrader service configuration: Frame's
// defaults plus the chain, chat and queue settings this service adds.
type SocialTraderConfig struct {
	config.ConfigurationDefault

	// Chain access is read-only (eth_call, eth_getLogs) plus calldata
	// preparation; the service never holds a key.
	ChainRPCURL        string `envDefault:"http://127.0.0.1:8545" env:"CHAIN_RPC_URL"`
	ChainID            int64  `envDefault:"14601"                 env:"CHAIN_ID"`
	AddressesFile      string `envDefault:""                      env:"ADDRESSES_FILE"`
	IndexerPollSeconds int    `envDefault:"3"                     env:"INDEXER_POLL_SECONDS"`
	IndexerReorgDepth  uint64 `envDefault:"10"                    env:"INDEXER_REORG_DEPTH"`

	// Chat is where pool cards are posted (ChatService.SendEvent as the
	// service principal). Empty disables posting (development).
	ChatServiceURI                   string `envDefault:""                          env:"CHAT_SERVICE_URI"`
	ChatServiceWorkloadAPITargetPath string `envDefault:"/ns/stawi/sa/service-chat" env:"CHAT_SERVICE_WORKLOAD_API_TARGET_PATH"`

	// Chat's durable room-fact stream (chat.room.event.published) that the
	// chat link consumes for membership changes.
	QueueChatRoomEventsName string `envDefault:"chat.room.event.published"       env:"QUEUE_CHAT_ROOM_EVENTS_NAME"`
	QueueChatRoomEventsURI  string `envDefault:"mem://chat.room.event.published" env:"QUEUE_CHAT_ROOM_EVENTS_URI"`

	// Edge: proxies whose X-Forwarded-For is trusted, and the exact CORS
	// origin allowlist (comma separated; "*" alone allows every origin).
	TrustedProxyCIDRs string `envDefault:"" env:"TRUSTED_PROXY_CIDRS"`
	CORSOrigins       string `envDefault:"" env:"CORS_ORIGINS"`

	// NavCardIntervalSeconds bounds pool_nav cards to one per pool per interval.
	NavCardIntervalSeconds int `envDefault:"3600" env:"NAV_CARD_INTERVAL_SECONDS"`
}

// Validate checks that the configuration is valid.
// Returns an error if any validation fails.
func (c *SocialTraderConfig) Validate() error {
	var errs []error

	errs = append(errs, c.validateChain()...)
	errs = append(errs, c.validateQueues()...)
	errs = append(errs, c.validateDeployed()...)

	return errors.Join(errs...)
}

func (c *SocialTraderConfig) validateChain() []error {
	var errs []error
	if c.ChainRPCURL == "" {
		errs = append(errs, errors.New("CHAIN_RPC_URL cannot be empty"))
	}
	if c.ChainID <= 0 {
		errs = append(errs, errors.New("ChainID must be > 0"))
	}
	errs = append(errs, validatePositiveInt(c.IndexerPollSeconds, "IndexerPollSeconds"))
	if c.IndexerReorgDepth == 0 {
		errs = append(errs, errors.New("IndexerReorgDepth must be > 0"))
	}
	errs = append(errs, validatePositiveInt(c.NavCardIntervalSeconds, "NavCardIntervalSeconds"))
	return errs
}

func (c *SocialTraderConfig) validateQueues() []error {
	var errs []error
	if c.QueueChatRoomEventsName == "" {
		errs = append(errs, errors.New("QueueChatRoomEventsName cannot be empty"))
	}
	if err := validateQueueURI(c.QueueChatRoomEventsURI, "QueueChatRoomEventsURI"); err != nil {
		errs = append(errs, err)
	}
	return errs
}

// isDeployed reports whether the service runs in a shared environment, where
// the chat link must be wired to real chat and durable queues.
func (c *SocialTraderConfig) isDeployed() bool {
	switch strings.ToLower(c.Environment()) {
	case "staging", "production", "prod":
		return true
	default:
		return false
	}
}

func (c *SocialTraderConfig) validateDeployed() []error {
	if !c.isDeployed() || c.DoDatabaseMigrate() {
		return nil
	}
	var errs []error
	if c.ChatServiceURI == "" {
		errs = append(errs, errors.New("CHAT_SERVICE_URI is required in staging and production"))
	}
	if strings.HasPrefix(c.QueueChatRoomEventsURI, "mem://") {
		errs = append(errs, errors.New("QUEUE_CHAT_ROOM_EVENTS_URI must be a durable subscription to chat's "+
			"room facts in staging and production, not mem://"))
	}
	return errs
}

func validatePositiveInt(value int, name string) error {
	if value > 0 {
		return nil
	}
	return fmt.Errorf("%s must be > 0", name)
}

// validateQueueURI checks that a queue URI has a valid scheme.
func validateQueueURI(uri, name string) error {
	if uri == "" {
		return fmt.Errorf("%s cannot be empty", name)
	}

	validSchemes := []string{"mem://", "redis://", "amqp://", "nats://", "kafka://", "gcppubsub://"}
	for _, scheme := range validSchemes {
		if strings.HasPrefix(uri, scheme) {
			return nil
		}
	}

	return fmt.Errorf("%s has invalid scheme (must be one of: %s): %s",
		name, strings.Join(validSchemes, ", "), redactURI(uri))
}

// redactURI returns the URI with any userinfo password masked, so a queue URI
// carrying credentials never reaches an error message or a log. An unparsable
// value is reported by its scheme alone.
func redactURI(uri string) string {
	u, err := url.Parse(uri)
	if err != nil {
		scheme, _, _ := strings.Cut(uri, "://")
		return scheme + "://<unparsable>"
	}
	return u.Redacted()
}
