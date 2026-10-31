// SPDX-License-Identifier: MIT
pragma solidity ^0.8.28;

import {Test} from "forge-std/Test.sol";
import {IERC20Permit} from "@openzeppelin/contracts/token/ERC20/extensions/IERC20Permit.sol";
import {AssetVault} from "../../src/vault/AssetVault.sol";
import {FeeRouter} from "../../src/fees/FeeRouter.sol";
import {MarketRegistry} from "../../src/clob/MarketRegistry.sol";
import {MarketFactory} from "../../src/clob/MarketFactory.sol";
import {OrderBook} from "../../src/clob/OrderBook.sol";
import {FeatureGate} from "../../src/upgrade/FeatureGate.sol";
import {IFeatureGate} from "../../src/interfaces/IFeatureGate.sol";
import {IStrategyPool} from "../../src/interfaces/IStrategyPool.sol";
import {MockERC20} from "../../src/mocks/MockERC20.sol";
import {PoolFactory} from "../../src/pool/PoolFactory.sol";
import {StrategyPool} from "../../src/pool/StrategyPool.sol";

/// @dev Shared fixture for pool tests: full LP-1 stack, one S/USDC market, a market maker `mm` with vault
///      balances to quote the book, and a pool led by `leader` with 10% performance fee and 10% min skin.
abstract contract PoolFixture is Test {
    AssetVault internal vault;
    FeeRouter internal fees;
    MarketRegistry internal registry;
    MarketFactory internal marketFactory;
    FeatureGate internal gate;
    OrderBook internal book;
    PoolFactory internal factory;
    StrategyPool internal pool;
    MockERC20 internal usdc;
    MockERC20 internal wS;

    address internal admin = makeAddr("admin");
    address internal treasury = makeAddr("treasury");
    address internal leader = makeAddr("leader");
    address internal alice;
    uint256 internal alicePk;
    address internal bob = makeAddr("bob");
    address internal mm = makeAddr("mm");
    bytes32 internal constant MARKET = keccak256("S_USDC");
    uint128 internal constant P2 = 2e6;

    function setUp() public virtual {
        (alice, alicePk) = makeAddrAndKey("alice");
        vm.startPrank(admin);
        gate = new FeatureGate(admin);
        vault = new AssetVault(admin);
        usdc = new MockERC20("USD Coin", "USDC", 6);
        wS = new MockERC20("Wrapped S", "wS", 18);
        vault.setTokenAllowed(address(usdc), true);
        vault.setTokenAllowed(address(wS), true);
        fees = new FeeRouter(admin, vault, treasury);
        vault.grantRole(vault.FEE_CLAIMER_ROLE(), address(fees));
        registry = new MarketRegistry(admin);
        marketFactory = new MarketFactory(admin, vault, fees, registry, IFeatureGate(address(gate)));
        vault.grantRole(vault.OPERATOR_ADMIN_ROLE(), address(marketFactory));
        registry.grantRole(registry.MARKET_ADMIN_ROLE(), address(marketFactory));
        fees.grantRole(fees.FEE_ADMIN_ROLE(), address(marketFactory));
        book = OrderBook(
            marketFactory.createMarket("S/USDC", MARKET, address(wS), address(usdc), 1e16, 1e6, 32, 50_000, 5, 10, 0)
        );
        gate.setFeature(gate.FEATURE_MATCHING(), true);
        gate.setFeature(gate.FEATURE_STRATEGY_POOL(), true);
        factory = new PoolFactory(admin, registry, vault, IFeatureGate(address(gate)));
        factory.grantRole(factory.POOL_CREATOR_ROLE(), admin);
        pool = StrategyPool(factory.createPool(MARKET, leader, 1000, 1000, 0, "room-1"));
        vm.stopPrank();

        _fundWallet(leader);
        _fundWallet(alice);
        _fundWallet(bob);
        _fundWallet(mm);
        vm.startPrank(mm);
        vault.deposit(address(usdc), 1_000_000e6);
        vault.deposit(address(wS), 1_000e18);
        vm.stopPrank();
    }

    function _fundWallet(address who) internal {
        usdc.mint(who, 1_000_000e6);
        wS.mint(who, 1_000e18);
        vm.startPrank(who);
        usdc.approve(address(vault), type(uint256).max);
        wS.approve(address(vault), type(uint256).max);
        usdc.approve(address(pool), type(uint256).max);
        vm.stopPrank();
    }

    function _deposit(address who, uint256 amount) internal returns (uint256) {
        vm.prank(who);
        return pool.deposit(amount, who);
    }

    /// @dev mm rests an ask, leader buys through the pool: pool ends with `amount` wS, lastTradePrice = price.
    function _leaderBuys(uint128 amount, uint128 price) internal {
        vm.prank(mm);
        book.placeLimit(false, price, amount);
        vm.prank(leader);
        pool.placeIoc(true, price, amount, 5);
    }

    /// @dev mm rests a bid, leader sells through the pool.
    function _leaderSells(uint128 amount, uint128 price) internal {
        vm.prank(mm);
        book.placeLimit(true, price, amount);
        vm.prank(leader);
        pool.placeIoc(false, price, amount, 5);
    }

    function _poolQuoteFree() internal view returns (uint256 f) {
        (f,,) = vault.balanceOf(address(pool), address(usdc));
    }

    function _poolBaseFree() internal view returns (uint256 f) {
        (f,,) = vault.balanceOf(address(pool), address(wS));
    }
}

