// SPDX-License-Identifier: Apache-2.0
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
        bytes4[] memory selectors = new bytes4[](11);
        selectors[0] = handler.deposit.selector;
        selectors[1] = handler.redeem.selector;
        selectors[2] = handler.settleQueue.selector;
        selectors[3] = handler.cancelQueued.selector;
        selectors[4] = handler.leaderBuy.selector;
        selectors[5] = handler.leaderSell.selector;
        selectors[6] = handler.washTrade.selector;
        selectors[7] = handler.strangerSellsInventory.selector;
        selectors[8] = handler.strangerCancelsForRedeems.selector;
        selectors[9] = handler.cancelSpam.selector;
        selectors[10] = handler.replaceLeader.selector;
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

    /// @dev The skin floor is enforced on every member deposit and every leader exit. The one legitimate way
    ///      below it is governance replacing the leader with someone who holds fewer shares (exits must never
    ///      freeze); while the floor is breached no member deposit may succeed.
    function invariant_leaderSkinHoldsOrNoMemberDepositsSinceReplacement() public view {
        uint256 total = pool.totalShares();
        uint256 leaderShares = pool.shares(pool.leader());
        if (total == 0 || leaderShares == total) return;
        bool holds = leaderShares * 10_000 >= uint256(pool.minLeaderSkinBps()) * total;
        if (!holds) {
            assertEq(handler.memberDepositsSinceReplace(), 0, "member deposited while the leader was below the floor");
        }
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

    function invariant_queueHeadNeverPassesLength() public view {
        assertLe(pool.queueHead(), pool.queueLength(), "queue head ran past the queue");
    }

    /// @dev The mark can never jump more than the per-block cap away from the last printed trade's trend:
    ///      between two blocks it moves at most MAX_MARK_MOVE_CAP_BPS, so it stays within the fuzzer's price range.
    function invariant_markWithinTradedRange() public view {
        uint256 m = pool.mark();
        if (m == 0) return;
        assertGe(m, 1_000_000 * 9500 / 10_000, "mark below the lowest tradable price minus one step");
        assertLe(m, 4_000_000 * 10_500 / 10_000, "mark above the highest tradable price plus one step");
    }
}
