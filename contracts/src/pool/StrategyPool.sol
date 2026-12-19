// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {IERC20Permit} from "@openzeppelin/contracts/token/ERC20/extensions/IERC20Permit.sol";
import {SafeERC20} from "@openzeppelin/contracts/token/ERC20/utils/SafeERC20.sol";
import {ReentrancyGuard} from "@openzeppelin/contracts/utils/ReentrancyGuard.sol";
import {AssetVault} from "../vault/AssetVault.sol";
import {OrderBook} from "../clob/OrderBook.sol";
import {MarketRegistry} from "../clob/MarketRegistry.sol";
import {IFeatureGate} from "../interfaces/IFeatureGate.sol";
import {IStrategyPool} from "../interfaces/IStrategyPool.sol";

/// @title StrategyPool
/// @notice ERC-4626-shaped share pool for one trading group on one market. The pool itself is the trader:
///         members' quote sits in the AssetVault under the pool's address and the leader places orders
///         through it, so gas never grows with the number of members.
/// @dev NAV = quote buckets + base buckets marked at the book's last trade price less MARK_BOUND_BPS.
contract StrategyPool is IStrategyPool, ReentrancyGuard {
    using SafeERC20 for IERC20;

    uint256 public constant SHARE_SCALE = 1e18;
    uint16 public constant MARK_BOUND_BPS = 50;
    uint16 public constant MAX_PERFORMANCE_FEE_BPS = 2000;
    uint64 public constant REDEEM_GRACE = 24 hours;
    /// @notice The NAV mark may move at most this many bps per block elapsed since its last update…
    uint16 public constant MAX_MARK_MOVE_BPS = 500;
    /// @notice …and at most this much in total between two updates, however many blocks passed.
    uint16 public constant MAX_MARK_MOVE_CAP_BPS = 5000;
    /// @notice Non-leader inventory sales must price within this band below the mark.
    uint16 public constant SELL_BAND_BPS = 500;
    /// @notice Leader orders must price within this band of the mark once one exists.
    uint16 public constant LEADER_BAND_BPS = 2000;
    /// @notice Queue slots inspected per bounded head advance.
    uint256 public constant QUEUE_SCAN = 32;

    bytes32 public constant FEATURE_STRATEGY_POOL = keccak256("FEATURE_STRATEGY_POOL");

    address public immutable admin;
    AssetVault public immutable vault;
    OrderBook public immutable book;
    IFeatureGate public immutable featureGate;
    bytes32 public immutable marketId;
    address public immutable base;
    address public immutable quote;
    uint64 public immutable lotSize;

    address public leader;
    uint16 public performanceFeeBps;
    uint16 public minLeaderSkinBps;
    uint256 public maxTvlQuote;
    bool public paused;

    uint256 public totalShares;
    mapping(address => uint256) public shares;
    /// @notice High-water mark of NAV per share (SHARE_SCALE) above which the performance fee applies.
    uint256 public hwmNavPerShare;

    /// @notice Stored, rate-limited price used to value base inventory. See _updateMark.
    uint256 public mark;
    uint64 public markBlock;

    struct QueuedRedeem {
        address owner;
        uint256 shares; // 0 once settled or cancelled
        uint64 requestedAt;
    }

    /// @notice FIFO of redeems waiting for free quote. Settled or cancelled entries keep their slot with shares = 0.
    QueuedRedeem[] public queue;
    uint256 public queueHead;
    mapping(address => uint256) public queuedShares;
    uint256 private _queuedTotal;

    error NotLeader();
    error NotAdmin();
    error ZeroAddress();
    error ZeroAmount();
    error ZeroShares();
    error Paused();
    error NotPaused();
    error FeatureDisabled();
    error NoMark();
    error TvlCapExceeded();
    error LeaderSkinTooLow();
    error InsufficientShares();
    error FeeTooHigh();
    error InvalidParams();
    error NotQueueOwner();
    error NothingQueued();
    error TooEarly();
    error SlippageExceeded();
    error PriceOutOfBand();

    modifier onlyLeader() {
        if (msg.sender != leader) revert NotLeader();
        _;
    }

    modifier onlyAdmin() {
        if (msg.sender != admin) revert NotAdmin();
        _;
    }

    constructor(
        address admin_,
        address leader_,
        MarketRegistry registry,
        AssetVault vault_,
        IFeatureGate featureGate_,
        bytes32 marketId_,
        uint16 performanceFeeBps_,
        uint16 minLeaderSkinBps_,
        uint256 maxTvlQuote_
    ) {
        if (admin_ == address(0) || leader_ == address(0) || address(vault_) == address(0)) {
            revert ZeroAddress();
        }
        if (performanceFeeBps_ > MAX_PERFORMANCE_FEE_BPS || minLeaderSkinBps_ > 10_000) revert InvalidParams();
        MarketRegistry.Market memory m = registry.getMarket(marketId_);
        if (m.orderBook == address(0)) revert ZeroAddress();
        admin = admin_;
        leader = leader_;
        vault = vault_;
        book = OrderBook(m.orderBook);
        featureGate = featureGate_;
        marketId = marketId_;
        base = m.base;
        quote = m.quote;
        lotSize = m.lotSize;
        performanceFeeBps = performanceFeeBps_;
        minLeaderSkinBps = minLeaderSkinBps_;
        maxTvlQuote = maxTvlQuote_;
    }

    // -------------------------------------------------------------------------
    // Views
    // -------------------------------------------------------------------------

    function nav() public view returns (uint256) {
        (uint256 total,,) = _nav();
        return total;
    }

    function navPerShare() public view returns (uint256) {
        if (totalShares == 0) return SHARE_SCALE;
        return nav() * SHARE_SCALE / totalShares;
    }

    function previewDeposit(uint256 assets) public view returns (uint256) {
        if (totalShares == 0) return assets;
        return assets * totalShares / nav();
    }

    /// @notice Quote paid out for `shareAmount`. The performance fee is crystallised pool-wide as leader
    ///         shares (see crystallizeFee), so the per-redeem fee is always zero; the field stays for ABI stability.
    function previewRedeem(uint256 shareAmount) public view returns (uint256 assets, uint256 fee) {
        if (totalShares == 0 || shareAmount == 0) return (0, 0);
        return (shareAmount * nav() / totalShares, 0);
    }

    function queuedRedeemTotalShares() public view returns (uint256) {
        return _queuedTotal;
    }

    function queueLength() external view returns (uint256) {
        return queue.length;
    }

    /// @dev Quote buckets plus base buckets valued at the stored mark less the haircut.
    function _nav() internal view returns (uint256 total, uint256 quoteTotal, uint256 baseTotal) {
        (uint256 qf, uint256 qr, uint256 qc) = vault.balanceOf(address(this), quote);
        (uint256 bf, uint256 br, uint256 bc) = vault.balanceOf(address(this), base);
        quoteTotal = qf + qr + qc;
        baseTotal = bf + br + bc;
        total = quoteTotal;
        if (baseTotal > 0) {
            uint256 m = mark;
            if (m == 0) {
                m = book.lastTradePrice();
                if (m == 0) revert NoMark();
            }
            uint256 marked = m * (10_000 - MARK_BOUND_BPS) / 10_000;
            total += baseTotal * marked / 1e18;
        }
    }

    /// @notice Refresh the stored mark from the book, bounded per block (anyone may call).
    function pokeMark() external {
        _updateMark();
    }

    /// @dev The mark follows lastTradePrice but may move at most MAX_MARK_MOVE_BPS per block elapsed
    ///      (capped at MAX_MARK_MOVE_CAP_BPS) and never within the block it was last set. A wash trade can
    ///      therefore not reprice the pool for a same-block deposit or redeem.
    function _updateMark() internal {
        uint256 last = book.lastTradePrice();
        if (last == 0) return;
        if (mark == 0) {
            mark = last;
            markBlock = uint64(block.number);
            emit MarkUpdated(last, last);
            return;
        }
        if (block.number <= markBlock) return;
        uint256 bps = (block.number - markBlock) * MAX_MARK_MOVE_BPS;
        if (bps > MAX_MARK_MOVE_CAP_BPS) bps = MAX_MARK_MOVE_CAP_BPS;
        uint256 lo = mark * (10_000 - bps) / 10_000;
        uint256 hi = mark * (10_000 + bps) / 10_000;
        uint256 next = last < lo ? lo : (last > hi ? hi : last);
        mark = next;
        markBlock = uint64(block.number);
        emit MarkUpdated(next, last);
    }

    /// @notice Crystallise the performance fee on pool-level gain above the high-water mark as shares
    ///         minted to the leader. Charging the whole pool (not the redeemer) means a dust redeem cannot
    ///         ratchet the HWM for free. Anyone may call.
    function crystallizeFee() external {
        _updateMark();
        _crystallizeFee();
    }

    function _crystallizeFee() internal {
        if (totalShares == 0 || performanceFeeBps == 0) return;
        uint256 navNow = nav();
        uint256 nps = navNow * SHARE_SCALE / totalShares;
        if (nps <= hwmNavPerShare) return;
        uint256 profit = (nps - hwmNavPerShare) * totalShares / SHARE_SCALE;
        uint256 feeQuote = profit * performanceFeeBps / 10_000;
        if (feeQuote == 0 || feeQuote >= navNow) {
            hwmNavPerShare = nps;
            return;
        }
        uint256 feeShares = feeQuote * totalShares / (navNow - feeQuote);
        shares[leader] += feeShares;
        totalShares += feeShares;
        hwmNavPerShare = navNow * SHARE_SCALE / totalShares;
        emit PerformanceFeePaid(leader, feeQuote, hwmNavPerShare);
    }

    function _requireWithinBand(uint256 price, uint256 bandBps) internal view {
        uint256 m = mark;
        if (m == 0) return;
        if (price < m * (10_000 - bandBps) / 10_000 || price > m * (10_000 + bandBps) / 10_000) {
            revert PriceOutOfBand();
        }
    }

    // -------------------------------------------------------------------------
    // Member paths
    // -------------------------------------------------------------------------

    function deposit(uint256 assets, address receiver, uint256 minShares) external nonReentrant returns (uint256) {
        return _deposit(assets, receiver, minShares);
    }

    /// @dev EIP-2612 permit then deposit. The permit is best-effort: if it was already consumed
    ///      (front-run) the allowance path still works, so a griefer cannot block a join.
    function depositWithPermit(
        uint256 assets,
        address receiver,
        uint256 minShares,
        uint256 deadline,
        uint8 v,
        bytes32 r,
        bytes32 s
    ) external nonReentrant returns (uint256) {
        try IERC20Permit(quote).permit(msg.sender, address(this), assets, deadline, v, r, s) {} catch {}
        return _deposit(assets, receiver, minShares);
    }

    function _deposit(uint256 assets, address receiver, uint256 minShares) internal returns (uint256 minted) {
        _requireLive();
        if (assets == 0) revert ZeroAmount();
        if (receiver == address(0)) revert ZeroAddress();
        _updateMark();
        _crystallizeFee();

        uint256 navBefore = nav();
        if (maxTvlQuote != 0 && navBefore + assets > maxTvlQuote) revert TvlCapExceeded();
        minted = totalShares == 0 ? assets : assets * totalShares / navBefore;
        if (minted == 0) revert ZeroShares();
        if (minted < minShares) revert SlippageExceeded();

        IERC20(quote).safeTransferFrom(msg.sender, address(this), assets);
        IERC20(quote).forceApprove(address(vault), assets);
        vault.deposit(quote, assets);

        if (totalShares == 0) hwmNavPerShare = SHARE_SCALE;
        totalShares += minted;
        shares[receiver] += minted;
        _checkLeaderSkin();

        emit Deposited(receiver, msg.sender, assets, minted, navPerShare());
    }

    /// @notice Burn shares for quote. Pays immediately only when nothing is queued ahead and free quote
    ///         covers it; otherwise the request queues (FIFO) and pays at settlement NAV.
    /// @return assets Quote paid now; 0 means the redeem was queued.
    function redeem(uint256 shareAmount, address receiver, uint256 minAssets)
        external
        nonReentrant
        returns (uint256 assets)
    {
        if (shareAmount == 0) revert ZeroAmount();
        if (receiver == address(0)) revert ZeroAddress();
        if (shares[msg.sender] - queuedShares[msg.sender] < shareAmount) revert InsufficientShares();
        _updateMark();
        _crystallizeFee();
        // Only the leader's own exit is held to the skin floor; members must always be able to leave.
        if (msg.sender == leader) _checkLeaderSkinAfterBurn(shareAmount);

        (assets,) = previewRedeem(shareAmount);
        if (_queuedTotal > 0 || _freeQuote() < assets) {
            queue.push(QueuedRedeem({owner: msg.sender, shares: shareAmount, requestedAt: uint64(block.timestamp)}));
            queuedShares[msg.sender] += shareAmount;
            _queuedTotal += shareAmount;
            emit RedeemQueued(msg.sender, shareAmount, queue.length - 1);
            return 0;
        }
        if (assets < minAssets) revert SlippageExceeded();
        _payout(msg.sender, receiver, shareAmount, assets);
    }

    /// @notice Pay queued redeems in order while free quote covers them. Every inspected slot (live or
    ///         dead) counts against `maxItems`, so spam-cancelled entries cost the attacker, not the settler.
    function settleQueue(uint256 maxItems) external nonReentrant returns (uint256 settled) {
        _updateMark();
        _crystallizeFee();
        uint256 head = queueHead;
        uint256 inspected;
        while (head < queue.length && inspected < maxItems) {
            inspected++;
            QueuedRedeem storage q = queue[head];
            if (q.shares == 0) {
                head++;
                continue;
            }
            (uint256 assets,) = previewRedeem(q.shares);
            if (_freeQuote() < assets) break;
            uint256 amount = q.shares;
            address owner = q.owner;
            q.shares = 0;
            queuedShares[owner] -= amount;
            _queuedTotal -= amount;
            _payout(owner, owner, amount, assets);
            head++;
            settled++;
        }
        queueHead = head;
    }

    function cancelQueued(uint256 index) external {
        QueuedRedeem storage q = queue[index];
        if (q.owner != msg.sender || q.shares == 0) revert NotQueueOwner();
        uint256 amount = q.shares;
        q.shares = 0;
        queuedShares[msg.sender] -= amount;
        _queuedTotal -= amount;
        emit RedeemCancelled(msg.sender, index);
        _advanceHead();
    }

    /// @dev Skip dead slots at the head, bounded.
    function _advanceHead() internal {
        uint256 head = queueHead;
        uint256 n;
        while (head < queue.length && queue[head].shares == 0 && n < QUEUE_SCAN) {
            head++;
            n++;
        }
        queueHead = head;
    }

    /// @notice Sell base inventory (IOC) to raise quote for queued redeems. The leader may call any time a
    ///         redeem is queued; anyone may once the oldest live request has waited REDEEM_GRACE. The price
    ///         must sit within SELL_BAND_BPS below the mark (LEADER_BAND_BPS for the leader) and the size is
    ///         clamped to what the queue still needs, so nobody can dump the pool's inventory.
    function sellInventoryForRedeems(uint128 baseAmount, uint128 limitPrice, uint8 maxLevels)
        external
        nonReentrant
        returns (uint128 filled)
    {
        _requireNotPaused();
        _updateMark();
        if (_queuedTotal == 0) revert NothingQueued();
        if (msg.sender != leader) {
            uint64 oldest = _oldestLiveRequest();
            if (oldest == 0) revert NothingQueued();
            if (block.timestamp < uint256(oldest) + REDEEM_GRACE) revert TooEarly();
            if (mark != 0 && limitPrice < mark * (10_000 - SELL_BAND_BPS) / 10_000) revert PriceOutOfBand();
        } else {
            _requireWithinBand(limitPrice, LEADER_BAND_BPS);
        }
        uint256 needed = _queuedTotal * nav() / totalShares;
        uint256 free = _freeQuote();
        if (needed <= free) revert NothingQueued();
        uint256 deficit = needed - free;
        uint256 needBase = deficit * 1e18 / limitPrice * 101 / 100;
        needBase -= needBase % lotSize;
        if (needBase == 0) revert NothingQueued();
        if (baseAmount > needBase) baseAmount = uint128(needBase);
        (filled,,) = book.placeIoc(false, limitPrice, baseAmount, maxLevels);
        emit LeaderOrder(0, false, limitPrice, filled, true);
    }

    /// @notice Cancel one of the pool's resting orders to free locked quote for queued redeems. The leader may
    ///         cancel any time via `cancel`; anyone may once the oldest live request has waited REDEEM_GRACE.
    function cancelForRedeems(uint64 orderId) external nonReentrant {
        if (_queuedTotal == 0) revert NothingQueued();
        uint64 oldest = _oldestLiveRequest();
        if (oldest == 0) revert NothingQueued();
        if (block.timestamp < uint256(oldest) + REDEEM_GRACE) revert TooEarly();
        book.cancel(orderId);
    }

    function _oldestLiveRequest() internal returns (uint64) {
        _advanceHead();
        if (queueHead < queue.length && queue[queueHead].shares != 0) return queue[queueHead].requestedAt;
        return 0;
    }

    /// @dev Burn `shareAmount` from `owner`, withdraw quote from the vault and pay the receiver.
    function _payout(address owner, address receiver, uint256 shareAmount, uint256 assets) internal {
        uint256 nps = navPerShare();
        totalShares -= shareAmount;
        shares[owner] -= shareAmount;
        if (assets > 0) {
            vault.withdraw(quote, assets);
            IERC20(quote).safeTransfer(receiver, assets);
        }
        emit Redeemed(owner, receiver, shareAmount, assets, 0, nps);
    }

    function _freeQuote() internal view returns (uint256 f) {
        (f,,) = vault.balanceOf(address(this), quote);
    }

    // -------------------------------------------------------------------------
    // Leader trading: the pool is the trader on the book
    // -------------------------------------------------------------------------

    function placeLimit(bool isBid, uint128 price, uint128 baseAmount) external onlyLeader returns (uint64 orderId) {
        _requireNotPaused();
        _updateMark();
        _requireWithinBand(price, LEADER_BAND_BPS);
        orderId = book.placeLimit(isBid, price, baseAmount);
        _updateMark();
        emit LeaderOrder(orderId, isBid, price, baseAmount, false);
    }

    function placeLimitHinted(bool isBid, uint128 price, uint128 baseAmount, uint128 hintPrice)
        external
        onlyLeader
        returns (uint64 orderId)
    {
        _requireNotPaused();
        _updateMark();
        _requireWithinBand(price, LEADER_BAND_BPS);
        orderId = book.placeLimitHinted(isBid, price, baseAmount, hintPrice);
        _updateMark();
        emit LeaderOrder(orderId, isBid, price, baseAmount, false);
    }

    function placeIoc(bool isBuy, uint128 limitPrice, uint128 baseAmount, uint8 maxLevels)
        external
        onlyLeader
        returns (uint128 filledBase)
    {
        _requireNotPaused();
        _updateMark();
        _requireWithinBand(limitPrice, LEADER_BAND_BPS);
        (filledBase,,) = book.placeIoc(isBuy, limitPrice, baseAmount, maxLevels);
        _updateMark();
        emit LeaderOrder(0, isBuy, limitPrice, filledBase, true);
    }

    function cancel(uint64 orderId) external onlyLeader {
        book.cancel(orderId);
    }

    /// @notice Move the pool's claimable proceeds to free. Permissionless: freeing quote only helps members.
    function claimToFree(address token, uint256 amount) external {
        vault.claimToFree(token, amount);
    }

    // -------------------------------------------------------------------------
    // Admin (governance)
    // -------------------------------------------------------------------------

    function setPaused(bool p) external onlyAdmin {
        paused = p;
        emit PausedSet(p);
    }

    function setMaxTvlQuote(uint256 cap) external onlyAdmin {
        maxTvlQuote = cap;
        emit MaxTvlSet(cap);
    }

    /// @dev Before anyone holds shares any value up to the cap is fine; once live the fee may only go down.
    function setPerformanceFeeBps(uint16 bps) external onlyAdmin {
        if (bps > MAX_PERFORMANCE_FEE_BPS) revert FeeTooHigh();
        if (totalShares > 0 && bps > performanceFeeBps) revert FeeTooHigh();
        performanceFeeBps = bps;
        emit PerformanceFeeSet(bps);
    }

    function replaceLeader(address newLeader) external onlyAdmin {
        if (newLeader == address(0)) revert ZeroAddress();
        if (!paused) revert NotPaused();
        address old = leader;
        leader = newLeader;
        emit LeaderReplaced(old, newLeader);
    }

    // -------------------------------------------------------------------------
    // Internal guards
    // -------------------------------------------------------------------------

    function _requireNotPaused() internal view {
        if (paused) revert Paused();
    }

    function _requireLive() internal view {
        if (!featureGate.enabled(FEATURE_STRATEGY_POOL)) revert FeatureDisabled();
        _requireNotPaused();
    }

    /// @dev The leader must keep at least minLeaderSkinBps of all shares while anyone else holds shares.
    ///      Shares the leader has already queued for redemption count as gone, so the floor cannot be
    ///      evaded by queueing while alone and settling after members join.
    function _checkLeaderSkin() internal view {
        uint256 queued = queuedShares[leader];
        _requireSkin(shares[leader] - queued, totalShares - queued);
    }

    /// @dev Same floor, evaluated as if the leader had already burned `amount` (checked when the leader
    ///      requests a redeem). Members are never held to it: their exit raises the leader's ratio.
    function _checkLeaderSkinAfterBurn(uint256 amount) internal view {
        uint256 queued = queuedShares[leader];
        uint256 leaderShares = shares[leader] - queued - amount;
        _requireSkin(leaderShares, totalShares - queued - amount);
    }

    function _requireSkin(uint256 leaderShares, uint256 total) internal view {
        if (minLeaderSkinBps == 0 || total == 0) return;
        if (leaderShares == total) return;
        if (leaderShares * 10_000 < uint256(minLeaderSkinBps) * total) revert LeaderSkinTooLow();
    }
}
