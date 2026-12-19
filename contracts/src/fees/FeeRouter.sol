// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

import {AccessControl} from "@openzeppelin/contracts/access/AccessControl.sol";
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {SafeERC20} from "@openzeppelin/contracts/token/ERC20/utils/SafeERC20.sol";
import {AssetVault} from "../vault/AssetVault.sol";

/// @title FeeRouter
/// @notice Protocol fee configuration and withdrawal from AssetVault protocol fee bucket.
/// @dev LP-1.0: maker/taker bps only. Creator/referral hooks reserved for L3/L4.
contract FeeRouter is AccessControl {
    using SafeERC20 for IERC20;

    bytes32 public constant FEE_ADMIN_ROLE = keccak256("FEE_ADMIN_ROLE");

    uint16 public constant MAX_TAKER_BPS = 30; // 0.30% hard cap (design)
    uint16 public constant MAX_MAKER_BPS = 10; // 0.10% hard cap (design)

    AssetVault public immutable vault;

    /// @notice Default fees when market has no override (basis points of quote notional)
    uint16 public defaultTakerBps = 10; // 0.10%
    uint16 public defaultMakerBps = 0;

    mapping(bytes32 => uint16) public marketTakerBps;
    mapping(bytes32 => uint16) public marketMakerBps;
    mapping(bytes32 => bool) public marketFeeOverride;

    /// @notice Accrued off-vault accounting (optional; vault holds actual tokens)
    mapping(address => uint256) public accruedByToken;

    address public treasury;

    event DefaultFeesUpdated(uint16 takerBps, uint16 makerBps);
    event MarketFeesUpdated(bytes32 indexed marketId, uint16 takerBps, uint16 makerBps);
    event TreasuryUpdated(address treasury);
    event FeesWithdrawn(address indexed token, address indexed to, uint256 amount);

    error ZeroAddress();
    error FeeTooHigh();
    error ZeroAmount();

    constructor(address admin, AssetVault vault_, address treasury_) {
        if (admin == address(0) || address(vault_) == address(0) || treasury_ == address(0)) {
            revert ZeroAddress();
        }
        vault = vault_;
        treasury = treasury_;
        _grantRole(DEFAULT_ADMIN_ROLE, admin);
        _grantRole(FEE_ADMIN_ROLE, admin);
    }

    function setTreasury(address t) external onlyRole(DEFAULT_ADMIN_ROLE) {
        if (t == address(0)) revert ZeroAddress();
        treasury = t;
        emit TreasuryUpdated(t);
    }

    function setDefaultFees(uint16 takerBps, uint16 makerBps) external onlyRole(FEE_ADMIN_ROLE) {
        if (takerBps > MAX_TAKER_BPS || makerBps > MAX_MAKER_BPS) revert FeeTooHigh();
        defaultTakerBps = takerBps;
        defaultMakerBps = makerBps;
        emit DefaultFeesUpdated(takerBps, makerBps);
    }

    function setMarketFees(bytes32 marketId, uint16 takerBps, uint16 makerBps) external onlyRole(FEE_ADMIN_ROLE) {
        if (takerBps > MAX_TAKER_BPS || makerBps > MAX_MAKER_BPS) revert FeeTooHigh();
        marketTakerBps[marketId] = takerBps;
        marketMakerBps[marketId] = makerBps;
        marketFeeOverride[marketId] = true;
        emit MarketFeesUpdated(marketId, takerBps, makerBps);
    }

    function clearMarketFees(bytes32 marketId) external onlyRole(FEE_ADMIN_ROLE) {
        marketFeeOverride[marketId] = false;
        delete marketTakerBps[marketId];
        delete marketMakerBps[marketId];
    }

    function getFees(bytes32 marketId) external view returns (uint16 takerBps, uint16 makerBps) {
        if (marketFeeOverride[marketId]) {
            return (marketTakerBps[marketId], marketMakerBps[marketId]);
        }
        return (defaultTakerBps, defaultMakerBps);
    }

    /// @notice Quote fee amounts for a fill notional (quote token raw units).
    function quoteFees(bytes32 marketId, uint256 quoteNotional)
        external
        view
        returns (uint256 takerFee, uint256 makerFee)
    {
        (uint16 tBps, uint16 mBps) = this.getFees(marketId);
        takerFee = (quoteNotional * tBps) / 10_000;
        makerFee = (quoteNotional * mBps) / 10_000;
    }

    /// @notice Pull protocol fees from vault to treasury.
    function withdrawProtocolFees(address token, uint256 amount) external onlyRole(FEE_ADMIN_ROLE) {
        if (amount == 0) revert ZeroAmount();
        vault.withdrawProtocolFees(token, treasury, amount);
        emit FeesWithdrawn(token, treasury, amount);
    }
}
