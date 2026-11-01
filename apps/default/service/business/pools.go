package business

import (
	"context"
	"fmt"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/frame/v3/security"

	"github.com/stawilabs/socialtrader/apps/default/service/chat"
	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/apps/default/service/repository"
	"github.com/stawilabs/socialtrader/pkg/chain"
)

// FormulaVersion names how pool performance is derived; it changes when the
// formula does so clients can tell series apart.
const FormulaVersion = "pool-nav-v1"

const bpsScale = 10_000

// HeadSource reports the chain head; any BookReader or chain.Backend works.
type HeadSource interface {
	BlockNumber(ctx context.Context) (uint64, error)
}

// PoolRepos are the repositories the pool service reads.
type PoolRepos struct {
	Pools        repository.PoolRepository
	Memberships  repository.PoolMembershipRepository
	Navs         repository.NavSnapshotRepository
	Links        repository.WalletLinkRepository
	Reservations repository.RoomReservationRepository
}

// PoolView is a pool with its latest NAV and verification tier.
type PoolView struct {
	Pool        *models.Pool
	Nav         *models.NavSnapshot
	MemberCount int64
	Head        uint64
	Tier        string
}

// MembershipView is a wallet's position in a pool.
type MembershipView struct {
	Pool         string
	Wallet       string
	Shares       string
	ShareBps     string
	ValueQuote   string
	QueuedShares string
	// PreviewAssets and PreviewFee are StrategyPool.previewRedeem for the full
	// share balance at the latest block; empty without shares or a reader.
	PreviewAssets string
	PreviewFee    string
}

// Performance is a pool's NAV series with the derived return and drawdown.
type Performance struct {
	Series         []*models.NavSnapshot
	ReturnBps      string
	MaxDrawdownBps string
	AsOfBlock      uint64
	Tier           string
	FormulaVersion string
}

// PoolService reads indexed pools and prepares pool calldata.
type PoolService struct {
	repos      PoolRepos
	markets    MarketCatalog
	preparer   *chain.Preparer
	head       HeadSource
	reorgDepth uint64
	creator    chain.PoolCreator
	chat       chat.Poster
	reader     *chain.PoolReader
	erc20      *chain.ERC20Reader
}

// SetPoolReader enables live previewRedeem figures in Membership.
func (s *PoolService) SetPoolReader(r *chain.PoolReader) { s.reader = r }

// SetERC20Reader enables the allowance gate in PrepareDeposit.
func (s *PoolService) SetERC20Reader(r *chain.ERC20Reader) { s.erc20 = r }

// NewPoolService creates the pool service. head may be nil (everything is
// then indexed, never finalized).
func NewPoolService(
	repos PoolRepos, markets MarketCatalog, preparer *chain.Preparer, head HeadSource, reorgDepth uint64,
) *PoolService {
	if reorgDepth == 0 {
		reorgDepth = 10
	}
	return &PoolService{repos: repos, markets: markets, preparer: preparer, head: head, reorgDepth: reorgDepth}
}

// List returns every pool with its latest NAV.
func (s *PoolService) List(ctx context.Context) ([]PoolView, error) {
	pools, err := s.repos.Pools.ListActive(ctx)
	if err != nil {
		return nil, fmt.Errorf("list pools: %w", err)
	}
	head := s.headBlock(ctx)
	out := make([]PoolView, 0, len(pools))
	for _, p := range pools {
		view, verr := s.view(ctx, p, head)
		if verr != nil {
			return nil, verr
		}
		out = append(out, view)
	}
	return out, nil
}

// Get returns a pool by address or room reference.
func (s *PoolService) Get(ctx context.Context, ref string) (PoolView, error) {
	pool, err := s.lookup(ctx, ref)
	if err != nil {
		return PoolView{}, err
	}
	return s.view(ctx, pool, s.headBlock(ctx))
}

