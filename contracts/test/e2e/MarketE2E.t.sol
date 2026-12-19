// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

import {Test} from "forge-std/Test.sol";
import {AssetVault} from "../../src/vault/AssetVault.sol";
import {FeeRouter} from "../../src/fees/FeeRouter.sol";
import {MarketRegistry} from "../../src/clob/MarketRegistry.sol";
import {OrderBook} from "../../src/clob/OrderBook.sol";
import {FeatureGate} from "../../src/upgrade/FeatureGate.sol";
import {IFeatureGate} from "../../src/interfaces/IFeatureGate.sol";
import {NoopHook} from "../../src/hooks/NoopHook.sol";
import {MockERC20} from "../../src/mocks/MockERC20.sol";

contract MarketE2ETest is Test {
    AssetVault vault;
    FeeRouter fees;
    MarketRegistry registry;
    OrderBook book;
    FeatureGate gate;
    MockERC20 usdc;
    MockERC20 wS;

    address admin = makeAddr("admin");
    address treasury = makeAddr("treasury");
    address maker = makeAddr("maker");
    address taker = makeAddr("taker");

    bytes32 constant MARKET = keccak256("S_USDC");

    function setUp() public {
        vm.startPrank(admin);
        gate = new FeatureGate(admin);
        NoopHook noop = new NoopHook();
        usdc = new MockERC20("USDC", "USDC", 6);
        wS = new MockERC20("wS", "wS", 18);
        vault = new AssetVault(admin);
        fees = new FeeRouter(admin, vault, treasury);
        registry = new MarketRegistry(admin);
        book = new OrderBook(
            admin, vault, fees, registry, IFeatureGate(address(gate)), MARKET, address(wS), address(usdc)
        );

        vault.setDepositHook(address(noop));
        vault.setTokenAllowed(address(usdc), true);
        vault.setTokenAllowed(address(wS), true);
        vault.setTvlCap(address(usdc), 1_000_000e6);
        vault.setTvlCap(address(wS), 100_000e18);
        vault.grantRole(vault.OPERATOR_ADMIN_ROLE(), admin);
        vault.setMarketOperator(address(book), MARKET, address(wS), address(usdc), true);
        vault.grantRole(vault.FEE_CLAIMER_ROLE(), address(fees));

        registry.registerMarket(MARKET, address(wS), address(usdc), address(book), 1e16, 1e6, 32, 50_000, 5);
        fees.setDefaultFees(10, 0);
        gate.setFeature(gate.FEATURE_MATCHING(), true);
        vm.stopPrank();
    }

    function test_e2e_tradeAndProtocolRevenue() public {
        usdc.mint(taker, 10_000e6);
        wS.mint(maker, 100e18);

        vm.startPrank(maker);
        wS.approve(address(vault), type(uint256).max);
        vault.deposit(address(wS), 50e18);
        book.placeLimit(false, 2e6, 10e18);
        vm.stopPrank();

        vm.startPrank(taker);
        usdc.approve(address(vault), type(uint256).max);
        vault.deposit(address(usdc), 5_000e6);
        book.placeLimit(true, 2e6, 10e18);
        vm.stopPrank();

        (,, uint256 clm) = vault.balanceOf(maker, address(usdc));
        // Maker gets full notional (taker pays fee)
        uint256 quoteNotional = 20e6;
        assertEq(clm, quoteNotional);

        vm.startPrank(maker);
        vault.claimToFree(address(usdc), clm);
        vault.withdraw(address(usdc), clm);
        vm.stopPrank();

        (uint256 takerBase,,) = vault.balanceOf(taker, address(wS));
        assertEq(takerBase, 10e18);

        uint256 expectedFee = quoteNotional * 10 / 10_000;
        assertEq(vault.protocolFees(address(usdc)), expectedFee);

        // Taker paid notional + fee
        (uint256 takerQuoteFree,,) = vault.balanceOf(taker, address(usdc));
        assertEq(takerQuoteFree, 5_000e6 - quoteNotional - expectedFee);

        vm.prank(admin);
        fees.withdrawProtocolFees(address(usdc), expectedFee);
        assertEq(usdc.balanceOf(treasury), expectedFee);

        assertEq(
            usdc.balanceOf(address(vault)), vault.totalUserLiability(address(usdc)) + vault.protocolFees(address(usdc))
        );
        assertEq(wS.balanceOf(address(vault)), vault.totalUserLiability(address(wS)) + vault.protocolFees(address(wS)));
    }
}
