// SPDX-License-Identifier: MIT
pragma solidity ^0.8.28;

import {PoolFixture} from "./StrategyPool.t.sol";
import {IStrategyPool} from "../../src/interfaces/IStrategyPool.sol";
import {StrategyPool} from "../../src/pool/StrategyPool.sol";

contract StrategyPoolRedeemTest is PoolFixture {
    // ------------------------------------------------------------------
    // Redeem with high-water-mark performance fee (Task 4)
    // ------------------------------------------------------------------

    function test_redeem_paysProRataFromFreeQuote() public {
        _deposit(leader, 1_000e6);
        _deposit(alice, 1_000e6);
        uint256 before = usdc.balanceOf(alice);
        vm.prank(alice);
        vm.expectEmit(true, true, false, true);
        emit IStrategyPool.Redeemed(alice, alice, 500e6, 500e6, 0, 1e18);
        uint256 got = pool.redeem(500e6, alice);
        assertEq(got, 500e6);
        assertEq(usdc.balanceOf(alice) - before, 500e6);
        assertEq(pool.totalShares(), 1_500e6);
        assertEq(pool.shares(alice), 500e6);
    }

    /// @dev Leader buys 100 wS at 2, mm then bids 2.2, leader sells: pool gains ~20 USDC minus fees.
    function _profitableRoundTrip() internal {
        _leaderBuys(100e18, P2);
        _leaderSells(100e18, 2_200_000);
    }

    function test_redeem_chargesFeeAboveHwm() public {
        _deposit(leader, 1_000e6);
        _deposit(alice, 1_000e6);
        _profitableRoundTrip();
        uint256 nps = pool.navPerShare();
        assertGt(nps, 1e18, "pool made a profit");
        (uint256 assets, uint256 fee) = pool.previewRedeem(1_000e6);
        uint256 expectedFee = (nps - 1e18) * 1_000e6 / 1e18 * 1000 / 10_000;
        assertEq(fee, expectedFee);
        assertEq(assets, 1_000e6 * pool.nav() / pool.totalShares() - fee);

        uint256 leaderBefore = usdc.balanceOf(leader);
        uint256 aliceBefore = usdc.balanceOf(alice);
        vm.prank(alice);
        vm.expectEmit(true, false, false, true);
        emit IStrategyPool.PerformanceFeePaid(leader, fee, nps);
        pool.redeem(1_000e6, alice);
        assertEq(usdc.balanceOf(leader) - leaderBefore, fee);
        assertEq(usdc.balanceOf(alice) - aliceBefore, assets);
        assertEq(pool.hwmNavPerShare(), nps);
    }

    function test_redeem_noFeeBelowHwm() public {
        _deposit(leader, 1_000e6);
        _deposit(alice, 1_000e6);
        _leaderBuys(100e18, P2);
        _leaderSells(100e18, 1_800_000); // loss
        assertLt(pool.navPerShare(), 1e18);
        (, uint256 fee) = pool.previewRedeem(100e6);
        assertEq(fee, 0);
        vm.prank(alice);
        pool.redeem(100e6, alice);
        assertEq(pool.hwmNavPerShare(), 1e18);
    }

    function test_redeem_navPerShareUnchangedAfterFee() public {
        _deposit(leader, 1_000e6);
        _deposit(alice, 1_000e6);
        _profitableRoundTrip();
        uint256 before = pool.navPerShare();
        vm.prank(alice);
        pool.redeem(400e6, alice);
        assertApproxEqAbs(pool.navPerShare(), before, 1);
    }

    function test_redeem_leaderCannotDropBelowSkin() public {
        _deposit(leader, 1_000e6);
        _deposit(alice, 9_000e6);
        vm.prank(leader);
        vm.expectRevert(StrategyPool.LeaderSkinTooLow.selector);
        pool.redeem(1, leader);
        vm.prank(alice);
        pool.redeem(9_000e6, alice);
        vm.prank(leader);
        pool.redeem(1_000e6, leader);
        assertEq(pool.totalShares(), 0);
    }

    function test_redeem_revertsInsufficientShares() public {
        _deposit(leader, 1_000e6);
        vm.prank(alice);
        vm.expectRevert(StrategyPool.InsufficientShares.selector);
        pool.redeem(1, alice);
    }

    function test_redeem_revertsZeroShares() public {
        _deposit(leader, 1_000e6);
        vm.prank(leader);
        vm.expectRevert(StrategyPool.ZeroAmount.selector);
        pool.redeem(0, leader);
    }

    // ------------------------------------------------------------------
    // Redeem queue (Task 5)
    // ------------------------------------------------------------------

    /// @dev alice deposits, leader turns most quote into inventory: alice's redeem cannot be paid from free quote.
    function _illiquidPool() internal {
        _deposit(leader, 1_000e6);
        _deposit(alice, 1_000e6);
        _leaderBuys(900e18, P2); // 1_800e6 + fee into wS; ~198e6 free quote left
    }

    function test_redeem_queuesWhenQuoteIlliquid() public {
        _illiquidPool();
        vm.prank(alice);
        vm.expectEmit(true, false, false, true);
        emit IStrategyPool.RedeemQueued(alice, 1_000e6, 0);
        uint256 got = pool.redeem(1_000e6, alice);
        assertEq(got, 0);
        assertEq(pool.queuedRedeemTotalShares(), 1_000e6);
        assertEq(pool.shares(alice), 1_000e6, "shares stay until settled");
        (address owner, uint256 qShares, uint64 requestedAt) = pool.queue(0);
        assertEq(owner, alice);
        assertEq(qShares, 1_000e6);
        assertEq(requestedAt, uint64(block.timestamp));
    }

    function test_settleQueue_paysInOrderAsLiquidityArrives() public {
        _illiquidPool();
        vm.prank(alice);
        pool.redeem(1_000e6, alice);
        assertEq(pool.settleQueue(10), 0, "nothing payable yet");

        _leaderSells(900e18, P2);
        uint256 before = usdc.balanceOf(alice);
        (uint256 expectedAssets,) = pool.previewRedeem(1_000e6);
        vm.prank(bob); // settlement is permissionless
        assertEq(pool.settleQueue(10), 1);
        assertEq(usdc.balanceOf(alice) - before, expectedAssets);
        assertEq(pool.shares(alice), 0);
        assertEq(pool.queuedRedeemTotalShares(), 0);
        assertEq(pool.queueHead(), 1);
    }

    function test_settleQueue_stopsAtFirstUnaffordable() public {
        _deposit(leader, 1_000e6);
        _deposit(alice, 1_000e6);
        _deposit(bob, 1_000e6);
        _leaderBuys(1_000e18, 2_900_000); // ~97e6 quote left of 3_000e6
        vm.prank(alice);
        pool.redeem(1_000e6, alice);
        vm.prank(bob);
        pool.redeem(1_000e6, bob);
        _leaderSells(350e18, 2_900_000); // frees ~1_014e6: enough for alice (~994e6), not bob
        assertEq(pool.settleQueue(10), 1);
        assertEq(pool.shares(alice), 0);
        assertEq(pool.shares(bob), 1_000e6);
        assertEq(pool.queueHead(), 1);
    }

    function test_cancelQueued_restoresFreedom() public {
        _illiquidPool();
        vm.prank(alice);
        pool.redeem(1_000e6, alice);
        vm.prank(bob);
        vm.expectRevert(StrategyPool.NotQueueOwner.selector);
        pool.cancelQueued(0);
        vm.prank(alice);
        vm.expectEmit(true, false, false, true);
        emit IStrategyPool.RedeemCancelled(alice, 0);
        pool.cancelQueued(0);
        assertEq(pool.queuedRedeemTotalShares(), 0);
        _leaderSells(900e18, P2);
        vm.prank(alice);
        assertGt(pool.redeem(1_000e6, alice), 0, "direct redeem works once liquid");
    }

    function test_queuedSharesCannotBeRedeemedTwice() public {
        _illiquidPool();
        vm.startPrank(alice);
        pool.redeem(1_000e6, alice);
        vm.expectRevert(StrategyPool.InsufficientShares.selector);
        pool.redeem(1, alice);
        vm.stopPrank();
    }

    function test_queue_anyoneCanSellInventoryAfterGrace() public {
        _illiquidPool();
        vm.prank(mm);
        book.placeLimit(true, P2, 900e18); // a bid for the inventory to hit
        vm.prank(bob);
        vm.expectRevert(StrategyPool.NothingQueued.selector);
        pool.sellInventoryForRedeems(900e18, P2, 5);

        vm.prank(alice);
        pool.redeem(1_000e6, alice);
        vm.prank(bob);
        vm.expectRevert(StrategyPool.TooEarly.selector);
        pool.sellInventoryForRedeems(900e18, P2, 5);

        vm.warp(block.timestamp + 24 hours + 1);
        vm.prank(bob);
        uint128 filled = pool.sellInventoryForRedeems(900e18, P2, 5);
        assertEq(filled, 900e18);
        assertEq(pool.settleQueue(10), 1);
    }

    function test_sellInventory_leaderAnytime_revertsWhenNothingQueued() public {
        _illiquidPool();
        vm.prank(mm);
        book.placeLimit(true, P2, 900e18);
        vm.prank(leader);
        vm.expectRevert(StrategyPool.NothingQueued.selector);
        pool.sellInventoryForRedeems(900e18, P2, 5);
    }
}
