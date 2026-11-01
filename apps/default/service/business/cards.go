package business

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/pitabwire/util"

	"github.com/stawilabs/socialtrader/apps/default/service/chat"
	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/apps/default/service/repository"
)

// shareScale is the StrategyPool price scale: quote per 1e18 base.
var shareScale = new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil)

// Cards builds and posts pool cards into a pool's room.
type Cards struct {
	pools    repository.PoolRepository
	svc      *PoolService
	poster   chat.Poster
	interval time.Duration
	now      func() time.Time
}

// NewCards creates the card poster; interval bounds pool_nav cards per pool.
func NewCards(pools repository.PoolRepository, svc *PoolService, poster chat.Poster, interval time.Duration) *Cards {
	return &Cards{pools: pools, svc: svc, poster: poster, interval: interval, now: time.Now}
}

// SetClock replaces the clock (tests).
func (c *Cards) SetClock(now func() time.Time) { c.now = now }

// PostNav posts a pool_nav card unless one was posted within the interval.
func (c *Cards) PostNav(ctx context.Context, poolAddr string) error {
	pool, err := c.pools.GetByAddress(ctx, poolAddr)
	if err != nil {
		return fmt.Errorf("load pool %s: %w", poolAddr, err)
	}
	if !pool.RoomVerified {
		util.Log(ctx).WithField("pool", pool.Address).Debug("cards -- room binding unverified; nav card skipped")
		return nil
	}
	if pool.LastNavCardAt != nil && c.now().Sub(*pool.LastNavCardAt) < c.interval {
		return nil
	}
	return c.postNav(ctx, pool)
}

// PostNavNow posts a pool_nav card regardless of the interval (leader orders).
func (c *Cards) PostNavNow(ctx context.Context, poolAddr string) error {
	pool, err := c.pools.GetByAddress(ctx, poolAddr)
	if err != nil {
		return fmt.Errorf("load pool %s: %w", poolAddr, err)
	}
	if !pool.RoomVerified {
		util.Log(ctx).WithField("pool", pool.Address).Debug("cards -- room binding unverified; nav card skipped")
		return nil
	}
	return c.postNav(ctx, pool)
}

func (c *Cards) postNav(ctx context.Context, pool *models.Pool) error {
	view, err := c.svc.Get(ctx, pool.Address)
	if err != nil {
		return err
	}
	perf, err := c.svc.Performance(ctx, pool.Address, 0, 0)
	if err != nil {
		return err
	}
	card := NavCard(view, perf)
	if err = c.poster.PostCard(ctx, pool.RoomRef, card); err != nil {
		return err
	}
	if err = c.pools.SetNavCardAt(ctx, pool.Address, c.now()); err != nil {
		util.Log(ctx).WithError(err).WithField("pool", pool.Address).Warn("cards -- could not record nav card time")
	}
	return nil
}

// PostFill posts a pool_fill card for a leader_order event.
func (c *Cards) PostFill(ctx context.Context, event *models.PoolEvent) error {
	pool, err := c.pools.GetByAddress(ctx, event.PoolAddress)
	if err != nil {
		return fmt.Errorf("load pool %s: %w", event.PoolAddress, err)
	}
	if !pool.RoomVerified {
		util.Log(ctx).WithField("pool", pool.Address).Debug("cards -- room binding unverified; fill card skipped")
		return nil
	}
	if !c.svc.IsRecent(ctx, event.Block) {
		util.Log(ctx).WithFields(map[string]any{"pool": pool.Address, "block": event.Block}).
			Debug("cards -- fill is history, not news; card skipped")
		return nil
	}
	return c.poster.PostCard(ctx, pool.RoomRef, FillCard(pool, event))
}

// JoinPromptCard asks a new room member to link a wallet and commit. It
// carries pool-level facts only; the member's own position comes from the
// authenticated GetMembership, never from a room card.
func JoinPromptCard(view PoolView, marketSymbol string) chat.Card {
	addr := common.HexToAddress(view.Pool.Address).Hex()
	fields := map[string]any{
		"pool":             addr,
		"market_symbol":    marketSymbol,
		"nav_per_share":    "0",
		"member_count":     view.MemberCount,
		"suggested_assets": "",
		"deposit_path":     "/v1/pools/" + addr + "/prepare-deposit",
	}
	if view.Nav != nil {
		fields["nav_per_share"] = view.Nav.NavPerShare
	}
	return chat.Card{Kind: chat.KindPoolJoinPrompt, Fields: fields}
}

// LeavePromptCard offers a departing shareholder a prepared redeem. It names
// the pool and the redeem path only: holdings are never posted into a room.
func LeavePromptCard(pool *models.Pool) chat.Card {
	addr := common.HexToAddress(pool.Address).Hex()
	return chat.Card{Kind: chat.KindPoolLeavePrompt, Fields: map[string]any{
		"pool":        addr,
		"room_ref":    pool.RoomRef,
		"redeem_path": "/v1/pools/" + addr + "/prepare-redeem",
	}}
}

// NavCard reports the pool's NAV and return.
func NavCard(view PoolView, perf Performance) chat.Card {
	fields := map[string]any{
		"pool":          common.HexToAddress(view.Pool.Address).Hex(),
		"nav":           "0",
		"nav_per_share": "0",
		"return_bps":    perf.ReturnBps,
		"tier":          view.Tier,
		"as_of_block":   uint64(0),
	}
	if view.Nav != nil {
		fields["nav"], fields["nav_per_share"], fields["as_of_block"] = view.Nav.Nav, view.Nav.NavPerShare, view.Nav.Block
	}
	return chat.Card{Kind: chat.KindPoolNav, Fields: fields}
}

// FillCard reports a leader order from its decoded LeaderOrder payload.
func FillCard(pool *models.Pool, event *models.PoolEvent) chat.Card {
	side := "sell"
	if isBid, _ := event.Payload["isBid"].(bool); isBid {
		side = "buy"
	}
	price := payloadString(event.Payload, "price")
	base := payloadString(event.Payload, "baseAmount")
	quote := "0"
	if p, ok := new(big.Int).SetString(price, 10); ok {
		if b, ok := new(big.Int).SetString(base, 10); ok {
			quote = new(big.Int).Quo(new(big.Int).Mul(p, b), shareScale).String()
		}
	}
	return chat.Card{Kind: chat.KindPoolFill, Fields: map[string]any{
		"pool":         common.HexToAddress(pool.Address).Hex(),
		"side":         side,
		"price":        price,
		"base_amount":  base,
		"quote_amount": quote,
		"tx_hash":      event.TxHash,
		"block":        event.Block,
	}}
}

// NoticeCard is a plain notice about the pool (role changes).
func NoticeCard(pool *models.Pool, text string) chat.Card {
	return chat.Card{Kind: chat.KindPoolNotice, Fields: map[string]any{
		"pool": common.HexToAddress(pool.Address).Hex(),
		"text": text,
	}}
}

func payloadString(payload map[string]any, key string) string {
	switch v := payload[key].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return big.NewFloat(v).Text('f', 0)
	default:
		return "0"
	}
}