// Membership returns a wallet's position; a wallet without shares is an
// empty membership of an existing pool.
func (s *PoolService) Membership(ctx context.Context, ref, wallet string) (MembershipView, error) {
	if !common.IsHexAddress(wallet) {
		return MembershipView{}, fmt.Errorf("%w: wallet must be a 0x-prefixed 20-byte hex address", ErrValidation)
	}
	pool, err := s.lookup(ctx, ref)
	if err != nil {
		return MembershipView{}, err
	}
	view := MembershipView{Pool: common.HexToAddress(pool.Address).Hex(), Wallet: common.HexToAddress(wallet).Hex(),
		Shares: "0", ShareBps: "0", ValueQuote: "0", QueuedShares: "0"}
	m, err := s.repos.Memberships.Get(ctx, pool.Address, wallet)
	if err != nil {
		if data.ErrorIsNoRows(err) {
			return view, nil
		}
		return MembershipView{}, fmt.Errorf("load membership: %w", err)
	}
	view.Shares, view.QueuedShares = orZero(m.Shares), orZero(m.QueuedShares)
	nav, err := s.latestNav(ctx, pool.Address)
	if err != nil {
		return MembershipView{}, err
	}
	shares := bigOrZero(m.Shares)
	if nav != nil {
		total, navTotal := bigOrZero(nav.TotalShares), bigOrZero(nav.Nav)
		if total.Sign() > 0 {
			view.ShareBps = new(big.Int).Div(new(big.Int).Mul(shares, big.NewInt(bpsScale)), total).String()
			view.ValueQuote = new(big.Int).Div(new(big.Int).Mul(shares, navTotal), total).String()
		}
	}
	if s.reader != nil && shares.Sign() > 0 {
		assets, fee, perr := s.reader.PreviewRedeem(ctx, common.HexToAddress(pool.Address), shares, nil)
		if perr != nil {
			return MembershipView{}, fmt.Errorf("%w: preview redeem: %w", ErrChainUnavailable, perr)
		}
		view.PreviewAssets, view.PreviewFee = assets.String(), fee.String()
	}
	return view, nil
}

// Performance returns the NAV series from fromBlock (at most limit points)
// with return and max drawdown in basis points.
func (s *PoolService) Performance(ctx context.Context, ref string, fromBlock uint64, limit int) (Performance, error) {
	pool, err := s.lookup(ctx, ref)
	if err != nil {
		return Performance{}, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	series, err := s.repos.Navs.Series(ctx, pool.Address, fromBlock, limit)
	if err != nil {
		return Performance{}, fmt.Errorf("nav series: %w", err)
	}
	ret, dd := ComputePerformance(series)
	perf := Performance{Series: series, ReturnBps: ret, MaxDrawdownBps: dd, FormulaVersion: FormulaVersion,
		Tier: TierIndexed}
	if len(series) > 0 {
		perf.AsOfBlock = series[len(series)-1].Block
		perf.Tier = s.tier(ctx, perf.AsOfBlock, s.headBlock(ctx))
	}
	return perf, nil
}

// ComputePerformance derives return and max drawdown (basis points) from a
// NAV-per-share series. return = (last - first) * 1e4 / first; drawdown is
// the largest peak-to-trough fall. An empty, single-point or zero-start
// series is flat.
func ComputePerformance(series []*models.NavSnapshot) (returnBps, maxDrawdownBps string) {
	if len(series) < 2 {
		return "0", "0"
	}
	first := bigOrZero(series[0].NavPerShare)
	if first.Sign() <= 0 {
		return "0", "0"
	}
	last := bigOrZero(series[len(series)-1].NavPerShare)
	ret := new(big.Int).Mul(new(big.Int).Sub(last, first), big.NewInt(bpsScale))
	ret.Quo(ret, first)

	peak := new(big.Int).Set(first)
	maxDD := big.NewInt(0)
	for _, p := range series[1:] {
		v := bigOrZero(p.NavPerShare)
		if v.Cmp(peak) > 0 {
			peak = v
			continue
		}
		if peak.Sign() == 0 {
			continue
		}
		dd := new(big.Int).Mul(new(big.Int).Sub(peak, v), big.NewInt(bpsScale))
		dd.Quo(dd, peak)
		if dd.Cmp(maxDD) > 0 {
			maxDD = dd
		}
	}
	return ret.String(), maxDD.String()
}

// PrepareDeposit prepares a deposit into a known pool; minShares is the
// slippage floor (empty = 0).
func (s *PoolService) PrepareDeposit(
	ctx context.Context, ref, assets, receiver, minShares string, permit *chain.Permit, owner string,
) (chain.PreparedTx, error) {
	pool, err := s.lookup(ctx, ref)
	if err != nil {
		return chain.PreparedTx{}, err
	}
	if owner != "" && !common.IsHexAddress(owner) {
		return chain.PreparedTx{}, fmt.Errorf("%w: owner must be a 0x-prefixed 20-byte hex address", ErrValidation)
	}
	tx, err := s.preparer.PoolDeposit(pool.Address, assets, receiver, minShares, permit)
	if err != nil {
		return chain.PreparedTx{}, fmt.Errorf("%w: %w", ErrValidation, err)
	}
	if owner != "" && permit == nil {
		if err := s.checkAllowance(ctx, pool, owner, assets); err != nil {
			return chain.PreparedTx{}, err
		}
	}
	return tx, nil
}

// checkAllowance refuses to prepare a deposit the pool could not pull: the
// owner's allowance to the pool on the quote token must cover assets. The
// caller sends the approval first (PrepareDepositApproval) and retries once
// it is mined.
func (s *PoolService) checkAllowance(ctx context.Context, pool *models.Pool, owner, assets string) error {
	if s.erc20 == nil {
		return fmt.Errorf("%w: allowance reader not configured", ErrChainUnavailable)
	}
	m, err := s.market(ctx, pool)
	if err != nil {
		return err
	}
	need, ok := new(big.Int).SetString(assets, 10)
	if !ok {
		return fmt.Errorf("%w: assets must be a decimal integer", ErrValidation)
	}
	have, err := s.erc20.Allowance(ctx, m.Quote, owner, pool.Address)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrChainUnavailable, err)
	}
	if have.Cmp(need) < 0 {
		return fmt.Errorf("%w: allowance %s %s is below the %s committed; approve the pool first and retry once that transaction is mined",
			ErrFailedPrecondition, have, m.QuoteSymbol, need)
	}
	return nil
}

