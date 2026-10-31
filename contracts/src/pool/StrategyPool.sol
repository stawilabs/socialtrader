// SPDX-License-Identifier: MIT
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

    bytes32 public constant FEATURE_STRATEGY_POOL = keccak256("FEATURE_STRATEGY_POOL");

    address public immutable admin;
    AssetVault public immutable vault;
    OrderBook public immutable book;
    IFeatureGate public immutable featureGate;
    bytes32 public immutable marketId;
    address public immutable base;
    address public immutable quote;

    address public leader;
    uint16 public performanceFeeBps;
    uint16 public minLeaderSkinBps;
    uint256 public maxTvlQuote;
    bool public paused;

    uint256 public totalShares;
    mapping(address => uint256) public shares;
    /// @notice High-water mark of NAV per share (SHARE_SCALE) above which the performance fee applies.
    uint256 public hwmNavPerShare;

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

    function previewRedeem(uint256) public view virtual returns (uint256, uint256) {
        return (0, 0);
    }

    function queuedRedeemTotalShares() public view virtual returns (uint256) {
        return 0;
    }

    /// @dev Quote buckets plus base buckets marked down; reverts when inventory exists but the book has no mark.
    function _nav() internal view returns (uint256 total, uint256 quoteTotal, uint256 baseTotal) {
        (uint256 qf, uint256 qr, uint256 qc) = vault.balanceOf(address(this), quote);
        (uint256 bf, uint256 br, uint256 bc) = vault.balanceOf(address(this), base);
        quoteTotal = qf + qr + qc;
        baseTotal = bf + br + bc;
        total = quoteTotal;
        if (baseTotal > 0) {
            uint256 mark = book.lastTradePrice();
            if (mark == 0) revert NoMark();
            uint256 marked = mark * (10_000 - MARK_BOUND_BPS) / 10_000;
            total += baseTotal * marked / 1e18;
        }
    }

    // -------------------------------------------------------------------------
    // Member paths
    // -------------------------------------------------------------------------

    function deposit(uint256 assets, address receiver) external nonReentrant returns (uint256) {
        return _deposit(assets, receiver);
    }

    /// @dev EIP-2612 permit then deposit. The permit is best-effort: if it was already consumed
    ///      (front-run) the allowance path still works, so a griefer cannot block a join.
    function depositWithPermit(uint256 assets, address receiver, uint256 deadline, uint8 v, bytes32 r, bytes32 s)
        external
        nonReentrant
        returns (uint256)
    {
        try IERC20Permit(quote).permit(msg.sender, address(this), assets, deadline, v, r, s) {} catch {}
        return _deposit(assets, receiver);
    }

    function _deposit(uint256 assets, address receiver) internal returns (uint256 minted) {
        _requireLive();
        if (assets == 0) revert ZeroAmount();
        if (receiver == address(0)) revert ZeroAddress();

        uint256 navBefore = nav();
        if (maxTvlQuote != 0 && navBefore + assets > maxTvlQuote) revert TvlCapExceeded();
        minted = totalShares == 0 ? assets : assets * totalShares / navBefore;
        if (minted == 0) revert ZeroShares();

        IERC20(quote).safeTransferFrom(msg.sender, address(this), assets);
        IERC20(quote).forceApprove(address(vault), assets);
        vault.deposit(quote, assets);

        if (totalShares == 0) hwmNavPerShare = SHARE_SCALE;
        totalShares += minted;
        shares[receiver] += minted;
        _checkLeaderSkin();

        emit Deposited(receiver, msg.sender, assets, minted, navPerShare());
    }

    function redeem(uint256, address) external virtual returns (uint256) {
        revert InvalidParams();
    }

    function settleQueue(uint256) external virtual returns (uint256) {
        revert InvalidParams();
    }

    function cancelQueued(uint256) external virtual {
        revert InvalidParams();
    }

    // -------------------------------------------------------------------------
    // Leader trading: the pool is the trader on the book
    // -------------------------------------------------------------------------

    function placeLimit(bool isBid, uint128 price, uint128 baseAmount) external onlyLeader returns (uint64 orderId) {
        _requireNotPaused();
        orderId = book.placeLimit(isBid, price, baseAmount);
        emit LeaderOrder(orderId, isBid, price, baseAmount, false);
    }

    function placeLimitHinted(bool isBid, uint128 price, uint128 baseAmount, uint128 hintPrice)
        external
        onlyLeader
        returns (uint64 orderId)
    {
        _requireNotPaused();
        orderId = book.placeLimitHinted(isBid, price, baseAmount, hintPrice);
        emit LeaderOrder(orderId, isBid, price, baseAmount, false);
    }

    function placeIoc(bool isBuy, uint128 limitPrice, uint128 baseAmount, uint8 maxLevels)
        external
        onlyLeader
        returns (uint128 filledBase)
    {
        _requireNotPaused();
        (filledBase,,) = book.placeIoc(isBuy, limitPrice, baseAmount, maxLevels);
        emit LeaderOrder(0, isBuy, limitPrice, filledBase, true);
    }

    function cancel(uint64 orderId) external onlyLeader {
        book.cancel(orderId);
    }

    function claimToFree(address token, uint256 amount) external onlyLeader {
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
    function _checkLeaderSkin() internal view {
        if (minLeaderSkinBps == 0 || totalShares == 0) return;
        if (shares[leader] == totalShares) return;
        if (shares[leader] * 10_000 < uint256(minLeaderSkinBps) * totalShares) revert LeaderSkinTooLow();
    }
}
