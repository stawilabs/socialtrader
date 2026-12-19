// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

import {Test} from "forge-std/Test.sol";
import {IAccessControl} from "@openzeppelin/contracts/access/IAccessControl.sol";
import {AssetVault} from "../../src/vault/AssetVault.sol";
import {MockERC20} from "../../src/mocks/MockERC20.sol";

/// @notice Privilege boundaries for the vault after the 2026-11-01 audit:
///         operator binding is its own role (held by the factory, never a hot key), and an admin can
///         free reserves stranded by a revoked operator but never while that operator is live.
contract VaultGovernanceTest is Test {
    AssetVault internal vault;
    MockERC20 internal usdc;
    MockERC20 internal wS;

    address internal admin = makeAddr("admin");
    address internal marketAdmin = makeAddr("marketAdmin");
    address internal factory = makeAddr("factory");
    address internal operator = makeAddr("operator");
    address internal user = makeAddr("user");
    bytes32 internal constant MARKET = keccak256("S_USDC");

    function setUp() public {
        vm.startPrank(admin);
        vault = new AssetVault(admin);
        usdc = new MockERC20("USDC", "USDC", 6);
        wS = new MockERC20("wS", "wS", 18);
        vault.setTokenAllowed(address(usdc), true);
        vault.setTokenAllowed(address(wS), true);
        vault.grantRole(vault.MARKET_ADMIN_ROLE(), marketAdmin);
        vault.grantRole(vault.OPERATOR_ADMIN_ROLE(), factory);
        vm.stopPrank();

        usdc.mint(user, 1_000e6);
        vm.startPrank(user);
        usdc.approve(address(vault), type(uint256).max);
        vault.deposit(address(usdc), 1_000e6);
        vm.stopPrank();
    }

    function _bind(bool allowed) internal {
        vm.prank(factory);
        vault.setMarketOperator(operator, MARKET, address(wS), address(usdc), allowed);
    }

    function test_deployer_doesNotHoldOperatorAdmin() public view {
        assertFalse(vault.hasRole(vault.OPERATOR_ADMIN_ROLE(), admin), "operator binding must be granted explicitly");
    }

    function test_setMarketOperator_rejectsMarketAdmin() public {
        bytes memory expected = abi.encodeWithSelector(
            IAccessControl.AccessControlUnauthorizedAccount.selector, marketAdmin, vault.OPERATOR_ADMIN_ROLE()
        );
        vm.prank(marketAdmin);
        vm.expectRevert(expected);
        vault.setMarketOperator(operator, MARKET, address(wS), address(usdc), true);
    }

    function test_setMarketOperator_allowsOperatorAdmin() public {
        _bind(true);
        assertTrue(vault.hasRole(vault.MARKET_OPERATOR_ROLE(), operator));
    }

    function test_forceRelease_revertsWhileOperatorActive() public {
        _bind(true);
        vm.prank(operator);
        vault.reserve(user, address(usdc), 100e6);

        vm.prank(admin);
        vm.expectRevert(AssetVault.OperatorStillActive.selector);
        vault.forceRelease(user, address(usdc), MARKET, 100e6);
    }

    function test_forceRelease_afterRevoke_returnsReservedToFree() public {
        _bind(true);
        vm.prank(operator);
        vault.reserve(user, address(usdc), 100e6);
        _bind(false);

        vm.prank(admin);
        vault.forceRelease(user, address(usdc), MARKET, 100e6);

        (uint256 free, uint256 reserved,) = vault.balanceOf(user, address(usdc));
        assertEq(free, 1_000e6);
        assertEq(reserved, 0);
        assertEq(vault.marketReservedOf(user, address(usdc), MARKET), 0);
    }

    function test_forceRelease_requiresDefaultAdmin() public {
        _bind(true);
        vm.prank(operator);
        vault.reserve(user, address(usdc), 100e6);
        _bind(false);

        bytes memory expected = abi.encodeWithSelector(
            IAccessControl.AccessControlUnauthorizedAccount.selector, marketAdmin, vault.DEFAULT_ADMIN_ROLE()
        );
        vm.prank(marketAdmin);
        vm.expectRevert(expected);
        vault.forceRelease(user, address(usdc), MARKET, 100e6);
    }

    function test_forceRelease_cannotExceedMarketReserve() public {
        _bind(true);
        vm.prank(operator);
        vault.reserve(user, address(usdc), 100e6);
        _bind(false);

        vm.prank(admin);
        vm.expectRevert(AssetVault.InsufficientReserved.selector);
        vault.forceRelease(user, address(usdc), MARKET, 101e6);
    }

    function test_rebinding_operatorToNewMarket_isRejectedWhileReservesExist() public {
        _bind(true);
        vm.prank(operator);
        vault.reserve(user, address(usdc), 100e6);

        // Re-pointing a live operator at a different market would orphan the existing reserves.
        vm.prank(factory);
        vm.expectRevert(AssetVault.OperatorStillActive.selector);
        vault.setMarketOperator(operator, keccak256("OTHER"), address(wS), address(usdc), true);
    }
}