contract StrategyPoolTest is PoolFixture {
    function test_deposit_firstMintsOneToOne() public {
        vm.prank(leader);
        vm.expectEmit(true, true, false, true);
        emit IStrategyPool.Deposited(leader, leader, 1_000e6, 1_000e6, 1e18);
        uint256 s = pool.deposit(1_000e6, leader);
        assertEq(s, 1_000e6);
        assertEq(pool.shares(leader), 1_000e6);
        assertEq(pool.totalShares(), 1_000e6);
        assertEq(pool.nav(), 1_000e6);
        assertEq(_poolQuoteFree(), 1_000e6);
        assertEq(pool.hwmNavPerShare(), 1e18);
    }

    function test_deposit_secondMintsProRata() public {
        _deposit(leader, 1_000e6);
        _leaderBuys(100e18, P2); // 200 USDC (+0.2 fee) into wS; mark = 2e6
        uint256 navBefore = pool.nav();
        uint256 expected = pool.previewDeposit(500e6);
        uint256 s = _deposit(alice, 500e6);
        assertEq(s, expected);
        assertEq(pool.nav(), navBefore + 500e6);
        // alice's claim on the pool is worth what she put in, within one unit of rounding
        uint256 claim = pool.shares(alice) * pool.nav() / pool.totalShares();
        assertApproxEqAbs(claim, 500e6, 1);
    }

    function test_deposit_withPermit_singleApproval() public {
        vm.prank(alice);
        usdc.approve(address(pool), 0);
        uint256 deadline = block.timestamp + 1 hours;
        bytes32 structHash = keccak256(
            abi.encode(
                keccak256("Permit(address owner,address spender,uint256 value,uint256 nonce,uint256 deadline)"),
                alice,
                address(pool),
                300e6,
                usdc.nonces(alice),
                deadline
            )
        );
        bytes32 digest = keccak256(abi.encodePacked("\x19\x01", usdc.DOMAIN_SEPARATOR(), structHash));
        (uint8 v, bytes32 r, bytes32 sg) = vm.sign(alicePk, digest);

        _deposit(leader, 1_000e6);
        vm.prank(alice);
        uint256 s = pool.depositWithPermit(300e6, alice, deadline, v, r, sg);
        assertEq(s, 300e6);
        assertEq(pool.shares(alice), 300e6);
    }

    function test_deposit_revertsZeroAmount() public {
        vm.prank(leader);
        vm.expectRevert(StrategyPool.ZeroAmount.selector);
        pool.deposit(0, leader);
    }

    function test_deposit_revertsZeroShares() public {
        _deposit(leader, 1_000e6);
        // Inflate NAV far above shares by sending quote straight into the pool's vault account.
        vm.startPrank(mm);
        vault.withdraw(address(usdc), 900_000e6);
        usdc.transfer(address(pool), 900_000e6);
        vm.stopPrank();
        vm.startPrank(address(pool));
        usdc.approve(address(vault), 900_000e6);
        vault.deposit(address(usdc), 900_000e6);
        vm.stopPrank();
        assertEq(pool.previewDeposit(1), 0);
        vm.prank(alice);
        vm.expectRevert(StrategyPool.ZeroShares.selector);
        pool.deposit(1, alice);
    }

    function test_deposit_revertsWhenPaused() public {
        vm.prank(admin);
        pool.setPaused(true);
        vm.prank(leader);
        vm.expectRevert(StrategyPool.Paused.selector);
        pool.deposit(1e6, leader);
    }

    function test_deposit_revertsWhenFeatureOff() public {
        vm.startPrank(admin);
        gate.setFeature(gate.FEATURE_STRATEGY_POOL(), false);
        vm.stopPrank();
        vm.prank(leader);
        vm.expectRevert(StrategyPool.FeatureDisabled.selector);
        pool.deposit(1e6, leader);
    }

    function test_deposit_revertsOverTvlCap() public {
        vm.prank(admin);
        StrategyPool capped = StrategyPool(factory.createPool(MARKET, leader, 1000, 1000, 1_500e6, "room-2"));
        vm.startPrank(leader);
        usdc.approve(address(capped), type(uint256).max);
        capped.deposit(1_000e6, leader);
        vm.expectRevert(StrategyPool.TvlCapExceeded.selector);
        capped.deposit(600e6, leader);
        capped.deposit(500e6, leader);
        vm.stopPrank();
    }

    function test_deposit_memberBeforeLeaderRevertsSkin() public {
        vm.prank(alice);
        vm.expectRevert(StrategyPool.LeaderSkinTooLow.selector);
        pool.deposit(100e6, alice);

        _deposit(leader, 1_000e6);
        vm.startPrank(alice);
        vm.expectRevert(StrategyPool.LeaderSkinTooLow.selector);
        pool.deposit(9_001e6, alice);
        pool.deposit(9_000e6, alice);
        vm.stopPrank();
        assertEq(pool.shares(leader) * 10_000 / pool.totalShares(), 1000);
    }

    function test_nav_marksInventoryWithHaircut() public {
        _deposit(leader, 1_000e6);
        _leaderBuys(100e18, P2);
        // spent 200e6 + 0.2e6 taker fee; holds 100 wS marked at 2e6 * 0.995
        uint256 expectedBase = uint256(100e18) * (uint256(P2) * 9950 / 10_000) / 1e18;
        assertEq(pool.nav(), (1_000e6 - 200e6 - 200_000) + expectedBase);
    }

    function test_nav_revertsNoMarkWithInventory() public {
        _deposit(leader, 1_000e6);
        _leaderBuys(100e18, P2);
        vm.mockCall(address(book), abi.encodeWithSignature("lastTradePrice()"), abi.encode(uint128(0)));
        vm.expectRevert(StrategyPool.NoMark.selector);
        pool.nav();
        vm.prank(alice);
        vm.expectRevert(StrategyPool.NoMark.selector);
        pool.deposit(1e6, alice);
        vm.clearMockedCalls();
    }

    function test_nav_zeroInventoryNeedsNoMark() public {
        _deposit(leader, 1_000e6);
        assertEq(book.lastTradePrice(), 0);
        assertEq(pool.nav(), 1_000e6);
    }

    // ------------------------------------------------------------------
    // Leader trading (Task 3)
    // ------------------------------------------------------------------

    function test_leader_placeLimitRestsAsPool() public {
        _deposit(leader, 1_000e6);
        vm.prank(leader);
        vm.expectEmit(false, false, false, true);
        emit IStrategyPool.LeaderOrder(1, true, P2, 10e18, false);
        uint64 id = pool.placeLimit(true, P2, 10e18);
        (address trader, bool isBid,,, bool active) = book.getOrder(id);
        assertEq(trader, address(pool));
        assertTrue(isBid && active);
        (, uint256 reserved,) = vault.balanceOf(address(pool), address(usdc));
        assertEq(reserved, 20e6);
    }

    function test_leader_placeLimitHintedRests() public {
        _deposit(leader, 1_000e6);
        vm.startPrank(leader);
        pool.placeLimit(true, P2, 1e18);
        uint64 id = pool.placeLimitHinted(true, P2 - 1e4, 1e18, P2);
        vm.stopPrank();
        assertGt(id, 0);
        assertEq(book.bestBid(), P2);
    }

    function test_leader_iocBuysInventory() public {
        _deposit(leader, 1_000e6);
        _leaderBuys(100e18, P2);
        assertEq(_poolBaseFree(), 100e18);
        assertEq(book.lastTradePrice(), P2);
    }

    function test_leader_cancelReleasesPoolReserve() public {
        _deposit(leader, 1_000e6);
        vm.startPrank(leader);
        uint64 id = pool.placeLimit(true, P2, 10e18);
        pool.cancel(id);
        vm.stopPrank();
        (uint256 free, uint256 reserved,) = vault.balanceOf(address(pool), address(usdc));
        assertEq(reserved, 0);
        assertEq(free, 1_000e6);
    }

    function test_leader_claimToFreeMovesMakerProceeds() public {
        _deposit(leader, 1_000e6);
        _leaderBuys(100e18, P2);
        vm.prank(leader);
        pool.placeLimit(false, P2 + 1e5, 50e18); // pool rests an ask (maker)
        vm.prank(mm);
        book.placeIoc(true, P2 + 1e5, 50e18, 5);
        (,, uint256 claimable) = vault.balanceOf(address(pool), address(usdc));
        assertEq(claimable, 105e6);
        vm.prank(leader);
        pool.claimToFree(address(usdc), 105e6);
        (,, claimable) = vault.balanceOf(address(pool), address(usdc));
        assertEq(claimable, 0);
    }

    function test_nonLeaderCannotTrade() public {
        _deposit(leader, 1_000e6);
        vm.startPrank(alice);
        vm.expectRevert(StrategyPool.NotLeader.selector);
        pool.placeLimit(true, P2, 1e18);
        vm.expectRevert(StrategyPool.NotLeader.selector);
        pool.placeIoc(true, P2, 1e18, 5);
        vm.expectRevert(StrategyPool.NotLeader.selector);
        pool.cancel(1);
        vm.expectRevert(StrategyPool.NotLeader.selector);
        pool.claimToFree(address(usdc), 1);
        vm.stopPrank();
    }

    function test_tradingBlockedWhenPaused() public {
        _deposit(leader, 1_000e6);
        vm.prank(admin);
        pool.setPaused(true);
        vm.prank(leader);
        vm.expectRevert(StrategyPool.Paused.selector);
        pool.placeLimit(true, P2, 1e18);
    }

    // ------------------------------------------------------------------
    // Admin controls (Task 6)
    // ------------------------------------------------------------------

    function test_admin_onlyAdmin() public {
        vm.startPrank(alice);
        vm.expectRevert(StrategyPool.NotAdmin.selector);
        pool.setPaused(true);
        vm.expectRevert(StrategyPool.NotAdmin.selector);
        pool.setMaxTvlQuote(1);
        vm.expectRevert(StrategyPool.NotAdmin.selector);
        pool.setPerformanceFeeBps(1);
        vm.expectRevert(StrategyPool.NotAdmin.selector);
        pool.replaceLeader(alice);
        vm.stopPrank();
    }

    function test_admin_setMaxTvl() public {
        vm.prank(admin);
        vm.expectEmit(false, false, false, true);
        emit IStrategyPool.MaxTvlSet(5_000e6);
        pool.setMaxTvlQuote(5_000e6);
        assertEq(pool.maxTvlQuote(), 5_000e6);
    }

    function test_admin_feeCanOnlyBeLoweredOnceLive() public {
        vm.prank(admin);
        pool.setPerformanceFeeBps(1500); // no shares yet: any value up to the cap
        assertEq(pool.performanceFeeBps(), 1500);
        _deposit(leader, 1_000e6);
        vm.startPrank(admin);
        vm.expectRevert(StrategyPool.FeeTooHigh.selector);
        pool.setPerformanceFeeBps(1600);
        pool.setPerformanceFeeBps(500);
        vm.expectRevert(StrategyPool.FeeTooHigh.selector);
        pool.setPerformanceFeeBps(2001);
        vm.stopPrank();
    }

    function test_admin_replaceLeaderRequiresPause() public {
        vm.startPrank(admin);
        vm.expectRevert(StrategyPool.NotPaused.selector);
        pool.replaceLeader(alice);
        pool.setPaused(true);
        vm.expectEmit(true, true, false, true);
        emit IStrategyPool.LeaderReplaced(leader, alice);
        pool.replaceLeader(alice);
        pool.setPaused(false);
        vm.stopPrank();
        assertEq(pool.leader(), alice);
        // alice can now trade; the old leader cannot
        _deposit(alice, 1_000e6);
        vm.prank(alice);
        pool.placeLimit(true, P2, 1e18);
        vm.prank(leader);
        vm.expectRevert(StrategyPool.NotLeader.selector);
        pool.placeLimit(true, P2, 1e18);
    }
}
