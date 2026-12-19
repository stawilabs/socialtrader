// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

import {AccessControl} from "@openzeppelin/contracts/access/AccessControl.sol";
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {SafeERC20} from "@openzeppelin/contracts/token/ERC20/utils/SafeERC20.sol";
import {ReentrancyGuard} from "@openzeppelin/contracts/utils/ReentrancyGuard.sol";
import {IAssetVault} from "../interfaces/IAssetVault.sol";
import {IDepositHook} from "../interfaces/IHooks.sol";

/// @title AssetVault
/// @notice Three-bucket non-custodial escrow: free / reserved / claimable.
/// @dev Market operators (OrderBooks) are scoped to (marketId, base, quote).
///      Reserves are tracked per market so one book cannot debit another market's locks.
///      Solvency: ERC20.balanceOf(vault) >= sum(free+reserved+claimable) + protocolFees[token]
///
/// Fee incidence (normative):
/// - Taker buy:  taker pays quoteAmount + takerFee; maker receives quoteAmount - makerFee.
/// - Taker sell: maker pays quoteAmount from reserved; taker receives quoteAmount - takerFee - makerFee.
contract AssetVault is IAssetVault, AccessControl, ReentrancyGuard {
    using SafeERC20 for IERC20;

    bytes32 public constant PAUSER_ROLE = keccak256("PAUSER_ROLE");
    bytes32 public constant MARKET_ADMIN_ROLE = keccak256("MARKET_ADMIN_ROLE");
    bytes32 public constant MARKET_OPERATOR_ROLE = keccak256("MARKET_OPERATOR_ROLE");
    bytes32 public constant FEE_CLAIMER_ROLE = keccak256("FEE_CLAIMER_ROLE");
    /// @notice May bind/unbind market operators. Held by MarketFactory and governance only, never a hot key:
    ///         whoever holds it can point an operator at user funds.
    bytes32 public constant OPERATOR_ADMIN_ROLE = keccak256("OPERATOR_ADMIN_ROLE");

    struct Buckets {
        uint256 free;
        uint256 reserved;
        uint256 claimable;
    }

    struct OperatorScope {
        bool active;
        bytes32 marketId;
        address base;
        address quote;
    }

    /// user => token => buckets
    mapping(address => mapping(address => Buckets)) private _balances;

    /// user => token => marketId => reserved under that market (subset of buckets.reserved)
    mapping(address => mapping(address => mapping(bytes32 => uint256))) private _marketReserved;

    /// operator => allowed market/token scope
    mapping(address => OperatorScope) public operatorScope;

    /// marketId => the one active operator bound to it (address(0) = none)
    mapping(bytes32 => address) public marketOperator;

    /// token => sum of all buckets across users (internal liability)
    mapping(address => uint256) public totalUserLiability;

    /// token => accrued protocol fees held in vault
    mapping(address => uint256) public protocolFees;

    /// token => max total liability (0 = unlimited)
    mapping(address => uint256) public tvlCap;

    mapping(address => bool) public tokenAllowed;

    bool public depositsPaused;
    bool public withdrawalsPaused;
    bool public claimToFreePaused;

    IDepositHook public depositHook;

    error ZeroAddress();
    error ZeroAmount();
    error TokenNotAllowed();
    error InsufficientFree();
    error InsufficientReserved();
    error InsufficientClaimable();
    error TvlCapExceeded();
    error DepositsArePaused();
    error WithdrawalsArePaused();
    error ClaimToFreeIsPaused();
    error SolvencyBreach();
    error InvalidSettle();
    error OperatorNotScoped();
    error TokenOutOfScope();
    error MarketMismatch();
    error OperatorInactive();
    error OperatorStillActive();

    constructor(address admin) {
        if (admin == address(0)) revert ZeroAddress();
        _grantRole(DEFAULT_ADMIN_ROLE, admin);
        _grantRole(PAUSER_ROLE, admin);
        _grantRole(MARKET_ADMIN_ROLE, admin);
    }

    // -------------------------------------------------------------------------
    // Admin
    // -------------------------------------------------------------------------

    function setTokenAllowed(address token, bool allowed) external onlyRole(MARKET_ADMIN_ROLE) {
        if (token == address(0)) revert ZeroAddress();
        tokenAllowed[token] = allowed;
        emit TokenAllowlistUpdated(token, allowed);
    }

    function setTvlCap(address token, uint256 cap) external onlyRole(MARKET_ADMIN_ROLE) {
        tvlCap[token] = cap;
        emit TvlCapUpdated(token, cap);
    }

    /// @notice Bind an OrderBook (or other operator) to exactly one market and its base/quote pair.
    /// @dev Revoke with allowed=false. A live operator cannot be re-pointed at another market (that would
    ///      orphan the reserves it holds); revoke first, then bind. One operator per market.
    function setMarketOperator(address operator, bytes32 marketId, address base, address quote, bool allowed)
        external
        onlyRole(OPERATOR_ADMIN_ROLE)
    {
        if (operator == address(0)) revert ZeroAddress();
        OperatorScope memory prior = operatorScope[operator];
        if (allowed) {
            if (base == address(0) || quote == address(0)) revert ZeroAddress();
            // base==quote allowed only for internal/test scopes; MarketFactory rejects for real markets.
            if (marketId == bytes32(0)) revert InvalidSettle();
            if (prior.active && prior.marketId != marketId) revert OperatorStillActive();
            address current = marketOperator[marketId];
            if (current != address(0) && current != operator) revert OperatorStillActive();
            operatorScope[operator] = OperatorScope({active: true, marketId: marketId, base: base, quote: quote});
            marketOperator[marketId] = operator;
            _grantRole(MARKET_OPERATOR_ROLE, operator);
        } else {
            if (prior.active && marketOperator[prior.marketId] == operator) {
                delete marketOperator[prior.marketId];
            }
            delete operatorScope[operator];
            _revokeRole(MARKET_OPERATOR_ROLE, operator);
        }
        emit MarketOperatorUpdated(operator, marketId, base, quote, allowed);
    }

    /// @notice Governance escape hatch: return reserves stranded under a market whose operator was revoked.
    /// @dev Refused while any operator is bound to the market, so it can never undercut a live book.
    function forceRelease(address user, address token, bytes32 marketId, uint256 amount)
        external
        onlyRole(DEFAULT_ADMIN_ROLE)
    {
        if (amount == 0) revert ZeroAmount();
        if (marketOperator[marketId] != address(0)) revert OperatorStillActive();
        _debitMarketReserved(user, token, marketId, amount);
        Buckets storage b = _balances[user][token];
        b.reserved -= amount;
        b.free += amount;
        emit Released(user, token, amount, msg.sender, marketId);
    }

    function setDepositHook(address hook) external onlyRole(DEFAULT_ADMIN_ROLE) {
        depositHook = IDepositHook(hook);
    }

    function setDepositsPaused(bool paused) external onlyRole(PAUSER_ROLE) {
        depositsPaused = paused;
        emit DepositsPaused(paused);
    }

    function setWithdrawalsPaused(bool paused) external onlyRole(PAUSER_ROLE) {
        withdrawalsPaused = paused;
        emit WithdrawalsPaused(paused);
    }

    function setClaimToFreePaused(bool paused) external onlyRole(PAUSER_ROLE) {
        claimToFreePaused = paused;
        emit ClaimToFreePaused(paused);
    }

    /// @notice Move protocol fees to a recipient (FeeRouter). Does not touch user buckets.
    function withdrawProtocolFees(address token, address to, uint256 amount)
        external
        onlyRole(FEE_CLAIMER_ROLE)
        nonReentrant
    {
        if (to == address(0)) revert ZeroAddress();
        if (amount == 0) revert ZeroAmount();
        if (protocolFees[token] < amount) revert InsufficientFree();
        protocolFees[token] -= amount;
        IERC20(token).safeTransfer(to, amount);
        _assertSolvency(token);
    }

    // -------------------------------------------------------------------------
    // Views
    // -------------------------------------------------------------------------

    function balanceOf(address user, address token)
        external
        view
        returns (uint256 freeBal, uint256 reservedBal, uint256 claimableBal)
    {
        Buckets storage b = _balances[user][token];
        return (b.free, b.reserved, b.claimable);
    }

    function marketReservedOf(address user, address token, bytes32 marketId) external view returns (uint256) {
        return _marketReserved[user][token][marketId];
    }

    function totalLiability(address token) external view returns (uint256) {
        return totalUserLiability[token] + protocolFees[token];
    }

    // -------------------------------------------------------------------------
    // User paths
    // -------------------------------------------------------------------------

    function deposit(address token, uint256 amount) external nonReentrant {
        if (depositsPaused) revert DepositsArePaused();
        if (!tokenAllowed[token]) revert TokenNotAllowed();
        if (amount == 0) revert ZeroAmount();

        uint256 newLiability = totalUserLiability[token] + protocolFees[token] + amount;
        uint256 cap = tvlCap[token];
        if (cap != 0 && newLiability > cap) revert TvlCapExceeded();

        IERC20(token).safeTransferFrom(msg.sender, address(this), amount);

        _balances[msg.sender][token].free += amount;
        totalUserLiability[token] += amount;

        emit Deposited(msg.sender, token, amount);

        IDepositHook hook = depositHook;
        if (address(hook) != address(0)) {
            try hook.onDeposit(msg.sender, token, amount) {} catch {}
        }

        _assertSolvency(token);
    }

    function withdraw(address token, uint256 amount) external nonReentrant {
        if (withdrawalsPaused) revert WithdrawalsArePaused();
        if (amount == 0) revert ZeroAmount();

        Buckets storage b = _balances[msg.sender][token];
        if (b.free < amount) revert InsufficientFree();

        b.free -= amount;
        totalUserLiability[token] -= amount;

        IERC20(token).safeTransfer(msg.sender, amount);

        emit Withdrawn(msg.sender, token, amount);
        _assertSolvency(token);
    }

    function claimToFree(address token, uint256 amount) external nonReentrant {
        if (claimToFreePaused) revert ClaimToFreeIsPaused();
        if (amount == 0) revert ZeroAmount();

        Buckets storage b = _balances[msg.sender][token];
        if (b.claimable < amount) revert InsufficientClaimable();

        b.claimable -= amount;
        b.free += amount;

        emit ClaimedToFree(msg.sender, token, amount);
        _assertSolvency(token);
    }

    // -------------------------------------------------------------------------
    // Market operator paths (scoped)
    // -------------------------------------------------------------------------

    function reserve(address user, address token, uint256 amount) external onlyRole(MARKET_OPERATOR_ROLE) {
        if (amount == 0) revert ZeroAmount();
        OperatorScope memory scope = _requireOperatorToken(token);

        Buckets storage b = _balances[user][token];
        if (b.free < amount) revert InsufficientFree();
        b.free -= amount;
        b.reserved += amount;
        _marketReserved[user][token][scope.marketId] += amount;

        emit Reserved(user, token, amount, msg.sender, scope.marketId);
    }

    function release(address user, address token, uint256 amount) external onlyRole(MARKET_OPERATOR_ROLE) {
        if (amount == 0) revert ZeroAmount();
        OperatorScope memory scope = _requireOperatorToken(token);
        _debitMarketReserved(user, token, scope.marketId, amount);

        Buckets storage b = _balances[user][token];
        b.reserved -= amount;
        b.free += amount;

        emit Released(user, token, amount, msg.sender, scope.marketId);
    }

    /// @notice Atomic fill settlement with lazy maker claim.
    /// @dev Taker buy: reserves must cover quoteAmount + takerFeeQuote.
    ///      Taker sell: maker reserved quoteAmount; taker receives quoteAmount - fees.
    function settleFill(
        address maker,
        address taker,
        address base,
        address quote,
        uint256 baseAmount,
        uint256 quoteAmount,
        bool takerIsBuy,
        uint256 takerFeeQuote,
        uint256 makerFeeQuote,
        address feeRecipient,
        bytes32 marketId
    ) external onlyRole(MARKET_OPERATOR_ROLE) nonReentrant {
        if (maker == address(0) || taker == address(0)) revert ZeroAddress();
        if (baseAmount == 0 || quoteAmount == 0) revert InvalidSettle();

        OperatorScope memory scope = operatorScope[msg.sender];
        if (!scope.active) revert OperatorInactive();
        if (scope.marketId != marketId) revert MarketMismatch();
        if (scope.base != base || scope.quote != quote) revert TokenOutOfScope();

        if (makerFeeQuote > quoteAmount) revert InvalidSettle();
        uint256 totalFee = takerFeeQuote + makerFeeQuote;
        if (totalFee > 0 && feeRecipient == address(0)) revert ZeroAddress();

        if (takerIsBuy) {
            _settleTakerBuy(maker, taker, base, quote, baseAmount, quoteAmount, takerFeeQuote, makerFeeQuote, marketId);
        } else {
            _settleTakerSell(maker, taker, base, quote, baseAmount, quoteAmount, totalFee, marketId);
        }

        _assertSolvency(base);
        _assertSolvency(quote);
    }

    function _settleTakerBuy(
        address maker,
        address taker,
        address base,
        address quote,
        uint256 baseAmount,
        uint256 quoteAmount,
        uint256 takerFee,
        uint256 makerFee,
        bytes32 marketId
    ) internal {
        // Taker pays notional + taker fee from their market-scoped reserve.
        uint256 takerDebit = quoteAmount + takerFee;
        _debitMarketReserved(taker, quote, marketId, takerDebit);
        _balances[taker][quote].reserved -= takerDebit;

        uint256 quoteToMaker = quoteAmount - makerFee;
        uint256 totalFee = takerFee + makerFee;
        if (totalFee > 0) {
            protocolFees[quote] += totalFee;
            totalUserLiability[quote] -= totalFee;
        }
        _creditClaimableInternal(maker, quote, quoteToMaker);

        _debitMarketReserved(maker, base, marketId, baseAmount);
        _balances[maker][base].reserved -= baseAmount;
        _creditFree(taker, base, baseAmount);

        emit Settled(
            maker,
            taker,
            marketId,
            0,
            0,
            -int256(baseAmount),
            0,
            0,
            int256(quoteToMaker),
            int256(baseAmount),
            0,
            0,
            -int256(takerDebit),
            totalFee
        );
    }

    function _settleTakerSell(
        address maker,
        address taker,
        address base,
        address quote,
        uint256 baseAmount,
        uint256 quoteAmount,
        uint256 totalFee,
        bytes32 marketId
    ) internal {
        if (totalFee > quoteAmount) revert InvalidSettle();

        _debitMarketReserved(taker, base, marketId, baseAmount);
        _balances[taker][base].reserved -= baseAmount;

        _debitMarketReserved(maker, quote, marketId, quoteAmount);
        _balances[maker][quote].reserved -= quoteAmount;

        uint256 quoteToTaker = quoteAmount - totalFee;
        if (totalFee > 0) {
            protocolFees[quote] += totalFee;
            totalUserLiability[quote] -= totalFee;
        }
        _creditFree(taker, quote, quoteToTaker);
        _creditClaimableInternal(maker, base, baseAmount);

        emit Settled(
            maker,
            taker,
            marketId,
            0,
            0,
            0,
            -int256(quoteAmount),
            int256(baseAmount),
            0,
            0,
            int256(quoteToTaker),
            -int256(baseAmount),
            0,
            totalFee
        );
    }

    // -------------------------------------------------------------------------
    // Internal
    // -------------------------------------------------------------------------

    function _requireOperatorToken(address token) internal view returns (OperatorScope memory scope) {
        scope = operatorScope[msg.sender];
        if (!scope.active) revert OperatorInactive();
        if (token != scope.base && token != scope.quote) revert TokenOutOfScope();
    }

    function _debitMarketReserved(address user, address token, bytes32 marketId, uint256 amount) internal {
        uint256 m = _marketReserved[user][token][marketId];
        if (m < amount) revert InsufficientReserved();
        _marketReserved[user][token][marketId] = m - amount;
    }

    function _creditFree(address user, address token, uint256 amount) internal {
        if (amount == 0) return;
        _balances[user][token].free += amount;
    }

    function _creditClaimableInternal(address user, address token, uint256 amount) internal {
        if (amount == 0) return;
        _balances[user][token].claimable += amount;
        emit ClaimableCredited(user, token, amount);
    }

    function _assertSolvency(address token) internal view {
        uint256 held = IERC20(token).balanceOf(address(this));
        uint256 owed = totalUserLiability[token] + protocolFees[token];
        if (held < owed) revert SolvencyBreach();
    }
}
