// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

import {AccessControl} from "@openzeppelin/contracts/access/AccessControl.sol";
import {AssetVault} from "../vault/AssetVault.sol";
import {FeeRouter} from "../fees/FeeRouter.sol";
import {IFeatureGate} from "../interfaces/IFeatureGate.sol";
import {MarketRegistry} from "./MarketRegistry.sol";
import {OrderBook} from "./OrderBook.sol";

/// @title MarketFactory
/// @notice Permissioned factory to list new spot markets without redeploying the stack.
/// @dev Wires vault operator scope to (marketId, base, quote) so books cannot cross-debit.
contract MarketFactory is AccessControl {
    bytes32 public constant MARKET_ADMIN_ROLE = keccak256("MARKET_ADMIN_ROLE");

    AssetVault public immutable vault;
    FeeRouter public immutable feeRouter;
    MarketRegistry public immutable registry;
    IFeatureGate public immutable featureGate;

    mapping(bytes32 => string) public marketSymbol;

    event MarketCreated(
        bytes32 indexed marketId,
        string symbol,
        address base,
        address quote,
        address orderBook,
        uint64 lotSize,
        uint256 minNotional
    );

    error ZeroAddress();
    error InvalidParams();
    error SymbolEmpty();
    error OperatorWireFailed();

    constructor(
        address admin,
        AssetVault vault_,
        FeeRouter feeRouter_,
        MarketRegistry registry_,
        IFeatureGate featureGate_
    ) {
        if (
            admin == address(0) || address(vault_) == address(0) || address(feeRouter_) == address(0)
                || address(registry_) == address(0)
        ) {
            revert ZeroAddress();
        }
        vault = vault_;
        feeRouter = feeRouter_;
        registry = registry_;
        featureGate = featureGate_;
        _grantRole(DEFAULT_ADMIN_ROLE, admin);
        _grantRole(MARKET_ADMIN_ROLE, admin);
    }

    /// @notice Create and register a new spot CLOB market with scoped vault operator rights.
    function createMarket(
        string calldata symbol,
        bytes32 marketId,
        address base,
        address quote,
        uint64 lotSize,
        uint256 minNotional,
        uint16 maxOpenOrdersPerUser,
        uint32 maxOpenOrdersGlobal,
        uint8 maxLevelsPerTx,
        uint16 takerFeeBps,
        uint16 makerFeeBps
    ) external onlyRole(MARKET_ADMIN_ROLE) returns (address orderBook) {
        return createMarketWithTick(
            symbol,
            marketId,
            base,
            quote,
            lotSize,
            minNotional,
            maxOpenOrdersPerUser,
            maxOpenOrdersGlobal,
            maxLevelsPerTx,
            takerFeeBps,
            makerFeeBps,
            1
        );
    }

    function createMarketWithTick(
        string calldata symbol,
        bytes32 marketId,
        address base,
        address quote,
        uint64 lotSize,
        uint256 minNotional,
        uint16 maxOpenOrdersPerUser,
        uint32 maxOpenOrdersGlobal,
        uint8 maxLevelsPerTx,
        uint16 takerFeeBps,
        uint16 makerFeeBps,
        uint128 priceTick
    ) public onlyRole(MARKET_ADMIN_ROLE) returns (address orderBook) {
        if (bytes(symbol).length == 0) revert SymbolEmpty();
        if (base == address(0) || quote == address(0) || base == quote) revert ZeroAddress();
        if (lotSize == 0 || minNotional == 0) revert InvalidParams();

        OrderBook book = new OrderBook(msg.sender, vault, feeRouter, registry, featureGate, marketId, base, quote);
        orderBook = address(book);

        // Require scoped operator grant (factory must hold vault OPERATOR_ADMIN_ROLE).
        vault.setMarketOperator(orderBook, marketId, base, quote, true);

        registry.registerMarketFull(
            marketId,
            base,
            quote,
            orderBook,
            lotSize,
            minNotional,
            maxOpenOrdersPerUser,
            maxOpenOrdersGlobal,
            maxLevelsPerTx,
            priceTick
        );

        if (takerFeeBps != 0 || makerFeeBps != 0) {
            feeRouter.setMarketFees(marketId, takerFeeBps, makerFeeBps);
        }

        marketSymbol[marketId] = symbol;
        emit MarketCreated(marketId, symbol, base, quote, orderBook, lotSize, minNotional);
    }
}
