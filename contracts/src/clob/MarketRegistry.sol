// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

import {AccessControl} from "@openzeppelin/contracts/access/AccessControl.sol";

/// @title MarketRegistry
/// @notice Canonical market metadata and operational flags for the CLOB.
contract MarketRegistry is AccessControl {
    bytes32 public constant MARKET_ADMIN_ROLE = keccak256("MARKET_ADMIN_ROLE");

    struct Market {
        address base;
        address quote;
        address orderBook;
        uint64 lotSize; // base token raw units
        uint256 minNotional; // quote token raw units
        uint16 maxOpenOrdersPerUser;
        uint32 maxOpenOrdersGlobal;
        /// @notice Maximum fills a single order may execute in one transaction (bounds gas; IOC returns the rest).
        uint8 maxLevelsPerTx;
        /// @notice Minimum price increment in quote-per-1e18-base units (0 = any price allowed).
        uint128 priceTick;
        bool active;
        bool matchingPaused;
    }

    mapping(bytes32 => Market) public markets;
    bytes32[] public marketIds;

    event MarketRegistered(bytes32 indexed marketId, address base, address quote, address orderBook);
    event MarketActiveUpdated(bytes32 indexed marketId, bool active);
    event MatchingPausedUpdated(bytes32 indexed marketId, bool paused);
    event MarketParamsUpdated(bytes32 indexed marketId);

    error ZeroAddress();
    error MarketExists();
    error MarketUnknown();
    error InvalidParams();

    constructor(address admin) {
        if (admin == address(0)) revert ZeroAddress();
        _grantRole(DEFAULT_ADMIN_ROLE, admin);
        _grantRole(MARKET_ADMIN_ROLE, admin);
    }

    function registerMarket(
        bytes32 marketId,
        address base,
        address quote,
        address orderBook,
        uint64 lotSize,
        uint256 minNotional,
        uint16 maxOpenOrdersPerUser,
        uint32 maxOpenOrdersGlobal,
        uint8 maxLevelsPerTx
    ) external onlyRole(MARKET_ADMIN_ROLE) {
        registerMarketFull(
            marketId,
            base,
            quote,
            orderBook,
            lotSize,
            minNotional,
            maxOpenOrdersPerUser,
            maxOpenOrdersGlobal,
            maxLevelsPerTx,
            1 // default tick: 1 raw unit
        );
    }

    function registerMarketFull(
        bytes32 marketId,
        address base,
        address quote,
        address orderBook,
        uint64 lotSize,
        uint256 minNotional,
        uint16 maxOpenOrdersPerUser,
        uint32 maxOpenOrdersGlobal,
        uint8 maxLevelsPerTx,
        uint128 priceTick
    ) public onlyRole(MARKET_ADMIN_ROLE) {
        if (base == address(0) || quote == address(0) || orderBook == address(0)) {
            revert ZeroAddress();
        }
        if (markets[marketId].orderBook != address(0)) revert MarketExists();
        if (lotSize == 0 || minNotional == 0 || maxOpenOrdersPerUser == 0 || maxOpenOrdersGlobal == 0) {
            revert InvalidParams();
        }
        if (maxLevelsPerTx == 0 || maxLevelsPerTx > 20) revert InvalidParams();

        markets[marketId] = Market({
            base: base,
            quote: quote,
            orderBook: orderBook,
            lotSize: lotSize,
            minNotional: minNotional,
            maxOpenOrdersPerUser: maxOpenOrdersPerUser,
            maxOpenOrdersGlobal: maxOpenOrdersGlobal,
            maxLevelsPerTx: maxLevelsPerTx,
            priceTick: priceTick,
            active: true,
            matchingPaused: false
        });
        marketIds.push(marketId);
        emit MarketRegistered(marketId, base, quote, orderBook);
    }

    function setPriceTick(bytes32 marketId, uint128 priceTick) external onlyRole(MARKET_ADMIN_ROLE) {
        _requireMarket(marketId);
        markets[marketId].priceTick = priceTick;
        emit MarketParamsUpdated(marketId);
    }

    function setMarketActive(bytes32 marketId, bool active) external onlyRole(MARKET_ADMIN_ROLE) {
        _requireMarket(marketId);
        markets[marketId].active = active;
        emit MarketActiveUpdated(marketId, active);
    }

    function setMatchingPaused(bytes32 marketId, bool paused) external onlyRole(MARKET_ADMIN_ROLE) {
        _requireMarket(marketId);
        markets[marketId].matchingPaused = paused;
        emit MatchingPausedUpdated(marketId, paused);
    }

    function setMarketParams(
        bytes32 marketId,
        uint64 lotSize,
        uint256 minNotional,
        uint16 maxOpenOrdersPerUser,
        uint32 maxOpenOrdersGlobal,
        uint8 maxLevelsPerTx
    ) external onlyRole(MARKET_ADMIN_ROLE) {
        _requireMarket(marketId);
        if (lotSize == 0 || minNotional == 0 || maxOpenOrdersPerUser == 0 || maxOpenOrdersGlobal == 0) {
            revert InvalidParams();
        }
        if (maxLevelsPerTx == 0 || maxLevelsPerTx > 20) revert InvalidParams();
        Market storage m = markets[marketId];
        m.lotSize = lotSize;
        m.minNotional = minNotional;
        m.maxOpenOrdersPerUser = maxOpenOrdersPerUser;
        m.maxOpenOrdersGlobal = maxOpenOrdersGlobal;
        m.maxLevelsPerTx = maxLevelsPerTx;
        emit MarketParamsUpdated(marketId);
    }

    function getMarket(bytes32 marketId) external view returns (Market memory) {
        return markets[marketId];
    }

    function marketCount() external view returns (uint256) {
        return marketIds.length;
    }

    function _requireMarket(bytes32 marketId) internal view {
        if (markets[marketId].orderBook == address(0)) revert MarketUnknown();
    }
}