// PrepareDepositApproval prepares quote.approve(pool, assets): the one
// transaction a member sends before their first deposit (or any deposit
// larger than what they approved before).
func (s *PoolService) PrepareDepositApproval(ctx context.Context, ref, assets string) (chain.PreparedTx, error) {
	pool, err := s.lookup(ctx, ref)
	if err != nil {
		return chain.PreparedTx{}, err
	}
	m, err := s.market(ctx, pool)
	if err != nil {
		return chain.PreparedTx{}, err
	}
	tx, err := s.preparer.ERC20Approve(m.Quote, pool.Address, assets)
	if err != nil {
		return chain.PreparedTx{}, fmt.Errorf("%w: %w", ErrValidation, err)
	}
	tx.Description = fmt.Sprintf("Approve pool %s to pull %s %s", pool.RoomRef, assets, m.QuoteSymbol)
	return tx, nil
}

// PrepareRedeem prepares a redeem from a known pool; minAssets is the
// slippage floor (empty = 0).
func (s *PoolService) PrepareRedeem(ctx context.Context, ref, shares, receiver, minAssets string) (chain.PreparedTx, error) {
	pool, err := s.lookup(ctx, ref)
	if err != nil {
		return chain.PreparedTx{}, err
	}
	tx, err := s.preparer.PoolRedeem(pool.Address, shares, receiver, minAssets)
	if err != nil {
		return chain.PreparedTx{}, fmt.Errorf("%w: %w", ErrValidation, err)
	}
	return tx, nil
}

// PrepareLeaderOrder prepares a leader-only pool call. When the caller is
// authenticated and has a linked wallet, it must be the pool's leader;
// anonymous or unlinked callers are allowed because the contract enforces
// onlyLeader.
func (s *PoolService) PrepareLeaderOrder(
	ctx context.Context, ref string, kind chain.LeaderOrderKind, args chain.LeaderOrderArgs,
) (chain.PreparedTx, error) {
	pool, err := s.lookup(ctx, ref)
	if err != nil {
		return chain.PreparedTx{}, err
	}
	if profileID := security.ClaimsFromContext(ctx).GetProfileID(); profileID != "" && !kind.IsPermissionless() {
		link, lerr := s.repos.Links.GetByProfile(ctx, profileID)
		if lerr != nil && !data.ErrorIsNoRows(lerr) {
			return chain.PreparedTx{}, fmt.Errorf("load wallet link: %w", lerr)
		}
		if link != nil && !strings.EqualFold(link.Wallet, pool.Leader) {
			return chain.PreparedTx{}, fmt.Errorf("%w: the linked wallet is not the pool's leader", ErrPermissionDenied)
		}
	}
	if args.Token == "" && kind == chain.LeaderOrderClaim {
		args.Token = s.quoteToken(ctx, pool)
	}
	tx, err := s.preparer.PoolLeaderOrder(pool.Address, kind, args)
	if err != nil {
		return chain.PreparedTx{}, fmt.Errorf("%w: %w", ErrValidation, err)
	}
	return tx, nil
}

