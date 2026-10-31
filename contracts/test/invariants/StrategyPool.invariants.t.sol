// SPDX-License-Identifier: MIT
pragma solidity ^0.8.28;

import {PoolFixture} from "../unit/StrategyPool.t.sol";
import {StrategyPoolHandler} from "./StrategyPoolHandler.sol";

/// @notice Share accounting, payout bounds, leader skin and vault solvency hold under random member and leader
///         activity. The fixture funds `mm` with 1_000_000 USDC in the vault; the handler tops it up as needed.
contract StrategyPoolInvariants is PoolFixture {
    StrategyPoolHandler internal handler;
    address internal carol = makeAddr("carol");

    function setUp() public override {
        super.setUp();
        address[] memory members = new address[](3);
        members[0] = alice;
        members[1] = bob;
        members[2] = carol;
        handler = new StrategyPoolHandler(pool, book, vault, usdc, wS, leader, mm, members, 1_000_000e6);

        targetContract(address(handler));
        bytes4[] memory selectors = new bytes4[](6);
        selectors[0] = handler.deposit.selector;
        selectors[1] = handler.redeem.selector;
        selectors[2] = handler.settleQueue.selector;
        selectors[3] = handler.cancelQueued.selector;
        selectors[4] = handler.leaderBuy.selector;
        selectors[5] = handler.leaderSell.selector;
        targetSelector(FuzzSelector({addr: address(handler), selectors: selectors}));
    }

    function invariant_sharesSumEqualsTotal() public view {
        assertEq(handler.sumShares(), pool.totalShares(), "sum(shares) != totalShares");
        assertLe(pool.queuedRedeemTotalShares(), pool.totalShares(), "queued > total");
    }

    /// @dev Quote is conserved: everything the pool ever paid out (to members and as leader fees) came from
    ///      deposits or from mm's realised loss on the other side of the leader's trades.
    function invariant_poolNeverPaysMoreThanNav() public view {
        uint256 held = handler.mmQuoteHoldings();
        uint256 minted = handler.mmQuoteMinted();
        uint256 mmLoss = minted > held ? minted - held : 0;
        assertLe(
            handler.totalPaidOut() + handler.totalFees(),
            handler.totalDeposited() + mmLoss,
            "pool paid out more than deposits plus realised gains"
        );
    }

    function invariant_leaderSkinHoldsWhenMembersPresent() public view {
        uint256 total = pool.totalShares();
        uint256 leaderShares = pool.shares(leader);
        if (total == 0 || leaderShares == total) return;
        assertGe(
            leaderShares * 10_000, uint256(pool.minLeaderSkinBps()) * total, "leader below skin floor with members"
        );
    }

    function invariant_vaultSolvencyHolds() public view {
        assertEq(
            usdc.balanceOf(address(vault)),
            vault.totalUserLiability(address(usdc)) + vault.protocolFees(address(usdc)),
            "usdc: held != owed"
        );
        assertEq(
            wS.balanceOf(address(vault)),
            vault.totalUserLiability(address(wS)) + vault.protocolFees(address(wS)),
            "wS: held != owed"
        );
    }
}
