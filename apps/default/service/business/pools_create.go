package business

import (
	"context"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/util"

	"github.com/stawilabs/socialtrader/apps/default/service/chat"
	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/pkg/chain"
)

// Contract bounds PoolFactory enforces; checked here so a bad request never
// costs gas.
const (
	maxPerformanceFeeBps = 2000
	maxSkinBps           = 10_000
)

// CreatePoolRequest is a room's request for a pool.
type CreatePoolRequest struct {
	RoomRef string
	// MarketID is the market path id (S_USDC) or the on-chain bytes32 hex.
	MarketID          string
	PerformanceFeeBps uint32
	MinLeaderSkinBps  uint32
	MaxTvlQuote       string
}

// CreatePoolResult is the new pool.
type CreatePoolResult struct {
	Pool   string
	TxHash string
}

// reservationTTL bounds a room reservation a crashed request left behind; it
// covers waiting for createPool to mine.
const reservationTTL = 2 * time.Minute

// roomCreatorRoles are the chat room roles allowed to bind a pool to a room.
var roomCreatorRoles = map[string]bool{"owner": true, "admin": true}

// roomRefPattern is chat's room id shape; a room_ref is normalised to it once
// and that single value is verified, sent on chain and stored, so two
// spellings can never name one room.
var roomRefPattern = regexp.MustCompile(`^[0-9a-z_-]{3,40}$`)

// canonicalRoomRef trims the ref and requires chat's room id shape.
func canonicalRoomRef(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if !roomRefPattern.MatchString(ref) {
		return "", fmt.Errorf("%w: room_ref must match %s", ErrValidation, roomRefPattern.String())
	}
	return ref, nil
}

// SetChat gives CreatePool the chat client that verifies the caller runs the
// room; nil (no chat) leaves room bindings unverifiable and CreatePool
// disabled.
func (s *PoolService) SetChat(poster chat.Poster) { s.chat = poster }

// SetCreator enables CreatePool with the service's pool-creator key; nil
// (no POOL_CREATOR_KEY_FILE) leaves the RPC disabled.
func (s *PoolService) SetCreator(c chain.PoolCreator) { s.creator = c }

// CanCreatePools reports whether the deployment holds a pool-creator key.
func (s *PoolService) CanCreatePools() bool { return s.creator != nil }

// CreatePool creates a pool for the caller's room with the service's
// pool-creator key. The leader is the caller's linked wallet.
func (s *PoolService) CreatePool(ctx context.Context, profileID string, req CreatePoolRequest) (CreatePoolResult, error) {
	if profileID == "" {
		return CreatePoolResult{}, fmt.Errorf("%w: a profile is required to create a pool", ErrUnauthenticated)
	}
	if s.creator == nil {
		return CreatePoolResult{}, fmt.Errorf("%w: pool creation is disabled on this deployment", ErrFailedPrecondition)
	}
	roomRef, err := canonicalRoomRef(req.RoomRef)
	if err != nil {
		return CreatePoolResult{}, err
	}
	req.RoomRef = roomRef
	params, err := s.createPoolParams(ctx, req)
	if err != nil {
		return CreatePoolResult{}, err
	}
	link, err := s.repos.Links.GetByProfile(ctx, profileID)
	if err != nil {
		if data.ErrorIsNoRows(err) {
			return CreatePoolResult{}, fmt.Errorf("%w: link a wallet before creating a pool", ErrFailedPrecondition)
		}
		return CreatePoolResult{}, fmt.Errorf("load wallet link: %w", err)
	}
	params.Leader = common.HexToAddress(link.Wallet)

	if err = s.verifyRoomBinding(ctx, roomRef, profileID); err != nil {
		return CreatePoolResult{}, err
	}

	// Hold the room in the database before anything is sent: two concurrent
	// requests for one room cannot both pass the duplicate check.
	reserved, err := s.repos.Reservations.Reserve(ctx, roomRef, profileID, reservationTTL)
	if err != nil {
		return CreatePoolResult{}, fmt.Errorf("reserve room: %w", err)
	}
	if !reserved {
		return CreatePoolResult{}, fmt.Errorf("%w: a pool is being created for room %s", ErrAlreadyExists, roomRef)
	}
	release := func() {
		if rerr := s.repos.Reservations.Release(ctx, roomRef); rerr != nil {
			util.Log(ctx).WithError(rerr).WithField("room_ref", roomRef).Warn("pools -- could not release room reservation")
		}
	}

	if _, err = s.repos.Pools.GetByRoomRef(ctx, roomRef); err == nil {
		release()
		return CreatePoolResult{}, fmt.Errorf("%w: room %s already has a pool", ErrAlreadyExists, roomRef)
	} else if !data.ErrorIsNoRows(err) {
		release()
		return CreatePoolResult{}, fmt.Errorf("load pool by room: %w", err)
	}

	res, err := s.creator.CreatePool(ctx, params)
	if err != nil {
		release()
		return CreatePoolResult{}, fmt.Errorf("%w: create pool: %w", ErrChainUnavailable, err)
	}
	// From here the pool row carries the room; the reservation has done its job.
	defer release()
	// Record the pool now so the room can use it before the indexer catches
	// up; the indexer's upsert of the same address is idempotent.
	pool := &models.Pool{
		Address:           res.Pool.Hex(),
		MarketID:          common.Hash(params.MarketID).Hex(),
		Leader:            params.Leader.Hex(),
		RoomRef:           roomRef,
		PerformanceFeeBps: params.PerformanceFeeBps,
		MinLeaderSkinBps:  params.MinLeaderSkinBps,
		MaxTvlQuote:       params.MaxTvlQuote.String(),
		CreatedBlock:      res.Block,
		RoomVerified:      true,
	}
	if err = s.repos.Pools.Upsert(ctx, pool); err != nil {
		util.Log(ctx).WithError(err).WithField("pool", res.Pool.Hex()).
			Warn("pools -- created on chain but not recorded; the indexer will pick it up")
	} else if err = s.repos.Pools.SetRoomVerified(ctx, pool.Address, true); err != nil {
		// Upsert never touches room_verified, so a row the indexer inserted
		// first is verified here.
		util.Log(ctx).WithError(err).WithField("pool", res.Pool.Hex()).Warn("pools -- could not mark room verified")
	}
	return CreatePoolResult{Pool: res.Pool.Hex(), TxHash: res.TxHash.Hex()}, nil
}

