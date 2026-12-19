// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

import {Test} from "forge-std/Test.sol";
import {AssetVault} from "../../src/vault/AssetVault.sol";
import {FeeRouter} from "../../src/fees/FeeRouter.sol";
import {MockERC20} from "../../src/mocks/MockERC20.sol";

contract FeeRouterTest is Test {
    AssetVault internal vault;
    FeeRouter internal fees;
    MockERC20 internal usdc;
    address internal admin = makeAddr("admin");
    address internal treasury = makeAddr("treasury");

    function setUp() public {
        vm.startPrank(admin);
        usdc = new MockERC20("USDC", "USDC", 6);
        vault = new AssetVault(admin);
        fees = new FeeRouter(admin, vault, treasury);
        vault.grantRole(vault.FEE_CLAIMER_ROLE(), address(fees));
        vault.setTokenAllowed(address(usdc), true);
        vm.stopPrank();
    }

    function test_defaultFees() public view {
        (uint16 t, uint16 m) = fees.getFees(keccak256("X"));
        assertEq(t, 10);
        assertEq(m, 0);
    }

    function test_setMarketFees() public {
        bytes32 id = keccak256("M");
        vm.prank(admin);
        fees.setMarketFees(id, 20, 5);
        (uint16 t, uint16 m) = fees.getFees(id);
        assertEq(t, 20);
        assertEq(m, 5);
    }

    function test_feeCap() public {
        vm.prank(admin);
        vm.expectRevert(FeeRouter.FeeTooHigh.selector);
        fees.setDefaultFees(31, 0);
    }

    function test_quoteFees() public view {
        (uint256 tf, uint256 mf) = fees.quoteFees(bytes32(0), 10_000e6);
        assertEq(tf, 10e6); // 0.1% of 10000
        assertEq(mf, 0);
    }
}
