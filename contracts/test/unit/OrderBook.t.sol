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

contract OrderBookTest is Test {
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
    uint128 internal constant PRICE_3 = 3e6;

    uint64 internal constant LOT = 1e16;
    uint256 internal constant MIN_NOTIONAL = 1e6;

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
        vault.grantRole(vault.FEE_CLAIMER_ROLE(), admin);

        book = new OrderBook(
            admin, vault, fees, registry, IFeatureGate(address(gate)), MARKET, address(wS), address(usdc)
        );
        vault.grantRole(vault.OPERATOR_ADMIN_ROLE(), admin);
        vault.setMarketOperator(address(book), MARKET, address(wS), address(usdc), true);

        registry.registerMarket(MARKET, address(wS), address(usdc), address(book), LOT, MIN_NOTIONAL, 32, 50_000, 5);
        fees.setDefaultFees(10, 0);
        vm.stopPrank();

        _fund(alice);
        _fund(bob);
        _fund(carol);
    }

    function _fund(address user) internal {
        usdc.mint(user, 1_000_000e6);
        wS.mint(user, 1_000_000e18);
        vm.startPrank(user);
        usdc.approve(address(vault), type(uint256).max);
        wS.approve(address(vault), type(uint256).max);
        vault.deposit(address(usdc), 100_000e6);
        vault.deposit(address(wS), 10_000e18);
        vm.stopPrank();
    }

    function test_placeLimit_restsOnBook() public {
        vm.prank(alice);
        uint64 id = book.placeLimit(false, PRICE_2, 1e18);
        assertTrue(id > 0);
        assertEq(book.bestAsk(), PRICE_2);
        assertEq(book.levelDepth(false, PRICE_2), 1e18);
        (, uint256 resB,) = vault.balanceOf(alice, address(wS));
        assertEq(resB, 1e18);
    }

    function test_placeLimit_bidRest() public {
        vm.prank(bob);
        uint64 id = book.placeLimit(true, PRICE_1, 1e18);
        assertTrue(id > 0);
        assertEq(book.bestBid(), PRICE_1);
        (, uint256 resQ,) = vault.balanceOf(bob, address(usdc));
        assertEq(resQ, 1e6);
    }

    function test_match_limitCross_takerPaysFee() public {
        vm.prank(alice);
        book.placeLimit(false, PRICE_2, 2e18);

        uint256 bobUsdcBefore = 0;
        (bobUsdcBefore,,) = vault.balanceOf(bob, address(usdc));

        vm.prank(bob);
        uint64 restId = book.placeLimit(true, PRICE_2, 1e18);
        assertEq(restId, 0);

        (uint256 bobBase,,) = vault.balanceOf(bob, address(wS));
        assertEq(bobBase, 10_000e18 + 1e18);

        // Maker gets full notional; fee paid by taker on top
        (,, uint256 aliceClmQ) = vault.balanceOf(alice, address(usdc));
        uint256 quoteAmt = 2e6;
        uint256 fee = quoteAmt * 10 / 10_000;
        assertEq(aliceClmQ, quoteAmt);
        assertEq(vault.protocolFees(address(usdc)), fee);

        (uint256 bobUsdcAfter,,) = vault.balanceOf(bob, address(usdc));
        assertEq(bobUsdcBefore - bobUsdcAfter, quoteAmt + fee);

        assertEq(book.levelDepth(false, PRICE_2), 1e18);
        assertEq(book.lastTradePrice(), PRICE_2);
    }

    function test_cancel_releasesReserve() public {
        vm.prank(alice);
        uint64 id = book.placeLimit(false, PRICE_3, 5e18);
        (uint256 freeBefore, uint256 resBefore,) = vault.balanceOf(alice, address(wS));
        assertEq(resBefore, 5e18);

        vm.prank(alice);
        book.cancel(id);

        (uint256 freeAfter, uint256 resAfter,) = vault.balanceOf(alice, address(wS));
        assertEq(resAfter, 0);
        assertEq(freeAfter, freeBefore + 5e18);
        assertEq(book.bestAsk(), 0);
    }

    function test_partialFill_thenCancel() public {
        vm.prank(alice);
        uint64 id = book.placeLimit(false, PRICE_2, 3e18);

        vm.prank(bob);
        book.placeLimit(true, PRICE_2, 1e18);

        (,,, uint128 rem, bool active) = book.getOrder(id);
        assertTrue(active);
        assertEq(rem, 2e18);

        vm.prank(alice);
        book.cancel(id);
        (, uint256 resB,) = vault.balanceOf(alice, address(wS));
        assertEq(resB, 0);
        (,, uint256 clmQ) = vault.balanceOf(alice, address(usdc));
        assertGt(clmQ, 0);
    }

    function test_ioc_takesAndDoesNotRest() public {
        vm.prank(alice);
        book.placeLimit(false, PRICE_2, 1e18);

        vm.prank(bob);
        (uint128 filled,,) = book.placeIoc(true, PRICE_2, 5e18, 5);
        assertEq(filled, 1e18);
        assertEq(book.bestAsk(), 0);
        assertEq(book.openOrdersOf(bob), 0);
    }

    function test_selfTradePrevention() public {
        vm.prank(alice);
        book.placeLimit(false, PRICE_2, 1e18);

        vm.prank(alice);
        uint64 bidId = book.placeLimit(true, PRICE_2, 1e18);
        assertTrue(bidId > 0);
        assertEq(book.levelDepth(false, PRICE_2), 1e18);
        assertEq(book.bestBid(), PRICE_2);
    }

    function test_priceTimePriority() public {
        vm.prank(alice);
        uint64 a1 = book.placeLimit(false, PRICE_2, 1e18);
        vm.prank(carol);
        book.placeLimit(false, PRICE_2, 1e18);

        vm.prank(bob);
        book.placeLimit(true, PRICE_2, 1e18);

        (,,, uint128 remA, bool activeA) = book.getOrder(a1);
        assertFalse(activeA);
        assertEq(remA, 0);
        assertEq(book.levelDepth(false, PRICE_2), 1e18);
    }

    function test_minNotional_reverts() public {
        vm.prank(alice);
        vm.expectRevert(OrderBook.MinNotional.selector);
        book.placeLimit(false, 1, LOT);
    }

    function test_lotSize_reverts() public {
        vm.prank(alice);
        vm.expectRevert(OrderBook.NotLotMultiple.selector);
        book.placeLimit(false, PRICE_2, LOT + 1);
    }

    function test_badTick_reverts() public {
        vm.prank(admin);
        registry.setPriceTick(MARKET, 1000);
        vm.prank(alice);
        vm.expectRevert(OrderBook.BadTick.selector);
        book.placeLimit(false, 2001, 1e18); // not multiple of 1000
    }

    function test_matchingDisabled_byFeatureGate() public {
        bytes32 matching = gate.FEATURE_MATCHING();
        vm.prank(admin);
        gate.setFeature(matching, false);
        vm.prank(alice);
        vm.expectRevert(OrderBook.MatchingDisabled.selector);
        book.placeLimit(false, PRICE_2, 1e18);
    }

    function test_marketInactive_reverts() public {
        vm.prank(admin);
        registry.setMarketActive(MARKET, false);
        vm.prank(alice);
        vm.expectRevert(OrderBook.MarketInactive.selector);
        book.placeLimit(false, PRICE_2, 1e18);
    }

    function test_matchingPaused_restsWithoutCross() public {
        vm.prank(admin);
        registry.setMatchingPaused(MARKET, true);

        vm.prank(alice);
        book.placeLimit(false, PRICE_2, 1e18);
        // A bid below the best ask rests; a marketable bid is refused (see OrderBookHardening.t.sol).
        vm.prank(bob);
        uint64 id = book.placeLimit(true, PRICE_1, 1e18);
        assertTrue(id > 0);
        assertEq(book.levelDepth(false, PRICE_2), 1e18);
        assertEq(book.levelDepth(true, PRICE_1), 1e18);
    }

    function test_topOfBook() public {
        vm.prank(alice);
        book.placeLimit(false, PRICE_3, 1e18);
        vm.prank(alice);
        book.placeLimit(false, PRICE_2, 2e18);
        vm.prank(bob);
        book.placeLimit(true, PRICE_1, 1e18);

        (uint128[] memory bp, uint128[] memory bs, uint128[] memory ap, uint128[] memory asz) = book.topOfBook(5);
        assertEq(bp[0], PRICE_1);
        assertEq(bs[0], 1e18);
        assertEq(ap[0], PRICE_2);
        assertEq(asz[0], 2e18);
        assertEq(ap[1], PRICE_3);
    }

    function test_protocolFeesAccrue_andWithdraw() public {
        vm.prank(alice);
        book.placeLimit(false, PRICE_2, 1e18);
        vm.prank(bob);
        book.placeLimit(true, PRICE_2, 1e18);

        uint256 quoteAmt = 2e6;
        uint256 fee = quoteAmt * 10 / 10_000;
        assertEq(vault.protocolFees(address(usdc)), fee);

        vm.prank(admin);
        fees.withdrawProtocolFees(address(usdc), fee);
        assertEq(usdc.balanceOf(treasury), fee);
    }

    function test_makerClaimToFree_andWithdraw() public {
        vm.prank(alice);
        book.placeLimit(false, PRICE_2, 1e18);
        vm.prank(bob);
        book.placeLimit(true, PRICE_2, 1e18);

        (,, uint256 clm) = vault.balanceOf(alice, address(usdc));
        vm.prank(alice);
        vault.claimToFree(address(usdc), clm);
        vm.prank(alice);
        vault.withdraw(address(usdc), clm);
        assertEq(usdc.balanceOf(alice), 1_000_000e6 - 100_000e6 + clm);
    }

    function test_onlyOwnerCancel() public {
        vm.prank(alice);
        uint64 id = book.placeLimit(false, PRICE_2, 1e18);
        vm.prank(bob);
        vm.expectRevert(OrderBook.NotOrderOwner.selector);
        book.cancel(id);
    }

    function test_multiLevelIoc() public {
        vm.prank(alice);
        book.placeLimit(false, PRICE_2, 1e18);
        vm.prank(carol);
        book.placeLimit(false, PRICE_3, 1e18);

        vm.prank(bob);
        (uint128 filled,,) = book.placeIoc(true, PRICE_3, 2e18, 5);
        assertEq(filled, 2e18);
        assertEq(book.bestAsk(), 0);
    }

    function test_pruneFill() public {
        vm.prank(admin);
        book.setFillCommitmentsEnabled(true);

        vm.prank(alice);
        book.placeLimit(false, PRICE_2, 1e18);
        vm.prank(bob);
        book.placeLimit(true, PRICE_2, 1e18);

        assertTrue(book.fillCommit(1) != bytes32(0));
        vm.warp(block.timestamp + 3 hours);
        book.pruneFill(1);
        assertEq(book.fillCommit(1), bytes32(0));
    }
}
