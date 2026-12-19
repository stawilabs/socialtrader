// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

import {PoolFixture} from "./StrategyPool.t.sol";
import {IStrategyPool} from "../../src/interfaces/IStrategyPool.sol";
import {StrategyPool} from "../../src/pool/StrategyPool.sol";
import {OrderBook} from "../../src/clob/OrderBook.sol";

/// @notice Regression tests for the adversarial review of StrategyPool (2026-11-01).
contract StrategyPoolAdversarialTest is PoolFixture {
    address internal attackerA = makeAddr("attackerA");
    address internal attackerB = makeAddr("attackerB");

    function setUp() public override {
        super.setUp();
        _fundWallet(attackerA);
        _fundWallet(attackerB);
        vm.startPrank(attackerA);
        vault.deposit(address(usdc), 100_000e6);
        vault.deposit(address(wS), 100e18);
        vm.stopPrank();
        vm.startPrank(attackerB);
        vault.deposit(address(usdc), 100_000e6);
        vault.deposit(address(wS), 100e18);
        vm.stopPrank();
    }

    /// @dev A and B wash-trade one lot to move lastTradePrice to `price` within the current block.
    function _washTo(uint128 price) internal {
        vm.prank(attackerA);
        book.placeLimit(true, price, 10e18);
        vm.prank(attackerB);
        book.placeIoc(false, price, 10e18, 5);
        assertEq(book.lastTradePrice(), price);
    }

    // ------------------------------------------------------------------
    // 1. NAV mark cannot be moved freely within a block; deposits/redeems have slippage bounds
    // ------------------------------------------------------------------

    function test_mark_movesAtMostFiveHundredBpsPerBlock() public {
        _deposit(leader, 1_000e6);
        _leaderBuys(100e18, P2); // mark = 2e6
        assertEq(pool.mark(), P2);
        _washTo(1_000_000); // halve the last trade price inside the same block
        pool.pokeMark();
        assertEq(pool.mark(), P2, "the mark never moves within the block it was set");
        vm.roll(block.number + 1);
        pool.pokeMark();
        assertEq(pool.mark(), uint256(P2) * 9500 / 10_000, "at most 5% per block");
        vm.roll(block.number + 20);
        pool.pokeMark();
        assertEq(pool.mark(), 1_000_000, "converges to the real price over blocks");
    }

    function test_mark_washDepositRedeemCannotExtractMoreThanBound() public {
        _deposit(leader, 1_000e6);
        _deposit(alice, 1_000e6);
        _leaderBuys(500e18, P2); // ~1_000e6 of inventory, ~1_000e6 free quote
        uint256 navBefore = pool.nav();

        // Attacker crashes the printed price, deposits, restores it, redeems — all in one block.
        _washTo(200_000);
        vm.prank(attackerA);
        uint256 shares = pool.deposit(1_000e6, attackerA, 0);
        _washTo(P2);
        vm.prank(attackerA);
        uint256 got = pool.redeem(shares, attackerA, 0);

        // With a 5%/block mark clamp the extraction is bounded by 5% of the inventory fraction.
        uint256 maxGain = navBefore / 2 * 500 / 10_000;
        assertLe(got, 1_000e6 + maxGain, "extraction bounded by the mark clamp");
    }

    function test_deposit_slippageGuard() public {
        _deposit(leader, 1_000e6);
        uint256 expected = pool.previewDeposit(100e6);
        vm.prank(alice);
        vm.expectRevert(StrategyPool.SlippageExceeded.selector);
        pool.deposit(100e6, alice, expected + 1);
        vm.prank(alice);
        pool.deposit(100e6, alice, expected);
    }

    function test_redeem_slippageGuard() public {
        _deposit(leader, 1_000e6);
        _deposit(alice, 1_000e6);
        (uint256 expected,) = pool.previewRedeem(100e6);
        vm.prank(alice);
        vm.expectRevert(StrategyPool.SlippageExceeded.selector);
        pool.redeem(100e6, alice, expected + 1);
        vm.prank(alice);
        assertEq(pool.redeem(100e6, alice, expected), expected);
    }

    // ------------------------------------------------------------------
    // 2. Permissionless inventory sale is price-banded and sized to the queue
    // ------------------------------------------------------------------

    function _illiquidWithQueued() internal returns (uint256 queuedShares) {
        _deposit(leader, 1_000e6);
        _deposit(alice, 1_000e6);
        _leaderBuys(900e18, P2);
        vm.prank(alice);
        pool.redeem(1_000e6, alice, 0);
        queuedShares = 1_000e6;
        vm.warp(block.timestamp + 24 hours + 1);
    }

    function test_sellInventory_nonLeaderPriceMustBeNearMark() public {
        _illiquidWithQueued();
        vm.prank(mm);
        book.placeLimit(true, 1_000_000, 900e18); // a bid far below the 2e6 mark
        vm.prank(bob);
        vm.expectRevert(StrategyPool.PriceOutOfBand.selector);
        pool.sellInventoryForRedeems(900e18, 1_000_000, 5);
    }

    function test_sellInventory_sizeClampedToQueuedNeed() public {
        _illiquidWithQueued();
        vm.prank(mm);
        book.placeLimit(true, P2, 900e18);
        vm.prank(bob);
        uint128 filled = pool.sellInventoryForRedeems(900e18, P2, 5);
        // alice's queued 1_000e6 shares are worth ~half the pool (~999e6 quote) ≈ 500 wS at 2e6; sold ≤ that + 1%
        assertLt(filled, 450e18, "sale sized to what the queue still needs, not the whole inventory");
        assertGt(filled, 350e18);
    }

    function test_sellInventory_revertsWhenPaused() public {
        _illiquidWithQueued();
        vm.prank(admin);
        pool.setPaused(true);
        vm.prank(mm);
        book.placeLimit(true, P2, 900e18);
        vm.prank(bob);
        vm.expectRevert(StrategyPool.Paused.selector);
        pool.sellInventoryForRedeems(100e18, P2, 5);
    }

    // ------------------------------------------------------------------
    // 3. Replacing the leader never freezes member exits
    // ------------------------------------------------------------------

    function test_replaceLeader_membersCanStillRedeem() public {
        _deposit(leader, 1_000e6);
        _deposit(alice, 1_000e6);
        address fresh = makeAddr("freshLeader");
        vm.startPrank(admin);
        pool.setPaused(true);
        pool.replaceLeader(fresh);
        pool.setPaused(false);
        vm.stopPrank();
        vm.prank(alice);
        assertEq(pool.redeem(1_000e6, alice, 0), 1_000e6, "member exits even though the new leader holds nothing");
        vm.prank(leader);
        assertEq(pool.redeem(1_000e6, leader, 0), 1_000e6, "old leader is a plain member now");
    }

    // ------------------------------------------------------------------
    // 4. Dead queue entries cannot brick settlement
    // ------------------------------------------------------------------

    function test_queue_spamCancelDoesNotBrickSettle() public {
        _deposit(leader, 1_000e6);
        _deposit(alice, 1_000e6);
        _deposit(bob, 1_000e6);
        _leaderBuys(1_000e18, 2_900_000); // ~97e6 free: a 1_000e6-share redeem must queue
        vm.startPrank(alice);
        for (uint256 i = 0; i < 200; i++) {
            assertEq(pool.redeem(1_000e6, alice, 0), 0);
            pool.cancelQueued(pool.queueLength() - 1);
        }
        vm.stopPrank();
        vm.prank(bob);
        pool.redeem(1_000e6, bob, 0); // live entry behind 200 dead ones
        _leaderSells(1_000e18, 2_900_000);

        uint256 gasBefore = gasleft();
        uint256 settled = pool.settleQueue(10);
        uint256 used = gasBefore - gasleft();
        assertLt(used, 2_000_000, "bounded work per call");
        if (settled == 0) {
            // head must have advanced; a few more bounded calls finish the job
            for (uint256 i = 0; i < 30 && pool.shares(bob) != 0; i++) {
                pool.settleQueue(10);
            }
        }
        assertEq(pool.shares(bob), 0, "bob eventually paid");
        assertEq(pool.queuedRedeemTotalShares(), 0);
    }

    // ------------------------------------------------------------------
    // 5. Quote locked as claimable or in resting orders can be freed by anyone (after grace for orders)
    // ------------------------------------------------------------------

    function test_claimToFree_isPermissionless() public {
        _deposit(leader, 1_000e6);
        _leaderBuys(100e18, P2);
        vm.prank(leader);
        pool.placeLimit(false, P2 + 1e5, 50e18);
        vm.prank(mm);
        book.placeIoc(true, P2 + 1e5, 50e18, 5);
        (,, uint256 claimable) = vault.balanceOf(address(pool), address(usdc));
        assertGt(claimable, 0);
        vm.prank(alice);
        pool.claimToFree(address(usdc), claimable);
        (,, claimable) = vault.balanceOf(address(pool), address(usdc));
        assertEq(claimable, 0);
    }

    function test_cancelForRedeems_afterGraceAnyoneCancelsRestingOrders() public {
        _deposit(leader, 1_000e6);
        _deposit(alice, 1_000e6);
        vm.prank(leader);
        uint64 id = pool.placeLimit(true, 1_000_000, 1_500e18); // locks 1_500e6 of the 2_000e6 quote in a bid
        vm.prank(alice);
        assertEq(pool.redeem(1_000e6, alice, 0), 0, "queued: free quote is locked in the order");
        vm.prank(bob);
        vm.expectRevert(StrategyPool.TooEarly.selector);
        pool.cancelForRedeems(id);
        vm.warp(block.timestamp + 24 hours + 1);
        vm.prank(bob);
        pool.cancelForRedeems(id);
        assertEq(pool.settleQueue(10), 1);
        assertEq(pool.shares(alice), 0);
    }

    // ------------------------------------------------------------------
    // 6. Performance fee accrues on pool-level gains and cannot be ratcheted away
    // ------------------------------------------------------------------

    function test_fee_dustRedeemCannotResetHwm() public {
        _deposit(leader, 1_000e6);
        _deposit(alice, 1_000e6);
        _leaderBuys(100e18, P2);
        _leaderSells(100e18, 2_200_000); // ~+20e6 profit
        uint256 leaderBefore = pool.shares(leader);
        vm.prank(alice);
        pool.redeem(50, alice, 0); // dust redeem crystallises the fee for the WHOLE pool
        uint256 feeShares = pool.shares(leader) - leaderBefore;
        assertGt(feeShares, 0, "leader received fee shares on pool-level profit");
        // fee value ≈ 10% of profit (≈2e6), expressed in shares at current NAV
        uint256 feeValue = feeShares * pool.nav() / pool.totalShares();
        assertApproxEqRel(feeValue, 2_000_000, 0.15e18);
        assertApproxEqRel(pool.hwmNavPerShare(), pool.navPerShare(), 1e9);
        // a later large redeem pays no extra fee but has already been diluted
        (, uint256 feeField) = pool.previewRedeem(900e6);
        assertEq(feeField, 0);
    }

    function test_fee_notChargedTwiceOnSameGain() public {
        _deposit(leader, 1_000e6);
        _deposit(alice, 1_000e6);
        _leaderBuys(100e18, P2);
        _leaderSells(100e18, 2_200_000);
        pool.crystallizeFee();
        uint256 after1 = pool.shares(leader);
        pool.crystallizeFee();
        assertEq(pool.shares(leader), after1, "no fee without new gain");
    }

    // ------------------------------------------------------------------
    // 7. FIFO: nobody is paid ahead of earlier queued requests
    // ------------------------------------------------------------------

    function test_redeem_queuesBehindEarlierRequests() public {
        _deposit(leader, 1_000e6);
        _deposit(alice, 1_000e6);
        _deposit(bob, 1_000e6);
        _leaderBuys(1_000e18, 2_900_000); // ~97e6 free
        vm.prank(alice);
        assertEq(pool.redeem(1_000e6, alice, 0), 0, "alice queued");
        _leaderSells(50e18, 2_900_000); // frees ~145e6: enough for a 50e6 redeem, not for alice
        vm.prank(bob);
        assertEq(pool.redeem(50e6, bob, 0), 0, "bob must queue behind alice, not jump the line");
        assertEq(pool.queuedRedeemTotalShares(), 1_050e6);
    }

    // ------------------------------------------------------------------
    // 8. Leader orders are banded against the mark
    // ------------------------------------------------------------------

    function test_leader_orderPriceBand() public {
        _deposit(leader, 1_000e6);
        vm.prank(leader);
        pool.placeLimit(true, 1_000_000, 1e18); // no mark yet: anything goes (and this does not cross mm)
        _leaderBuys(10e18, P2); // mark 2e6
        vm.startPrank(leader);
        vm.expectRevert(StrategyPool.PriceOutOfBand.selector);
        pool.placeLimit(false, P2 * 2, 1e18); // +100%
        vm.expectRevert(StrategyPool.PriceOutOfBand.selector);
        pool.placeIoc(false, P2 / 2, 1e18, 5); // -50%
        pool.placeLimit(false, P2 * 115 / 100, 1e18); // +15% ok (band 20%)
        vm.stopPrank();
    }

    // ------------------------------------------------------------------
    // 10. Paused pool: redeems still allowed, settle allowed, deposits/trading blocked (documented)
    // ------------------------------------------------------------------

    function test_paused_redeemStillWorks() public {
        _deposit(leader, 1_000e6);
        _deposit(alice, 1_000e6);
        vm.prank(admin);
        pool.setPaused(true);
        vm.prank(alice);
        assertEq(pool.redeem(1_000e6, alice, 0), 1_000e6);
    }
}
