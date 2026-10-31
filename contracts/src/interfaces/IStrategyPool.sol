// SPDX-License-Identifier: MIT
pragma solidity ^0.8.28;

/// @notice A group's pooled trading account. Members hold shares; the leader trades the pool's inventory
///         on the order book as a single identity. Off-chain indexers consume these events.
interface IStrategyPool {
    event Deposited(
        address indexed receiver, address indexed payer, uint256 assets, uint256 shares, uint256 navPerShare
    );
    event Redeemed(
        address indexed owner,
        address indexed receiver,
        uint256 shares,
        uint256 assets,
        uint256 fee,
        uint256 navPerShare
    );
    event RedeemQueued(address indexed owner, uint256 shares, uint256 index);
    event RedeemCancelled(address indexed owner, uint256 index);
    event LeaderOrder(uint64 orderId, bool isBid, uint128 price, uint128 baseAmount, bool ioc);
    event PerformanceFeePaid(address indexed leader, uint256 amount, uint256 newHwmNavPerShare);
    event PausedSet(bool paused);
    event LeaderReplaced(address indexed oldLeader, address indexed newLeader);
    event MaxTvlSet(uint256 maxTvlQuote);
    event PerformanceFeeSet(uint16 bps);

    function deposit(uint256 assets, address receiver) external returns (uint256 shares);
    function depositWithPermit(uint256 assets, address receiver, uint256 deadline, uint8 v, bytes32 r, bytes32 s)
        external
        returns (uint256 shares);
    function redeem(uint256 shares, address receiver) external returns (uint256 assets);
    function settleQueue(uint256 maxItems) external returns (uint256 settled);
    function cancelQueued(uint256 index) external;

    function nav() external view returns (uint256);
    function navPerShare() external view returns (uint256);
    function previewDeposit(uint256 assets) external view returns (uint256 shares);
    function previewRedeem(uint256 shares) external view returns (uint256 assets, uint256 fee);
    function queuedRedeemTotalShares() external view returns (uint256);
}
