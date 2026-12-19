// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

import {Test} from "forge-std/Test.sol";
import {AssetVault} from "../../src/vault/AssetVault.sol";
import {FeatureGate} from "../../src/upgrade/FeatureGate.sol";
import {NoopHook} from "../../src/hooks/NoopHook.sol";
import {MockERC20} from "../../src/mocks/MockERC20.sol";

contract AssetVaultTest is Test {
    AssetVault internal vault;
    FeatureGate internal gate;
    NoopHook internal noop;
    MockERC20 internal usdc;
    MockERC20 internal wS;

    address internal admin = makeAddr("admin");
    address internal alice = makeAddr("alice");
    address internal bob = makeAddr("bob");
    address internal operator = makeAddr("operator");
    address internal operator2 = makeAddr("operator2");
    address internal stranger = makeAddr("stranger");
    address internal feeSink = makeAddr("feeSink");

    bytes32 internal constant MARKET = keccak256("S_USDC");
    bytes32 internal constant MARKET2 = keccak256("WETH_USDC");

    uint256 internal constant ONE = 1e6;
    uint256 internal constant ONE_S = 1e18;

    function setUp() public {
        vm.startPrank(admin);
        gate = new FeatureGate(admin);
        noop = new NoopHook();
        vault = new AssetVault(admin);
        usdc = new MockERC20("USD Coin", "USDC", 6);
        wS = new MockERC20("Wrapped S", "wS", 18);

        vault.setTokenAllowed(address(usdc), true);
        vault.setTokenAllowed(address(wS), true);
        vault.grantRole(vault.OPERATOR_ADMIN_ROLE(), admin);
        vault.setMarketOperator(operator, MARKET, address(wS), address(usdc), true);
        vault.grantRole(vault.FEE_CLAIMER_ROLE(), admin);
        vault.setDepositHook(address(noop));
        gate.setFeature(gate.FEATURE_MATCHING(), true);
        vm.stopPrank();

        usdc.mint(alice, 1_000_000 * ONE);
        usdc.mint(bob, 1_000_000 * ONE);
        wS.mint(alice, 1_000_000 * ONE_S);
        wS.mint(bob, 1_000_000 * ONE_S);
    }

    function _deposit(address user, MockERC20 token, uint256 amount) internal {
        vm.startPrank(user);
        token.approve(address(vault), amount);
        vault.deposit(address(token), amount);
        vm.stopPrank();
    }

    /// @dev Credit `quoteAmt` USDC claimable to `maker` the only way the vault allows: through a settled fill.
    function _fillGivingClaimable(address maker, address taker, uint256 quoteAmt) internal {
        _deposit(maker, wS, ONE_S);
        _deposit(taker, usdc, quoteAmt);
        vm.startPrank(operator);
        vault.reserve(maker, address(wS), ONE_S);
        vault.reserve(taker, address(usdc), quoteAmt);
        vault.settleFill(maker, taker, address(wS), address(usdc), ONE_S, quoteAmt, true, 0, 0, address(0), MARKET);
        vm.stopPrank();
    }

    function test_deposit_creditsFreeAndHoldsToken() public {
        _deposit(alice, usdc, 100 * ONE);
        (uint256 freeBal, uint256 reservedBal, uint256 claimableBal) = vault.balanceOf(alice, address(usdc));
        assertEq(freeBal, 100 * ONE);
        assertEq(reservedBal, 0);
        assertEq(claimableBal, 0);
        assertEq(usdc.balanceOf(address(vault)), 100 * ONE);
        assertEq(vault.totalUserLiability(address(usdc)), 100 * ONE);
    }

    function test_deposit_revertsWhenTokenNotAllowed() public {
        MockERC20 junk = new MockERC20("Junk", "JNK", 18);
        junk.mint(alice, 1e18);
        vm.startPrank(alice);
        junk.approve(address(vault), 1e18);
        vm.expectRevert(AssetVault.TokenNotAllowed.selector);
        vault.deposit(address(junk), 1e18);
        vm.stopPrank();
    }

    function test_deposit_revertsZeroAmount() public {
        vm.prank(alice);
        vm.expectRevert(AssetVault.ZeroAmount.selector);
        vault.deposit(address(usdc), 0);
    }

    function test_deposit_revertsWhenPaused() public {
        vm.prank(admin);
        vault.setDepositsPaused(true);
        vm.startPrank(alice);
        usdc.approve(address(vault), ONE);
        vm.expectRevert(AssetVault.DepositsArePaused.selector);
        vault.deposit(address(usdc), ONE);
        vm.stopPrank();
    }

    function test_deposit_revertsWhenTvlCapExceeded() public {
        vm.prank(admin);
        vault.setTvlCap(address(usdc), 50 * ONE);
        _deposit(alice, usdc, 50 * ONE);
        vm.startPrank(bob);
        usdc.approve(address(vault), ONE);
        vm.expectRevert(AssetVault.TvlCapExceeded.selector);
        vault.deposit(address(usdc), ONE);
        vm.stopPrank();
    }

    function test_deposit_tvlCapZeroMeansUnlimited() public {
        vm.prank(admin);
        vault.setTvlCap(address(usdc), 0);
        _deposit(alice, usdc, 500_000 * ONE);
        (uint256 freeBal,,) = vault.balanceOf(alice, address(usdc));
        assertEq(freeBal, 500_000 * ONE);
    }

    function test_withdraw_freeOnly() public {
        _deposit(alice, usdc, 100 * ONE);
        vm.prank(operator);
        vault.reserve(alice, address(usdc), 40 * ONE);

        vm.prank(alice);
        vault.withdraw(address(usdc), 60 * ONE);

        (uint256 freeBal, uint256 reservedBal,) = vault.balanceOf(alice, address(usdc));
        assertEq(freeBal, 0);
        assertEq(reservedBal, 40 * ONE);
        assertEq(usdc.balanceOf(alice), 1_000_000 * ONE - 40 * ONE);
    }

    function test_withdraw_revertsIfTouchesReserved() public {
        _deposit(alice, usdc, 100 * ONE);
        vm.prank(operator);
        vault.reserve(alice, address(usdc), 40 * ONE);

        vm.prank(alice);
        vm.expectRevert(AssetVault.InsufficientFree.selector);
        vault.withdraw(address(usdc), 61 * ONE);
    }

    function test_withdraw_revertsWhenPaused() public {
        _deposit(alice, usdc, 10 * ONE);
        vm.prank(admin);
        vault.setWithdrawalsPaused(true);
        vm.prank(alice);
        vm.expectRevert(AssetVault.WithdrawalsArePaused.selector);
        vault.withdraw(address(usdc), ONE);
    }

    function test_reserve_and_release_roundTrip() public {
        _deposit(alice, usdc, 100 * ONE);
        vm.startPrank(operator);
        vault.reserve(alice, address(usdc), 25 * ONE);
        vault.release(alice, address(usdc), 10 * ONE);
        vm.stopPrank();
        (uint256 freeBal, uint256 reservedBal,) = vault.balanceOf(alice, address(usdc));
        assertEq(freeBal, 85 * ONE);
        assertEq(reservedBal, 15 * ONE);
        assertEq(vault.marketReservedOf(alice, address(usdc), MARKET), 15 * ONE);
        assertEq(vault.totalUserLiability(address(usdc)), 100 * ONE);
    }

    function test_reserve_revertsUnauthorized() public {
        _deposit(alice, usdc, 10 * ONE);
        vm.prank(stranger);
        vm.expectRevert();
        vault.reserve(alice, address(usdc), ONE);
    }

    function test_reserve_revertsInsufficientFree() public {
        _deposit(alice, usdc, 10 * ONE);
        vm.prank(operator);
        vm.expectRevert(AssetVault.InsufficientFree.selector);
        vault.reserve(alice, address(usdc), 11 * ONE);
    }

    function test_crossMarket_cannotDebitOtherMarketReserve() public {
        MockERC20 weth = new MockERC20("WETH", "WETH", 18);
        vm.startPrank(admin);
        vault.setTokenAllowed(address(weth), true);
        vault.setMarketOperator(operator2, MARKET2, address(weth), address(usdc), true);
        vm.stopPrank();

        _deposit(alice, usdc, 100 * ONE);
        // Market1 reserves USDC for alice
        vm.prank(operator);
        vault.reserve(alice, address(usdc), 50 * ONE);

        // Market2 must NOT be able to reclass/release market1 locks
        vm.prank(operator2);
        vm.expectRevert(AssetVault.InsufficientReserved.selector);
        vault.release(alice, address(usdc), 1 * ONE);

        // Market2 can reserve free remainder under its own market
        vm.prank(operator2);
        vault.reserve(alice, address(usdc), 20 * ONE);
        assertEq(vault.marketReservedOf(alice, address(usdc), MARKET), 50 * ONE);
        assertEq(vault.marketReservedOf(alice, address(usdc), MARKET2), 20 * ONE);
    }

    function test_claimToFree_movesClaimableToFree() public {
        _fillGivingClaimable(bob, alice, 20 * ONE);

        (uint256 bobFree,, uint256 bobClm) = vault.balanceOf(bob, address(usdc));
        assertEq(bobFree, 0);
        assertEq(bobClm, 20 * ONE);

        vm.prank(bob);
        vault.claimToFree(address(usdc), 20 * ONE);
        (bobFree,, bobClm) = vault.balanceOf(bob, address(usdc));
        assertEq(bobFree, 20 * ONE);
        assertEq(bobClm, 0);

        vm.prank(bob);
        vault.withdraw(address(usdc), 20 * ONE);
        assertEq(usdc.balanceOf(bob), 1_000_000 * ONE + 20 * ONE);
    }

    function test_claimToFree_revertsOverClaimable() public {
        _deposit(alice, usdc, 10 * ONE);
        vm.prank(alice);
        vm.expectRevert(AssetVault.InsufficientClaimable.selector);
        vault.claimToFree(address(usdc), ONE);
    }

    function test_claimToFree_revertsWhenPaused() public {
        _fillGivingClaimable(bob, alice, 5 * ONE);
        vm.prank(admin);
        vault.setClaimToFreePaused(true);
        vm.prank(bob);
        vm.expectRevert(AssetVault.ClaimToFreeIsPaused.selector);
        vault.claimToFree(address(usdc), 5 * ONE);
    }

    function test_settleFill_takerBuy_takerPaysFee() public {
        // Maker alice sells 10 wS; taker bob buys with 100 USDC notional + 1 USDC fee
        _deposit(alice, wS, 10 * ONE_S);
        _deposit(bob, usdc, 101 * ONE);

        vm.startPrank(operator);
        vault.reserve(alice, address(wS), 10 * ONE_S);
        vault.reserve(bob, address(usdc), 101 * ONE); // notional + taker fee

        vault.settleFill(
            alice,
            bob,
            address(wS),
            address(usdc),
            10 * ONE_S,
            100 * ONE,
            true,
            1 * ONE, // taker fee
            0,
            feeSink,
            MARKET
        );
        vm.stopPrank();

        (,, uint256 aClmQ) = vault.balanceOf(alice, address(usdc));
        (uint256 bFreeB,,) = vault.balanceOf(bob, address(wS));
        (uint256 bFreeQ, uint256 bResQ,) = vault.balanceOf(bob, address(usdc));

        // Maker receives full notional when makerFee=0 (taker pays fee on top)
        assertEq(aClmQ, 100 * ONE);
        assertEq(bFreeB, 10 * ONE_S);
        assertEq(bFreeQ, 0);
        assertEq(bResQ, 0);
        assertEq(vault.protocolFees(address(usdc)), 1 * ONE);

        vm.prank(alice);
        vault.claimToFree(address(usdc), 100 * ONE);
        vm.prank(alice);
        vault.withdraw(address(usdc), 100 * ONE);
        assertEq(usdc.balanceOf(alice), 1_000_000 * ONE + 100 * ONE);
    }

    function test_settleFill_takerBuy_makerFeeReducesMakerProceeds() public {
        _deposit(alice, wS, 10 * ONE_S);
        _deposit(bob, usdc, 102 * ONE);

        vm.startPrank(operator);
        vault.reserve(alice, address(wS), 10 * ONE_S);
        vault.reserve(bob, address(usdc), 101 * ONE); // 100 + 1 takerFee

        vault.settleFill(
            alice, bob, address(wS), address(usdc), 10 * ONE_S, 100 * ONE, true, 1 * ONE, 2 * ONE, feeSink, MARKET
        );
        vm.stopPrank();

        (,, uint256 aClmQ) = vault.balanceOf(alice, address(usdc));
        assertEq(aClmQ, 98 * ONE); // 100 - 2 maker fee
        assertEq(vault.protocolFees(address(usdc)), 3 * ONE);
    }

    function test_settleFill_takerSell() public {
        _deposit(alice, usdc, 100 * ONE);
        _deposit(bob, wS, 10 * ONE_S);

        vm.startPrank(operator);
        vault.reserve(alice, address(usdc), 100 * ONE);
        vault.reserve(bob, address(wS), 10 * ONE_S);

        vault.settleFill(
            alice, bob, address(wS), address(usdc), 10 * ONE_S, 100 * ONE, false, 2 * ONE, 0, feeSink, MARKET
        );
        vm.stopPrank();

        (,, uint256 aClmB) = vault.balanceOf(alice, address(wS));
        (uint256 bFreeQ,,) = vault.balanceOf(bob, address(usdc));
        assertEq(aClmB, 10 * ONE_S);
        assertEq(bFreeQ, 98 * ONE);
        assertEq(vault.protocolFees(address(usdc)), 2 * ONE);
    }

    function test_settleFill_revertsInsufficientReserved() public {
        _deposit(alice, wS, 10 * ONE_S);
        _deposit(bob, usdc, 50 * ONE);
        vm.startPrank(operator);
        vault.reserve(alice, address(wS), 10 * ONE_S);
        vault.reserve(bob, address(usdc), 50 * ONE);
        vm.expectRevert(AssetVault.InsufficientReserved.selector);
        vault.settleFill(alice, bob, address(wS), address(usdc), 10 * ONE_S, 100 * ONE, true, 0, 0, feeSink, MARKET);
        vm.stopPrank();
    }

    function test_settleFill_revertsMakerFeeExceedsQuote() public {
        _deposit(alice, wS, 1 * ONE_S);
        _deposit(bob, usdc, 20 * ONE);
        vm.startPrank(operator);
        vault.reserve(alice, address(wS), 1 * ONE_S);
        vault.reserve(bob, address(usdc), 20 * ONE);
        vm.expectRevert(AssetVault.InvalidSettle.selector);
        vault.settleFill(
            alice, bob, address(wS), address(usdc), 1 * ONE_S, 10 * ONE, true, 0, 11 * ONE, feeSink, MARKET
        );
        vm.stopPrank();
    }

    function test_settleFill_revertsUnauthorized() public {
        _deposit(alice, wS, 1 * ONE_S);
        _deposit(bob, usdc, 10 * ONE);
        vm.prank(operator);
        vault.reserve(alice, address(wS), 1 * ONE_S);
        vm.prank(operator);
        vault.reserve(bob, address(usdc), 10 * ONE);
        vm.prank(stranger);
        vm.expectRevert();
        vault.settleFill(alice, bob, address(wS), address(usdc), 1 * ONE_S, 10 * ONE, true, 0, 0, feeSink, MARKET);
    }

    function test_settleFill_revertsMarketMismatch() public {
        _deposit(alice, wS, 1 * ONE_S);
        _deposit(bob, usdc, 10 * ONE);
        vm.startPrank(operator);
        vault.reserve(alice, address(wS), 1 * ONE_S);
        vault.reserve(bob, address(usdc), 10 * ONE);
        vm.expectRevert(AssetVault.MarketMismatch.selector);
        vault.settleFill(alice, bob, address(wS), address(usdc), 1 * ONE_S, 10 * ONE, true, 0, 0, feeSink, MARKET2);
        vm.stopPrank();
    }

    function test_withdrawProtocolFees() public {
        _deposit(alice, wS, 1 * ONE_S);
        _deposit(bob, usdc, 105 * ONE);
        vm.startPrank(operator);
        vault.reserve(alice, address(wS), 1 * ONE_S);
        vault.reserve(bob, address(usdc), 105 * ONE);
        vault.settleFill(
            alice, bob, address(wS), address(usdc), 1 * ONE_S, 100 * ONE, true, 5 * ONE, 0, feeSink, MARKET
        );
        vm.stopPrank();

        assertEq(vault.protocolFees(address(usdc)), 5 * ONE);
        vm.prank(admin);
        vault.withdrawProtocolFees(address(usdc), feeSink, 5 * ONE);
        assertEq(usdc.balanceOf(feeSink), 5 * ONE);
        assertEq(vault.protocolFees(address(usdc)), 0);
    }

    function test_solvency_holdsAfterComplexFlow() public {
        _deposit(alice, usdc, 200 * ONE);
        _deposit(alice, wS, 20 * ONE_S);
        _deposit(bob, usdc, 200 * ONE);
        _deposit(bob, wS, 20 * ONE_S);

        vm.startPrank(operator);
        vault.reserve(alice, address(wS), 5 * ONE_S);
        vault.reserve(bob, address(usdc), 51 * ONE); // 50 + 1 taker fee
        vault.settleFill(
            alice, bob, address(wS), address(usdc), 5 * ONE_S, 50 * ONE, true, 1 * ONE, 1 * ONE, feeSink, MARKET
        );
        vm.stopPrank();

        assertEq(
            usdc.balanceOf(address(vault)), vault.totalUserLiability(address(usdc)) + vault.protocolFees(address(usdc))
        );
        assertEq(wS.balanceOf(address(vault)), vault.totalUserLiability(address(wS)) + vault.protocolFees(address(wS)));
    }

    function test_featureGate_defaultsFalse() public view {
        assertFalse(gate.enabled(gate.FEATURE_STRATEGY_POOL()));
        assertTrue(gate.enabled(gate.FEATURE_MATCHING()));
    }

    function test_featureGate_onlyAdmin() public {
        bytes32 featureId = gate.FEATURE_COPY_MODE_B();
        vm.prank(stranger);
        vm.expectRevert();
        gate.setFeature(featureId, true);
        assertFalse(gate.enabled(featureId));
    }

    function test_noopHook_doesNotRevertOnDeposit() public {
        _deposit(alice, usdc, ONE);
    }

    function test_setMarketOperator_revoke() public {
        vm.prank(admin);
        vault.setMarketOperator(operator, MARKET, address(wS), address(usdc), false);
        _deposit(alice, usdc, 10 * ONE);
        vm.prank(operator);
        vm.expectRevert();
        vault.reserve(alice, address(usdc), ONE);
    }
}
