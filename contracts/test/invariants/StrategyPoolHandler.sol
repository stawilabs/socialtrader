// SPDX-License-Identifier: MIT
pragma solidity ^0.8.28;

import {Test, Vm} from "forge-std/Test.sol";
import {AssetVault} from "../../src/vault/AssetVault.sol";
import {OrderBook} from "../../src/clob/OrderBook.sol";
import {MockERC20} from "../../src/mocks/MockERC20.sol";
import {StrategyPool} from "../../src/pool/StrategyPool.sol";

/// @notice Handler for StrategyPool invariants. Members and the leader deposit and redeem; the leader trades
///         against a market maker `mm` that quotes whichever side the leader needs on each call. Every external
///         call is wrapped so the suite runs with fail_on_revert = true.
contract StrategyPoolHandler is Test {
    bytes32 internal constant REDEEMED_SIG = keccak256("Redeemed(address,address,uint256,uint256,uint256,uint256)");

    StrategyPool public pool;
    OrderBook public book;
    AssetVault public vault;
    MockERC20 public usdc;
    MockERC20 public wS;
    address public leader;
    address public mm;

    /// @dev Everyone who may hold shares: leader first, then members.
    address[] public actors;

    uint256 public totalDeposited;
    uint256 public totalPaidOut;
    uint256 public totalFees;
    /// @dev Quote minted to `mm` by the handler; mm's realised loss is minted - current holdings.
    uint256 public mmQuoteMinted;

    uint256 internal constant LOT = 1e16;
    uint128 internal constant MIN_PRICE = 1_000_000; // 1 USDC
    uint128 internal constant MAX_PRICE = 4_000_000; // 4 USDC
    uint128 internal constant TICK = 10_000;

    constructor(
        StrategyPool pool_,
        OrderBook book_,
        AssetVault vault_,
        MockERC20 usdc_,
        MockERC20 wS_,
        address leader_,
        address mm_,
        address[] memory members,
        uint256 mmQuoteFunded
    ) {
        pool = pool_;
        book = book_;
        vault = vault_;
        usdc = usdc_;
        wS = wS_;
        leader = leader_;
        mm = mm_;
        actors.push(leader_);
        for (uint256 i = 0; i < members.length; i++) {
            actors.push(members[i]);
        }
        mmQuoteMinted = mmQuoteFunded;
    }

    function actorCount() external view returns (uint256) {
        return actors.length;
    }

    function _actor(uint256 seed) internal view returns (address) {
        return actors[seed % actors.length];
    }

    // ------------------------------------------------------------------
    // Member actions
    // ------------------------------------------------------------------

    function deposit(uint256 actorSeed, uint256 amount) external {
        address who = _actor(actorSeed);
        amount = bound(amount, 1, 10_000e6);
        usdc.mint(who, amount);
        vm.startPrank(who);
        usdc.approve(address(pool), amount);
        try pool.deposit(amount, who, 0) {
            totalDeposited += amount;
        } catch {}
        vm.stopPrank();
    }

    function redeem(uint256 actorSeed, uint256 shareSeed) external {
        address who = _actor(actorSeed);
        uint256 available = pool.shares(who) - pool.queuedShares(who);
        if (available == 0) return;
        uint256 amount = bound(shareSeed, 1, available);
        vm.recordLogs();
        vm.prank(who);
        try pool.redeem(amount, who, 0) {} catch {}
        _accountRedeemed();
    }

    function settleQueue() external {
        vm.recordLogs();
        try pool.settleQueue(10) {} catch {}
        _accountRedeemed();
    }

    function cancelQueued(uint256 actorSeed) external {
        address who = _actor(actorSeed);
        if (pool.queuedShares(who) == 0) return;
        uint256 head = pool.queueHead();
        uint256 len = pool.queueLength();
        for (uint256 i = head; i < len; i++) {
            (address owner, uint256 qShares,) = pool.queue(i);
            if (owner == who && qShares != 0) {
                vm.prank(who);
                try pool.cancelQueued(i) {} catch {}
                return;
            }
        }
    }

    // ------------------------------------------------------------------
    // Leader trading against mm
    // ------------------------------------------------------------------

    /// @dev mm rests an ask for exactly `amount`, the leader lifts it IOC; any residual mm order is cancelled.
    function leaderBuy(uint256 amountSeed, uint256 priceSeed) external {
        uint128 price = _price(priceSeed);
        (uint256 freeQuote,,) = vault.balanceOf(address(pool), address(usdc));
        // taker fee is 10 bps; leave headroom so the IOC does not fail on the fee
        uint256 maxBase = freeQuote * 1e18 / price * 990 / 1000;
        uint128 amount = _lots(amountSeed, maxBase);
        if (amount == 0) return;

        _ensureMmBase(amount);
        vm.prank(mm);
        uint64 askId;
        try book.placeLimit(false, price, amount) returns (uint64 id) {
            askId = id;
        } catch {
            return;
        }
        vm.prank(leader);
        try pool.placeIoc(true, price, amount, 5) {} catch {}
        vm.prank(mm);
        try book.cancel(askId) {} catch {}
    }

    /// @dev mm rests a bid for exactly `amount`, the leader hits it IOC; any residual mm order is cancelled.
    function leaderSell(uint256 amountSeed, uint256 priceSeed) external {
        uint128 price = _price(priceSeed);
        (uint256 freeBase,,) = vault.balanceOf(address(pool), address(wS));
        uint128 amount = _lots(amountSeed, freeBase);
        if (amount == 0) return;

        _ensureMmQuote(uint256(amount) * price / 1e18 + 1e6);
        vm.prank(mm);
        uint64 bidId;
        try book.placeLimit(true, price, amount) returns (uint64 id) {
            bidId = id;
        } catch {
            return;
        }
        vm.prank(leader);
        try pool.placeIoc(false, price, amount, 5) {} catch {}
        vm.prank(mm);
        try book.cancel(bidId) {} catch {}
    }

    // ------------------------------------------------------------------
    // Ghost helpers
    // ------------------------------------------------------------------

    /// @dev Sum every Redeemed event since the last recordLogs into the payout and fee ghosts.
    function _accountRedeemed() internal {
        Vm.Log[] memory logs = vm.getRecordedLogs();
        for (uint256 i = 0; i < logs.length; i++) {
            if (logs[i].emitter != address(pool) || logs[i].topics[0] != REDEEMED_SIG) continue;
            (, uint256 assets, uint256 fee,) = abi.decode(logs[i].data, (uint256, uint256, uint256, uint256));
            totalPaidOut += assets;
            totalFees += fee;
        }
    }

    function _price(uint256 seed) internal pure returns (uint128) {
        uint128 p = uint128(bound(seed, MIN_PRICE, MAX_PRICE));
        return p - (p % TICK);
    }

    /// @dev A lot-aligned base amount in [1 lot, maxBase]; 0 when even one lot does not fit.
    function _lots(uint256 seed, uint256 maxBase) internal pure returns (uint128) {
        if (maxBase < LOT) return 0;
        uint256 lots = bound(seed, 1, maxBase / LOT);
        if (lots > 100_000) lots = 100_000; // keep notional sane: at most 1_000 wS per fill
        return uint128(lots * LOT);
    }

    function _ensureMmBase(uint256 need) internal {
        (uint256 free,,) = vault.balanceOf(mm, address(wS));
        if (free >= need) return;
        uint256 top = need - free;
        wS.mint(mm, top);
        vm.startPrank(mm);
        wS.approve(address(vault), top);
        vault.deposit(address(wS), top);
        vm.stopPrank();
    }

    function _ensureMmQuote(uint256 need) internal {
        (uint256 free,,) = vault.balanceOf(mm, address(usdc));
        if (free >= need) return;
        uint256 top = need - free;
        usdc.mint(mm, top);
        mmQuoteMinted += top;
        vm.startPrank(mm);
        usdc.approve(address(vault), top);
        vault.deposit(address(usdc), top);
        vm.stopPrank();
    }

    /// @notice Sum of shares across every actor (the only addresses that can ever receive shares).
    function sumShares() external view returns (uint256 total) {
        for (uint256 i = 0; i < actors.length; i++) {
            total += pool.shares(actors[i]);
        }
    }

    /// @notice Quote mm holds now across wallet and vault buckets.
    function mmQuoteHoldings() external view returns (uint256) {
        (uint256 f, uint256 r, uint256 c) = vault.balanceOf(mm, address(usdc));
        return usdc.balanceOf(mm) + f + r + c;
    }
}
