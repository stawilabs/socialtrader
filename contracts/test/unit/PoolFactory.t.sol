// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

import {Test} from "forge-std/Test.sol";
import {IAccessControl} from "@openzeppelin/contracts/access/IAccessControl.sol";
import {AssetVault} from "../../src/vault/AssetVault.sol";
import {FeeRouter} from "../../src/fees/FeeRouter.sol";
import {MarketRegistry} from "../../src/clob/MarketRegistry.sol";
import {MarketFactory} from "../../src/clob/MarketFactory.sol";
import {OrderBook} from "../../src/clob/OrderBook.sol";
import {FeatureGate} from "../../src/upgrade/FeatureGate.sol";
import {IFeatureGate} from "../../src/interfaces/IFeatureGate.sol";
import {MockERC20} from "../../src/mocks/MockERC20.sol";
import {PoolFactory} from "../../src/pool/PoolFactory.sol";
import {StrategyPool} from "../../src/pool/StrategyPool.sol";

contract PoolFactoryTest is Test {
    AssetVault internal vault;
    FeeRouter internal fees;
    MarketRegistry internal registry;
    MarketFactory internal marketFactory;
    FeatureGate internal gate;
    OrderBook internal book;
    PoolFactory internal factory;
    MockERC20 internal usdc;
    MockERC20 internal wS;

    address internal admin = makeAddr("admin");
    address internal treasury = makeAddr("treasury");
    address internal leader = makeAddr("leader");
    address internal alice = makeAddr("alice");
    bytes32 internal constant MARKET = keccak256("S_USDC");

    function setUp() public {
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
        vm.stopPrank();
    }

    function test_createPool_deploysAndRegisters() public {
        vm.prank(admin);
        vm.expectEmit(false, true, true, true);
        emit PoolFactory.PoolCreated(address(0), MARKET, leader, "room-1");
        address poolAddr = factory.createPool(MARKET, leader, 1000, 1000, 0, "room-1");
        StrategyPool pool = StrategyPool(poolAddr);

        assertTrue(factory.isPool(poolAddr));
        assertEq(factory.pools(0), poolAddr);
        assertEq(factory.poolByRoomRef(keccak256(bytes("room-1"))), poolAddr);
        assertEq(pool.leader(), leader);
        assertEq(address(pool.book()), address(book));
        assertEq(pool.admin(), admin);
        assertEq(pool.performanceFeeBps(), 1000);
        assertEq(pool.minLeaderSkinBps(), 1000);
    }

    function test_createPool_revertsWithoutRole() public {
        bytes memory expected = abi.encodeWithSelector(
            IAccessControl.AccessControlUnauthorizedAccount.selector, alice, factory.POOL_CREATOR_ROLE()
        );
        vm.prank(alice);
        vm.expectRevert(expected);
        factory.createPool(MARKET, leader, 1000, 1000, 0, "room-1");
    }

    function test_createPool_revertsWhenFeatureOff() public {
        vm.startPrank(admin);
        gate.setFeature(gate.FEATURE_STRATEGY_POOL(), false);
        vm.expectRevert(PoolFactory.FeatureDisabled.selector);
        factory.createPool(MARKET, leader, 1000, 1000, 0, "room-1");
        vm.stopPrank();
    }

    function test_createPool_revertsUnknownMarket() public {
        vm.prank(admin);
        vm.expectRevert(PoolFactory.MarketUnknown.selector);
        factory.createPool(keccak256("NOPE"), leader, 1000, 1000, 0, "room-1");
    }

    function test_createPool_revertsDuplicateRoomRef() public {
        vm.startPrank(admin);
        factory.createPool(MARKET, leader, 1000, 1000, 0, "room-1");
        vm.expectRevert(PoolFactory.RoomRefTaken.selector);
        factory.createPool(MARKET, leader, 1000, 1000, 0, "room-1");
        vm.stopPrank();
    }

    function test_createPool_revertsFeeAboveCap() public {
        vm.prank(admin);
        vm.expectRevert(PoolFactory.FeeTooHigh.selector);
        factory.createPool(MARKET, leader, 2001, 1000, 0, "room-1");
    }

    function test_createPool_revertsZeroLeader() public {
        vm.prank(admin);
        vm.expectRevert(PoolFactory.ZeroAddress.selector);
        factory.createPool(MARKET, address(0), 1000, 1000, 0, "room-1");
    }

    function test_setPoolAdmin_onlyDefaultAdmin() public {
        vm.prank(alice);
        vm.expectRevert();
        factory.setPoolAdmin(alice);
        vm.prank(admin);
        factory.setPoolAdmin(alice);
        assertEq(factory.poolAdmin(), alice);
    }

    function test_mock_supportsPermit() public view {
        assertEq(usdc.nonces(alice), 0);
        assertTrue(usdc.DOMAIN_SEPARATOR() != bytes32(0));
    }
}
