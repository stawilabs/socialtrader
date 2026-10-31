// SPDX-License-Identifier: MIT
pragma solidity ^0.8.28;

/// @notice Three-bucket custody vault (free / reserved / claimable) with market-scoped reserves.
interface IAssetVault {
    event Deposited(address indexed user, address indexed token, uint256 amount);
    event Withdrawn(address indexed user, address indexed token, uint256 amount);
    event Reserved(
        address indexed user, address indexed token, uint256 amount, address indexed operator, bytes32 marketId
    );
    event Released(
        address indexed user, address indexed token, uint256 amount, address indexed operator, bytes32 marketId
    );
    event ClaimableCredited(address indexed user, address indexed token, uint256 amount);
    event ClaimedToFree(address indexed user, address indexed token, uint256 amount);
    event Settled(
        address indexed maker,
        address indexed taker,
        bytes32 marketId,
        int256 makerFreeBase,
        int256 makerFreeQuote,
        int256 makerReservedBase,
        int256 makerReservedQuote,
        int256 makerClaimableBase,
        int256 makerClaimableQuote,
        int256 takerFreeBase,
        int256 takerFreeQuote,
        int256 takerReservedBase,
        int256 takerReservedQuote,
        uint256 feeQuote
    );
    event TvlCapUpdated(address indexed token, uint256 cap);
    event TokenAllowlistUpdated(address indexed token, bool allowed);
    event MarketOperatorUpdated(
        address indexed operator, bytes32 indexed marketId, address base, address quote, bool allowed
    );
    event DepositsPaused(bool paused);
    event WithdrawalsPaused(bool paused);
    event ClaimToFreePaused(bool paused);

    function deposit(address token, uint256 amount) external;
    function withdraw(address token, uint256 amount) external;

    function balanceOf(address user, address token)
        external
        view
        returns (uint256 freeBal, uint256 reservedBal, uint256 claimableBal);

    function marketReservedOf(address user, address token, bytes32 marketId) external view returns (uint256);

    function totalLiability(address token) external view returns (uint256);

    /// @notice Reserve free → reserved for the caller's market scope only.
    function reserve(address user, address token, uint256 amount) external;

    /// @notice Release reserved → free for the caller's market scope only.
    function release(address user, address token, uint256 amount) external;

    /// @notice Atomic fill settlement. Taker pays fees on buys (extra quote); maker fee reduces maker proceeds.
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
    ) external;

    function claimToFree(address token, uint256 amount) external;

    /// @notice Move reserved under caller's market to claimable. Cannot touch other markets.
    function reclassReservedToClaimable(address from, address to, address token, uint256 amount) external;
}