// quoteToken resolves the pool market's quote token for claim defaults.
func (s *PoolService) quoteToken(ctx context.Context, pool *models.Pool) string {
	m, err := s.market(ctx, pool)
	if err != nil {
		return ""
	}
	return m.Quote
}

// market resolves the catalog market a pool trades.
func (s *PoolService) market(ctx context.Context, pool *models.Pool) (*models.Market, error) {
	list, err := s.markets.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrChainUnavailable, err)
	}
	for _, m := range list {
		if strings.EqualFold(m.MarketID, pool.MarketID) {
			return m, nil
		}
	}
	return nil, fmt.Errorf("%w: market for pool %s", ErrNotFound, pool.Address)
}

// lookup finds a pool by address or room reference.
func (s *PoolService) lookup(ctx context.Context, ref string) (*models.Pool, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, fmt.Errorf("%w: pool is required", ErrValidation)
	}
	var (
		pool *models.Pool
		err  error
	)
	if common.IsHexAddress(ref) {
		pool, err = s.repos.Pools.GetByAddress(ctx, ref)
	} else {
		pool, err = s.repos.Pools.GetByRoomRef(ctx, ref)
	}
	if err != nil {
		if data.ErrorIsNoRows(err) {
			return nil, fmt.Errorf("%w: pool %s", ErrNotFound, ref)
		}
		return nil, fmt.Errorf("load pool %s: %w", ref, err)
	}
	return pool, nil
}

func (s *PoolService) view(ctx context.Context, pool *models.Pool, head uint64) (PoolView, error) {
	nav, err := s.latestNav(ctx, pool.Address)
	if err != nil {
		return PoolView{}, err
	}
	count, err := s.repos.Memberships.CountHolders(ctx, pool.Address)
	if err != nil {
		return PoolView{}, fmt.Errorf("count holders: %w", err)
	}
	view := PoolView{Pool: pool, Nav: nav, MemberCount: count, Head: head, Tier: TierIndexed}
	if nav != nil {
		view.Tier = s.tier(ctx, nav.Block, head)
	}
	return view, nil
}

func (s *PoolService) latestNav(ctx context.Context, pool string) (*models.NavSnapshot, error) {
	nav, err := s.repos.Navs.Latest(ctx, pool)
	if err != nil {
		if data.ErrorIsNoRows(err) {
			return nil, nil //nolint:nilnil // no snapshot yet is a valid state
		}
		return nil, fmt.Errorf("latest nav: %w", err)
	}
	return nav, nil
}

// headBlock reads the chain head; 0 when unavailable, which keeps every
// block at the indexed tier.
func (s *PoolService) headBlock(ctx context.Context) uint64 {
	if s.head == nil {
		return 0
	}
	head, err := s.head.BlockNumber(ctx)
	if err != nil {
		return 0
	}
	return head
}

// IsRecent reports whether block is within announceFactor reorg depths of the
// head: recent enough for a card. With no head known nothing is recent.
func (s *PoolService) IsRecent(ctx context.Context, block uint64) bool {
	head := s.headBlock(ctx)
	return head > 0 && block+announceFactor*s.reorgDepth >= head
}

func (s *PoolService) tier(_ context.Context, block, head uint64) string {
	if head == 0 {
		return TierIndexed
	}
	return Tier(block, head, s.reorgDepth)
}

func bigOrZero(v string) *big.Int {
	n, ok := new(big.Int).SetString(strings.TrimSpace(v), 10)
	if !ok {
		return big.NewInt(0)
	}
	return n
}

func orZero(v string) string {
	if strings.TrimSpace(v) == "" {
		return "0"
	}
	return v
}
