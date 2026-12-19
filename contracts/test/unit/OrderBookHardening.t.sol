// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

import {Test} from "forge-std/Test.sol";
import {AssetVault} from "../../src/vault/AssetVault.sol";
import {FeeRouter} from "../../src/fees/FeeRouter.sol";
import {MarketRegistry} from "../../src/clob/MarketRegistry.sol";
import {OrderBook} from "../../src/clob/OrderBook.sol";
import {FeatureGate} from "../../src/upgrade/FeatureGate.sol";
import {IFeatureGate} from "../../src/interfaces/IFeatureGate.sol";
import {MockERC20} from "../../src/mocks/MockERC20.sol";

/// @notice Regression tests for the defects found in the 2026-11-01 audit of OrderBook matching.
contract OrderBookHardeningTest is Test {
    AssetVault internal vault;
    FeeRouter internal fees;
    MarketRegistry internal registry;
    FeatureGate internal gate;
    OrderBook internal book;
    MockERC20 internal usdc;
    MockERC20 internal wS;

    address internal admin = makeAddr("admin");
    address internal treasury = makeAddr("treasury");
    address internal alice = makeAddr("alice");
    address internal bob = makeAddr("bob");
    address internal carol = makeAddr("carol");

    bytes32 internal constant MARKET = keccak256("S_USDC");
    uint128 internal constant PRICE_2 = 2e6;
    uint128 internal constant PRICE_1 = 1e6;
    uint64 internal constant LOT = 1e16;
    uint8 internal constant MAX_LEVELS = 5;

    function setUp() public {
        vm.startPrank(admin);
        usdc = new MockERC20("USDC", "USDC", 6);
        wS = new MockERC20("wS", "wS", 18);
        vault = new AssetVault(admin);
        fees = new FeeRouter(admin, vault, treasury);
        registry = new MarketRegistry(admin);
        gate = new FeatureGate(admin);
        gate.setFeature(gate.FEATURE_MATCHING(), true);
        vault.setTokenAllowed(address(usdc), true);
        vault.setTokenAllowed(address(wS), true);
        vault.grantRole(vault.FEE_CLAIMER_ROLE(), address(fees));
        book = new OrderBook(
            admin, vault, fees, registry, IFeatureGate(address(gate)), MARKET, address(wS), address(usdc)
        );
        vault.grantRole(vault.OPERATOR_ADMIN_ROLE(), admin);
        vault.setMarketOperator(address(book), MARKET, address(wS), address(usdc), true);
        registry.registerMarket(MARKET, address(wS), address(usdc), address(book), LOT, 1e6, 32, 50_000, MAX_LEVELS);
        fees.setDefaultFees(10, 0);
        vm.stopPrank();
        _fund(alice);
        _fund(bob);
        _fund(carol);
    }

    function _fund(address user) internal {
        usdc.mint(user, 100_000_000e6);
        wS.mint(user, 100_000e18);
        vm.startPrank(user);
        usdc.approve(address(vault), type(uint256).max);
        wS.approve(address(vault), type(uint256).max);
        vault.deposit(address(usdc), 100_000_000e6);
        vault.deposit(address(wS), 100_000e18);
        vm.stopPrank();
    }

    // ------------------------------------------------------------------
    // Self-trade prevention must terminate when only own orders remain
    // ------------------------------------------------------------------

    function test_selfTrade_twoOwnOrdersAloneAtLevel_restsInsteadOfLooping() public {
        vm.startPrank(alice);
        book.placeLimit(false, PRICE_2, 1e18);
        book.placeLimit(false, PRICE_2, 1e18);
        uint256 gasBefore = gasleft();
        uint64 bidId = book.placeLimit(true, PRICE_2 + 1e5, 1e18);
        uint256 gasUsed = gasBefore - gasleft();
        vm.stopPrank();

        assertGt(bidId, 0, "crossing buy must rest, not match own orders");
        assertLt(gasUsed, 1_000_000, "self-trade skip must be bounded");
        assertEq(book.bestBid(), PRICE_2 + 1e5);
        assertEq(book.levelDepth(false, PRICE_2), 2e18, "own asks untouched");
    }

    function test_selfTrade_ownOrdersBehindOthers_fillsOthersThenRests() public {
        vm.prank(bob);
        book.placeLimit(false, PRICE_2, 1e18);
        vm.startPrank(alice);
        book.placeLimit(false, PRICE_2, 1e18);
        book.placeLimit(false, PRICE_2, 1e18);
        uint64 bidId = book.placeLimit(true, PRICE_2, 3e18);
        vm.stopPrank();

        assertGt(bidId, 0);
        (,,, uint128 remaining,) = book.getOrder(bidId);
        assertEq(remaining, 2e18, "took bob's 1e18, rested the rest");
        assertEq(book.levelDepth(false, PRICE_2), 2e18, "alice's asks still resting");
    }

    // ------------------------------------------------------------------
    // Fills per transaction are bounded by maxLevelsPerTx (fills, not levels)
    // ------------------------------------------------------------------

    function test_fillCap_iocStopsAfterMaxFills() public {
        vm.startPrank(bob);
        for (uint256 i = 0; i < 8; i++) {
            book.placeLimit(false, PRICE_2, 1e18);
        }
        vm.stopPrank();

        vm.prank(alice);
        (uint128 filled,,) = book.placeIoc(true, PRICE_2, 8e18, MAX_LEVELS);
        assertEq(filled, uint128(MAX_LEVELS) * 1e18, "IOC fills at most maxLevelsPerTx orders");
        assertEq(book.levelDepth(false, PRICE_2), 3e18);
    }

    function test_fillCap_limitRevertsWhenStillCrossingAfterCap() public {
        vm.startPrank(bob);
        for (uint256 i = 0; i < 8; i++) {
            book.placeLimit(false, PRICE_2, 1e18);
        }
        vm.stopPrank();

        vm.prank(alice);
        vm.expectRevert(OrderBook.FillCapReached.selector);
        book.placeLimit(true, PRICE_2, 8e18);
    }

    function test_fillCap_limitRestsWhenBookExhaustedBeforeCap() public {
        vm.startPrank(bob);
        book.placeLimit(false, PRICE_2, 1e18);
        book.placeLimit(false, PRICE_2, 1e18);
        vm.stopPrank();

        vm.prank(alice);
        uint64 id = book.placeLimit(true, PRICE_2, 3e18);
        assertGt(id, 0);
        (,,, uint128 remaining,) = book.getOrder(id);
        assertEq(remaining, 1e18);
    }

    // ------------------------------------------------------------------
    // Cancel is O(1) and correct at any depth in a level
    // ------------------------------------------------------------------

    function test_cancel_middleOfLevel_preservesFifoAndDepth() public {
        vm.startPrank(bob);
        uint64 first = book.placeLimit(false, PRICE_2, 1e18);
        uint64 middle = book.placeLimit(false, PRICE_2, 2e18);
        uint64 last = book.placeLimit(false, PRICE_2, 3e18);
        book.cancel(middle);
        vm.stopPrank();

        assertEq(book.levelDepth(false, PRICE_2), 4e18);

        vm.prank(alice);
        (uint128 filled,,) = book.placeIoc(true, PRICE_2, 4e18, MAX_LEVELS);
        assertEq(filled, 4e18, "remaining two orders fully matched");
        (,,,, bool firstActive) = book.getOrder(first);
        (,,,, bool lastActive) = book.getOrder(last);
        assertFalse(firstActive);
        assertFalse(lastActive);
        assertEq(book.bestAsk(), 0, "level removed once empty");
    }

    function test_cancel_tailOfLevel_thenEnqueueStillLinks() public {
        vm.startPrank(bob);
        book.placeLimit(false, PRICE_2, 1e18);
        uint64 tail = book.placeLimit(false, PRICE_2, 1e18);
        book.cancel(tail);
        uint64 newTail = book.placeLimit(false, PRICE_2, 1e18);
        vm.stopPrank();

        assertEq(book.levelDepth(false, PRICE_2), 2e18);
        vm.prank(alice);
        (uint128 filled,,) = book.placeIoc(true, PRICE_2, 2e18, MAX_LEVELS);
        assertEq(filled, 2e18);
        (,,,, bool active) = book.getOrder(newTail);
        assertFalse(active, "order enqueued after a tail cancel must be reachable by matching");
    }

    function test_cancel_deepInLevel_isConstantGas() public {
        // 20 makers x 30 orders = 600 orders at one price; the old implementation gave up after 512 hops.
        uint64 deepest;
        for (uint256 m = 0; m < 20; m++) {
            address maker = makeAddr(string(abi.encodePacked("maker", vm.toString(m))));
            _fund(maker);
            vm.startPrank(maker);
            for (uint256 i = 0; i < 30; i++) {
                deepest = book.placeLimit(false, PRICE_2, 1e18);
            }
            vm.stopPrank();
        }
        (address owner,,,,) = book.getOrder(deepest);
        uint128 depthBefore = book.levelDepth(false, PRICE_2);

        vm.prank(owner);
        uint256 gasBefore = gasleft();
        book.cancel(deepest);
        uint256 gasUsed = gasBefore - gasleft();

        assertLt(gasUsed, 150_000, "cancel must not walk the level");
        assertEq(book.levelDepth(false, PRICE_2), depthBefore - 1e18);
    }

    // ------------------------------------------------------------------
    // A paused market must never accept an order that would cross
    // ------------------------------------------------------------------

    function test_matchingPaused_crossingLimitReverts() public {
        vm.prank(alice);
        book.placeLimit(false, PRICE_2, 1e18);
        vm.prank(admin);
        registry.setMatchingPaused(MARKET, true);

        vm.prank(bob);
        vm.expectRevert(OrderBook.MatchingIsPaused.selector);
        book.placeLimit(true, PRICE_2, 1e18);
    }

    function test_matchingPaused_nonCrossingLimitRests() public {
        vm.prank(alice);
        book.placeLimit(false, PRICE_2, 1e18);
        vm.prank(admin);
        registry.setMatchingPaused(MARKET, true);

        vm.prank(bob);
        uint64 id = book.placeLimit(true, PRICE_1, 1e18);
        assertGt(id, 0);
        assertEq(book.bestBid(), PRICE_1);
    }

    // ------------------------------------------------------------------
    // A maker remainder whose notional rounds to zero must not brick the level
    // ------------------------------------------------------------------

    function test_dustMakerRemainder_isCancelledAndLevelStaysTradeable() public {
        uint128 lowPrice = 99; // 1 lot (1e16) * 99 / 1e18 = 0 quote units
        vm.prank(bob);
        uint64 makerId = book.placeLimit(false, lowPrice, 2e22); // notional 1.98e6 >= minNotional
        // carol takes everything but one lot, leaving a dust remainder on bob's order
        vm.prank(carol);
        book.placeIoc(true, lowPrice, 2e22 - 1e16, MAX_LEVELS);
        (,,, uint128 dust, bool activeBefore) = book.getOrder(makerId);
        assertEq(dust, 1e16);
        assertTrue(activeBefore);

        // alice crossing the dust must succeed; dust order is cancelled and its reserve released
        vm.prank(alice);
        uint64 aliceId = book.placeLimit(true, lowPrice, 2e22);
        assertGt(aliceId, 0, "alice's order rests after clearing dust");
        (,,,, bool activeAfter) = book.getOrder(makerId);
        assertFalse(activeAfter, "dust maker order cancelled");
        assertEq(vault.marketReservedOf(bob, address(wS), MARKET), 0, "dust reserve released to bob");
        assertEq(book.bestAsk(), 0);
    }

    // ------------------------------------------------------------------
    // Cancel must release exactly what is still reserved, even when per-fill
    // rounding left a remainder larger than quoteFor(remaining)
    // ------------------------------------------------------------------

    function test_cancel_releasesExactReservedQuoteDespiteRounding() public {
        uint128 price = 1e8 + 50; // 1 lot = 1000000.5 quote -> floors to 1000000
        vm.prank(bob);
        uint64 bidId = book.placeLimit(true, price, 3e16); // reserves floor(3000001.5) = 3000001
        vm.prank(alice);
        book.placeIoc(false, price, 1e16, MAX_LEVELS); // maker pays 1000000
        vm.prank(carol);
        book.placeIoc(false, price, 1e16, MAX_LEVELS); // maker pays 1000000
        (, uint256 reservedBefore,) = vault.balanceOf(bob, address(usdc));
        assertEq(reservedBefore, 1_000_001, "one unit of rounding dust remains reserved");

        vm.prank(bob);
        book.cancel(bidId);
        (, uint256 reservedAfter,) = vault.balanceOf(bob, address(usdc));
        assertEq(reservedAfter, 0, "cancel releases the exact remaining reserve");
    }

    // ------------------------------------------------------------------
    // Resting far from the top of book must not cost O(levels) when a hint is given
    // ------------------------------------------------------------------

    function test_placeLimitHinted_boundsInsertionGas() public {
        // Absolute gas figures move between forge releases (1.7 under-reported cold storage reads), so this
        // pins the property rather than a number: a hinted insert at the tail of a 30-level ladder and one
        // at the tail of a 180-level ladder cost the same, while the unhinted walk grows with depth.
        uint128 worst = PRICE_2;
        uint256 hintedShallow;
        uint256 unhintedShallow;
        uint256 hintedDeep;
        uint256 unhintedDeep;
        for (uint256 m = 0; m < 6; m++) {
            address maker = makeAddr(string(abi.encodePacked("lvl", vm.toString(m))));
            _fund(maker);
            vm.startPrank(maker);
            for (uint256 i = 0; i < 30; i++) {
                worst += 1e4;
                book.placeLimit(false, worst, 1e18);
            }
            vm.stopPrank();
            if (m == 0 || m == 5) {
                // Same maker, same shape each time: an unhinted rest (warms alice's slots, measures the walk)
                // followed by a hinted rest one tick worse.
                vm.startPrank(alice);
                uint256 g0 = gasleft();
                book.placeLimit(false, worst + 1e4, 1e18);
                uint256 unhinted = g0 - gasleft();
                uint256 g1 = gasleft();
                uint64 id = book.placeLimitHinted(false, worst + 2e4, 1e18, worst + 1e4);
                uint256 hinted = g1 - gasleft();
                vm.stopPrank();
                assertGt(id, 0);
                worst += 2e4;
                if (m == 0) (hintedShallow, unhintedShallow) = (hinted, unhinted);
                else (hintedDeep, unhintedDeep) = (hinted, unhinted);
            }
        }

        assertApproxEqRel(hintedDeep, hintedShallow, 0.05e18, "hinted insertion is constant cost");
        // 150 extra levels to walk; a hop is at least one warm SLOAD (100 gas) even in the cheapest accounting.
        assertGe(unhintedDeep, unhintedShallow + 150 * 100, "unhinted insertion walks the book");
        assertGt(unhintedDeep, hintedDeep, "hint must skip the level walk");
        (uint128[] memory ap,,,) = _asks(200);
        assertEq(ap[183], worst, "inserted at the correct position");
    }

    function test_placeLimitHinted_wrongHintFallsBackToWalk() public {
        vm.startPrank(alice);
        book.placeLimit(false, PRICE_2, 1e18);
        book.placeLimit(false, PRICE_2 + 2e4, 1e18);
        // hint points at a level that is not adjacent to the new price; result must still be sorted
        uint64 id = book.placeLimitHinted(false, PRICE_2 + 1e4, 1e18, PRICE_2 + 2e4);
        vm.stopPrank();
        assertGt(id, 0);
        (uint128[] memory ap,,,) = _asks(3);
        assertEq(ap[0], PRICE_2);
        assertEq(ap[1], PRICE_2 + 1e4);
        assertEq(ap[2], PRICE_2 + 2e4);
    }

    function test_placeLimitHinted_marketableOrderStillMatches() public {
        vm.prank(bob);
        book.placeLimit(false, PRICE_2, 1e18);
        vm.prank(alice);
        uint64 id = book.placeLimitHinted(true, PRICE_2, 1e18, 0);
        assertEq(id, 0, "fully matched as taker");
        assertEq(book.bestAsk(), 0);
    }

    function _asks(uint8 limit)
        internal
        view
        returns (uint128[] memory, uint128[] memory, uint128[] memory, uint128[] memory)
    {
        (uint128[] memory bp, uint128[] memory bs, uint128[] memory ap, uint128[] memory asz) = book.topOfBook(limit);
        return (ap, asz, bp, bs);
    }

    // ------------------------------------------------------------------
    // Dust rule applies to the maker's remainder only, never to a taker's remainder
    // ------------------------------------------------------------------

    function test_dust_takerRemainderDoesNotCancelMaker() public {
        uint128 lowPrice = 99;
        vm.startPrank(bob);
        book.placeLimit(false, lowPrice, 2e22);
        uint64 maker2 = book.placeLimit(false, lowPrice, 2e22);
        vm.stopPrank();
        // taker takes maker1 fully and is left with one dust lot that would round to zero quote against maker2
        vm.prank(alice);
        book.placeIoc(true, lowPrice, 2e22 + 1e16, MAX_LEVELS);
        (,,, uint128 rem, bool active) = book.getOrder(maker2);
        assertTrue(active, "maker2 must survive a taker's dust remainder");
        assertEq(rem, 2e22);
    }
}
