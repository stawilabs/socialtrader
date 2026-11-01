package models

import (
	"time"

	"github.com/pitabwire/frame/v3/data"
)

// Pool is a StrategyPool the indexer saw created. Address is stored lowercase.
type Pool struct {
	data.BaseModel
	Address  string `gorm:"type:varchar(42);uniqueIndex:idx_pool_address"`
	MarketID string `gorm:"type:varchar(66);index"`
	Leader   string `gorm:"type:varchar(42);index"`
	// RoomRef is the chat room the pool is bound to; unique per room (partial
	// index in the SQL migration, so pools discovered without a ref do not
	// collide).
	RoomRef           string `gorm:"type:varchar(120);index"`
	PerformanceFeeBps uint16
	MinLeaderSkinBps  uint16
	MaxTvlQuote       string `gorm:"type:varchar(80)"`
	Paused            bool
	CreatedBlock      uint64
	// CreatedLogIndex orders pools created in the same block.
	CreatedLogIndex uint
	// RoomVerified is true only when the service itself bound the pool to
	// RoomRef after checking that the creator ran the room. Pools the indexer
	// discovers on chain stay unverified and get no cards.
	RoomVerified bool
	// Orphaned is set when a reorg removed the pool's creation; the row is
	// kept (so RoomVerified survives a re-index) but not served until the
	// pool is seen on chain again.
	Orphaned bool `gorm:"index"`
	// LastNavCardAt is when the last pool_nav card was posted; the card
	// poster bounds cards to one per NavCardIntervalSeconds.
	LastNavCardAt *time.Time
}

// TableName returns the database table name for Pool.
func (*Pool) TableName() string { return "pools" }

// PoolMembership is one wallet's shares in a pool as of LastBlock.
type PoolMembership struct {
	data.BaseModel
	PoolAddress    string `gorm:"type:varchar(42);uniqueIndex:idx_pool_membership,priority:1"`
	Wallet         string `gorm:"type:varchar(42);uniqueIndex:idx_pool_membership,priority:2"`
	Shares         string `gorm:"type:varchar(80)"`
	QueuedShares   string `gorm:"type:varchar(80)"`
	CostBasisQuote string `gorm:"type:varchar(80)"`
	LastBlock      uint64
}

// TableName returns the database table name for PoolMembership.
func (*PoolMembership) TableName() string { return "pool_memberships" }

// Pool event kinds, as the indexer names decoded IStrategyPool events.
const (
	PoolEventCreated         = "created"
	PoolEventDeposited       = "deposited"
	PoolEventRedeemed        = "redeemed"
	PoolEventRedeemQueued    = "redeem_queued"
	PoolEventRedeemCancelled = "redeem_cancelled"
	PoolEventLeaderOrder     = "leader_order"
	PoolEventFeePaid         = "fee_paid"
	PoolEventPaused          = "paused"
	PoolEventLeaderReplaced  = "leader_replaced"
	PoolEventMaxTvlSet       = "max_tvl_set"
	PoolEventFeeSet          = "fee_set"
	PoolEventMarkUpdated     = "mark_updated"
)

// PoolEvent is a decoded pool log. EventKey is the log's identity on chain,
// chain_id:tx_hash:log_index, so a log seen twice is recorded once.
type PoolEvent struct {
	data.BaseModel
	EventKey    string `gorm:"type:varchar(120);uniqueIndex:idx_pool_event_key"`
	PoolAddress string `gorm:"type:varchar(42);index:idx_pool_event_pool_block,priority:1"`
	Kind        string `gorm:"type:varchar(32);index"`
	Block       uint64 `gorm:"index:idx_pool_event_pool_block,priority:2;index:idx_pool_event_block"`
	BlockHash   string `gorm:"type:varchar(66)"`
	TxHash      string `gorm:"type:varchar(66)"`
	LogIndex    uint
	Payload     data.JSONMap
	At          time.Time
}

// TableName returns the database table name for PoolEvent.
func (*PoolEvent) TableName() string { return "pool_events" }

// NavSnapshot is a pool's NAV at a block that touched it (plus hourly).
type NavSnapshot struct {
	data.BaseModel
	PoolAddress string `gorm:"type:varchar(42);uniqueIndex:idx_nav_pool_block,priority:1"`
	Block       uint64 `gorm:"uniqueIndex:idx_nav_pool_block,priority:2;index:idx_nav_block"`
	BlockHash   string `gorm:"type:varchar(66)"`
	NavPerShare string `gorm:"type:varchar(80)"`
	Nav         string `gorm:"type:varchar(80)"`
	TotalShares string `gorm:"type:varchar(80)"`
	// QueuedShares are the shares waiting in the redeem queue at Block.
	QueuedShares string `gorm:"type:varchar(80)"`
	// Mark is the pool's bounded mark price at Block.
	Mark string `gorm:"type:varchar(80)"`
	At   time.Time
}

// TableName returns the database table name for NavSnapshot.
func (*NavSnapshot) TableName() string { return "nav_snapshots" }

// Fill is one OrderMatched log from any book, keyed like a PoolEvent.
type Fill struct {
	data.BaseModel
	EventKey    string `gorm:"type:varchar(120);uniqueIndex:idx_fill_key"`
	MarketID    string `gorm:"type:varchar(66);index"`
	FillID      string `gorm:"type:varchar(80)"`
	Maker       string `gorm:"type:varchar(42);index"`
	Taker       string `gorm:"type:varchar(42);index"`
	TakerIsBuy  bool
	Price       string `gorm:"type:varchar(80)"`
	BaseAmount  string `gorm:"type:varchar(80)"`
	QuoteAmount string `gorm:"type:varchar(80)"`
	TakerFee    string `gorm:"type:varchar(80)"`
	MakerFee    string `gorm:"type:varchar(80)"`
	Block       uint64 `gorm:"index"`
	BlockHash   string `gorm:"type:varchar(66)"`
	TxHash      string `gorm:"type:varchar(66)"`
}

// TableName returns the database table name for Fill.
func (*Fill) TableName() string { return "fills" }

// IndexCursor is where an indexer stream last stopped: the block and its hash,
// so a reorg at that height is detected on the next poll.
type IndexCursor struct {
	data.BaseModel
	Name      string `gorm:"type:varchar(64);uniqueIndex:idx_index_cursor_name"`
	Block     uint64
	BlockHash string `gorm:"type:varchar(66)"`
}

// TableName returns the database table name for IndexCursor.
func (*IndexCursor) TableName() string { return "index_cursors" }
