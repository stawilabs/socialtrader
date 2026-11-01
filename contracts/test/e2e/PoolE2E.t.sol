// SPDX-License-Identifier: MIT
pragma solidity ^0.8.28;

import {PoolFixture} from "../unit/StrategyPool.t.sol";

/// @notice One full life of a group pool: join by permit, leader trades, member exits with a fee, member exits
///         through the queue, and the protocol keeps its taker fees.
contract PoolE2ETest is PoolFixture {
    uint256 internal bobPk;

    function setUp() public override {
        super.setUp();
        (, bobPk) = makeAddrAndKey("bob");
    }

    function _permit(address owner, uint256 pk, uint256 value, uint256 deadline)
        internal
        view
        returns (uint8 v, bytes32 r, bytes32 s)
    {
        bytes32 structHash = keccak256(
            abi.encode(
                keccak256("Permit(address owner,address spender,uint256 value,uint256 nonce,uint256 deadline)"),
                owner,
                address(pool),
                value,
                usdc.nonces(owner),
                deadline
            )
        );
        bytes32 digest = keccak256(abi.encodePacked("\x19\x01", usdc.DOMAIN_SEPARATOR(), structHash));
        return vm.sign(pk, digest);
    }

    function _joinWithPermit(address who, uint256 pk, uint256 amount) internal returns (uint256) {
        vm.prank(who);
        usdc.approve(address(pool), 0); // permit is the only approval
        uint256 deadline = block.timestamp + 1 hours;
        (uint8 v, bytes32 r, bytes32 s) = _permit(who, pk, amount, deadline);
        vm.prank(who);
        return pool.depositWithPermit(amount, who, deadline, v, r, s);
    }

    function test_e2e_joinTradeRedeem() public {
        // 1. Leader seeds the pool, members join with a single signature each.
        _deposit(leader, 1_000e6);
        assertEq(_joinWithPermit(alice, alicePk, 1_000e6), 1_000e6);
        assertEq(_joinWithPermit(bob, bobPk, 1_000e6), 1_000e6);
        assertEq(pool.totalShares(), 3_000e6);

        // 2. Leader buys 500 wS at 2 from mm, mm bids 2.2, leader sells: the pool books a profit.
        _leaderBuys(500e18, P2);
        _leaderSells(500e18, 2_200_000);
        assertEq(_poolBaseFree(), 0);
        uint256 nps = pool.navPerShare();
        assertGt(nps, 1e18, "profitable round trip");

        // 3. Alice exits while the pool is liquid: she pays the performance fee to the leader wallet.
        (uint256 aliceAssets, uint256 aliceFee) = pool.previewRedeem(1_000e6);
        assertGt(aliceFee, 0);
        uint256 leaderBefore = usdc.balanceOf(leader);
        uint256 aliceBefore = usdc.balanceOf(alice);
        vm.prank(alice);
        assertEq(pool.redeem(1_000e6, alice), aliceAssets);
        assertEq(usdc.balanceOf(alice) - aliceBefore, aliceAssets);
        assertEq(usdc.balanceOf(leader) - leaderBefore, aliceFee);
        assertEq(pool.hwmNavPerShare(), nps);
        // within one quote unit per share of rounding dust
        assertApproxEqAbs(pool.navPerShare(), nps, 1e18 / pool.totalShares() + 1, "fee leaves NAV per share unchanged");

        // 4. Leader goes almost fully into inventory; bob's redeem cannot be paid and queues.
        (,, uint256 mmClaimable) = vault.balanceOf(mm, address(wS));
        vm.prank(mm);
        vault.claimToFree(address(wS), mmClaimable); // mm frees the wS it bought back as maker
        uint256 freeQuote = _poolQuoteFree();
        uint128 buyAmount = uint128(freeQuote * 1e18 / P2 * 95 / 100);
        buyAmount -= buyAmount % 1e16;
        _leaderBuys(buyAmount, P2);
        vm.prank(bob);
        assertEq(pool.redeem(1_000e6, bob), 0, "queued");
        assertEq(pool.queuedRedeemTotalShares(), 1_000e6);
        assertEq(pool.shares(bob), 1_000e6);

        // 5. Leader sells inventory for the queue; anyone settles it.
        vm.prank(mm);
        book.placeLimit(true, P2, buyAmount);
        vm.prank(leader);
        assertEq(pool.sellInventoryForRedeems(buyAmount, P2, 5), buyAmount);
        (uint256 bobAssets,) = pool.previewRedeem(1_000e6);
        uint256 bobBefore = usdc.balanceOf(bob);
        vm.prank(alice);
        assertEq(pool.settleQueue(10), 1);
        assertEq(usdc.balanceOf(bob) - bobBefore, bobAssets);
        assertEq(pool.shares(bob), 0);
        assertEq(pool.queuedRedeemTotalShares(), 0);
        assertEq(pool.totalShares(), 1_000e6, "only the leader remains");

        // 6. Every pool trade was a taker fill: the protocol accrued fees the treasury can collect.
        uint256 protocolFees = vault.protocolFees(address(usdc));
        assertGt(protocolFees, 0);
        vm.prank(admin);
        fees.withdrawProtocolFees(address(usdc), protocolFees);
        assertEq(usdc.balanceOf(treasury), protocolFees);
        assertEq(
            usdc.balanceOf(address(vault)), vault.totalUserLiability(address(usdc)) + vault.protocolFees(address(usdc))
        );
        assertEq(wS.balanceOf(address(vault)), vault.totalUserLiability(address(wS)) + vault.protocolFees(address(wS)));
    }
}
