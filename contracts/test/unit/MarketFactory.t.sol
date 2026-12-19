// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

import {Test} from "forge-std/Test.sol";
import {AssetVault} from "../../src/vault/AssetVault.sol";
import {FeeRouter} from "../../src/fees/FeeRouter.sol";
import {MarketRegistry} from "../../src/clob/MarketRegistry.sol";
import {MarketFactory} from "../../src/clob/MarketFactory.sol";
import {OrderBook} from "../../src/clob/OrderBook.sol";
import {FeatureGate} from "../../src/upgrade/FeatureGate.sol";
import {MockERC20} from "../../src/mocks/MockERC20.sol";

contract MarketFactoryTest is Test {
    AssetVault vault;
    FeeRouter fees;
    MarketRegistry registry;
    MarketFactory factory;
    FeatureGate gate;
    MockERC20 usdc;
    MockERC20 weth;
    MockERC20 wS;

    address admin = makeAddr("admin");
    address treasury = makeAddr("treasury");

    function setUp() public {
        vm.startPrank(admin);
        usdc = new MockERC20("USDC", "USDC", 6);
        weth = new MockERC20("WETH", "WETH", 18);
        wS = new MockERC20("wS", "wS", 18);
        vault = new AssetVault(admin);
        fees = new FeeRouter(admin, vault, treasury);
        registry = new MarketRegistry(admin);
        gate = new FeatureGate(admin);
        gate.setFeature(gate.FEATURE_MATCHING(), true);
        factory = new MarketFactory(admin, vault, fees, registry, gate);

        vault.grantRole(vault.OPERATOR_ADMIN_ROLE(), address(factory));
        registry.grantRole(registry.MARKET_ADMIN_ROLE(), address(factory));
        fees.grantRole(fees.FEE_ADMIN_ROLE(), address(factory));

        vault.setTokenAllowed(address(usdc), true);
        vault.setTokenAllowed(address(weth), true);
        vault.setTokenAllowed(address(wS), true);
        vm.stopPrank();
    }

    function test_createTwoMarkets_independentBooks() public {
        bytes32 sUsdc = keccak256("S_USDC");
        bytes32 wethUsdc = keccak256("WETH_USDC");

        vm.startPrank(admin);
        address book1 =
            factory.createMarket("S/USDC", sUsdc, address(wS), address(usdc), 1e16, 1e6, 32, 50_000, 5, 10, 0);
        address book2 =
            factory.createMarket("WETH/USDC", wethUsdc, address(weth), address(usdc), 1e15, 1e6, 32, 50_000, 5, 12, 0);
        vm.stopPrank();

        assertTrue(book1 != book2);
        MarketRegistry.Market memory m1 = registry.getMarket(sUsdc);
        MarketRegistry.Market memory m2 = registry.getMarket(wethUsdc);
        assertEq(m1.orderBook, book1);
        assertEq(m2.orderBook, book2);
        assertEq(m1.base, address(wS));
        assertEq(m2.base, address(weth));
        assertEq(registry.marketCount(), 2);

        (uint16 t1,) = fees.getFees(sUsdc);
        (uint16 t2,) = fees.getFees(wethUsdc);
        assertEq(t1, 10);
        assertEq(t2, 12);

        assertEq(OrderBook(book1).base(), address(wS));
        assertEq(OrderBook(book2).base(), address(weth));

        // Scoped operators
        (bool active1, bytes32 mid1, address b1, address q1) = vault.operatorScope(book1);
        assertTrue(active1);
        assertEq(mid1, sUsdc);
        assertEq(b1, address(wS));
        assertEq(q1, address(usdc));
        (bool active2, bytes32 mid2,,) = vault.operatorScope(book2);
        assertTrue(active2);
        assertEq(mid2, wethUsdc);
    }

    function test_createMarket_rejectsSameBaseQuote() public {
        vm.prank(admin);
        vm.expectRevert(MarketFactory.ZeroAddress.selector);
        factory.createMarket("X", keccak256("X"), address(usdc), address(usdc), 1, 1, 1, 1, 1, 0, 0);
    }
}
