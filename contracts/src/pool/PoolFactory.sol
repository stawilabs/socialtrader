// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

import {AccessControl} from "@openzeppelin/contracts/access/AccessControl.sol";
import {AssetVault} from "../vault/AssetVault.sol";
import {MarketRegistry} from "../clob/MarketRegistry.sol";
import {IFeatureGate} from "../interfaces/IFeatureGate.sol";
import {StrategyPool} from "./StrategyPool.sol";

/// @title PoolFactory
/// @notice Creates one StrategyPool per trading group. `roomRef` is the chat room id the group lives in.
contract PoolFactory is AccessControl {
    bytes32 public constant POOL_CREATOR_ROLE = keccak256("POOL_CREATOR_ROLE");
    bytes32 public constant FEATURE_STRATEGY_POOL = keccak256("FEATURE_STRATEGY_POOL");
    uint16 public constant MAX_PERFORMANCE_FEE_BPS = 2000;

    MarketRegistry public immutable registry;
    AssetVault public immutable vault;
    IFeatureGate public immutable featureGate;

    /// @notice Admin written into every new pool (governance / timelock).
    address public poolAdmin;

    address[] public pools;
    mapping(bytes32 => address) public poolByRoomRef;
    mapping(address => bool) public isPool;

    event PoolCreated(address indexed pool, bytes32 indexed marketId, address indexed leader, string roomRef);
    event PoolAdminUpdated(address poolAdmin);

    error ZeroAddress();
    error FeatureDisabled();
    error MarketUnknown();
    error RoomRefTaken();
    error FeeTooHigh();

    constructor(address admin, MarketRegistry registry_, AssetVault vault_, IFeatureGate featureGate_) {
        if (
            admin == address(0) || address(registry_) == address(0) || address(vault_) == address(0)
                || address(featureGate_) == address(0)
        ) revert ZeroAddress();
        registry = registry_;
        vault = vault_;
        featureGate = featureGate_;
        poolAdmin = admin;
        _grantRole(DEFAULT_ADMIN_ROLE, admin);
    }

    function setPoolAdmin(address a) external onlyRole(DEFAULT_ADMIN_ROLE) {
        if (a == address(0)) revert ZeroAddress();
        poolAdmin = a;
        emit PoolAdminUpdated(a);
    }

    function poolCount() external view returns (uint256) {
        return pools.length;
    }

    function createPool(
        bytes32 marketId,
        address leader,
        uint16 performanceFeeBps,
        uint16 minLeaderSkinBps,
        uint256 maxTvlQuote,
        string calldata roomRef
    ) external onlyRole(POOL_CREATOR_ROLE) returns (address pool) {
        if (!featureGate.enabled(FEATURE_STRATEGY_POOL)) revert FeatureDisabled();
        if (leader == address(0)) revert ZeroAddress();
        if (performanceFeeBps > MAX_PERFORMANCE_FEE_BPS) revert FeeTooHigh();
        if (registry.getMarket(marketId).orderBook == address(0)) revert MarketUnknown();
        bytes32 refKey = keccak256(bytes(roomRef));
        if (poolByRoomRef[refKey] != address(0)) revert RoomRefTaken();

        pool = address(
            new StrategyPool(
                poolAdmin,
                leader,
                registry,
                vault,
                featureGate,
                marketId,
                performanceFeeBps,
                minLeaderSkinBps,
                maxTvlQuote
            )
        );
        pools.push(pool);
        poolByRoomRef[refKey] = pool;
        isPool[pool] = true;
        emit PoolCreated(pool, marketId, leader, roomRef);
    }
}