// verifyRoomBinding requires the caller to be an owner or admin of the chat
// room the pool is bound to; without chat the binding cannot be verified.
func (s *PoolService) verifyRoomBinding(ctx context.Context, roomRef, profileID string) error {
	if s.chat == nil {
		return fmt.Errorf("%w: room bindings cannot be verified without chat", ErrFailedPrecondition)
	}
	roles, err := s.chat.RoomRoles(ctx, roomRef, profileID)
	if err != nil {
		return fmt.Errorf("%w: room roles: %w", ErrChainUnavailable, err)
	}
	for _, r := range roles {
		if roomCreatorRoles[strings.ToLower(r)] {
			return nil
		}
	}
	return fmt.Errorf("%w: only an owner or admin of room %s may bind a pool to it", ErrPermissionDenied, roomRef)
}

func (s *PoolService) createPoolParams(ctx context.Context, req CreatePoolRequest) (chain.CreatePoolParams, error) {
	var p chain.CreatePoolParams
	if req.PerformanceFeeBps > maxPerformanceFeeBps {
		return p, fmt.Errorf("%w: performance_fee_bps must be at most %d", ErrValidation, maxPerformanceFeeBps)
	}
	if req.MinLeaderSkinBps > maxSkinBps {
		return p, fmt.Errorf("%w: min_leader_skin_bps must be at most %d", ErrValidation, maxSkinBps)
	}
	maxTvl := big.NewInt(0)
	if strings.TrimSpace(req.MaxTvlQuote) != "" {
		v, ok := new(big.Int).SetString(strings.TrimSpace(req.MaxTvlQuote), 10)
		if !ok || v.Sign() < 0 {
			return p, fmt.Errorf("%w: max_tvl_quote must be a non-negative decimal integer", ErrValidation)
		}
		maxTvl = v
	}
	marketID, err := s.resolveMarketID(ctx, req.MarketID)
	if err != nil {
		return p, err
	}
	p.MarketID = marketID
	p.PerformanceFeeBps = uint16(req.PerformanceFeeBps)
	p.MinLeaderSkinBps = uint16(req.MinLeaderSkinBps)
	p.MaxTvlQuote = maxTvl
	p.RoomRef = req.RoomRef
	return p, nil
}

// resolveMarketID accepts a market path id or the on-chain bytes32 hex and
// returns the bytes32 of a listed market.
func (s *PoolService) resolveMarketID(ctx context.Context, ref string) ([32]byte, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return [32]byte{}, fmt.Errorf("%w: market_id is required", ErrValidation)
	}
	if m, err := s.markets.Get(ctx, ref); err == nil && m.MarketID != "" {
		return common.HexToHash(m.MarketID), nil
	}
	if len(ref) == 66 && strings.HasPrefix(ref, "0x") {
		list, err := s.markets.List(ctx)
		if err != nil {
			return [32]byte{}, fmt.Errorf("list markets: %w", err)
		}
		for _, m := range list {
			if strings.EqualFold(m.MarketID, ref) {
				return common.HexToHash(m.MarketID), nil
			}
		}
	}
	return [32]byte{}, fmt.Errorf("%w: market %s", ErrNotFound, ref)
}
