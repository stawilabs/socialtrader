// SPDX-License-Identifier: MIT
pragma solidity ^0.8.28;

import {Script, console2} from "forge-std/Script.sol";
import {TimelockController} from "@openzeppelin/contracts/governance/TimelockController.sol";
import {AssetVault} from "../src/vault/AssetVault.sol";
import {FeatureGate} from "../src/upgrade/FeatureGate.sol";
import {NoopHook} from "../src/hooks/NoopHook.sol";
import {FeeRouter} from "../src/fees/FeeRouter.sol";
import {MarketRegistry} from "../src/clob/MarketRegistry.sol";
import {MarketFactory} from "../src/clob/MarketFactory.sol";
import {MockERC20} from "../src/mocks/MockERC20.sol";

/// @notice Full LP-1.0 deploy. Set DEPLOY_MOCKS=true for local/test tokens.
/// @dev When USE_TIMELOCK=true, DEFAULT_ADMIN on critical contracts is transferred to a TimelockController.
contract DeployLP1 is Script {
    function run() external {
        address admin = vm.envOr("ADMIN", msg.sender);
        address treasury = vm.envOr("TREASURY", admin);
        address pauser = vm.envOr("PAUSER", admin);
        bool deployMocks = vm.envOr("DEPLOY_MOCKS", true);
        bool useTimelock = vm.envOr("USE_TIMELOCK", false);
        uint256 minDelay = vm.envOr("TIMELOCK_MIN_DELAY", uint256(1 days));

        vm.startBroadcast();

        address governance = admin;
        if (useTimelock) {
            address[] memory proposers = new address[](1);
            proposers[0] = admin;
            address[] memory executors = new address[](1);
            executors[0] = address(0); // anyone can execute after delay
            TimelockController tl = new TimelockController(minDelay, proposers, executors, admin);
            governance = address(tl);
            console2.log("TimelockController", governance);
        }

        FeatureGate gate = new FeatureGate(admin);
        NoopHook noop = new NoopHook();
        AssetVault vault = new AssetVault(admin);
        vault.setDepositHook(address(noop));

        address usdc;
        address wS;
        if (deployMocks) {
            MockERC20 usdcToken = new MockERC20("USD Coin", "USDC", 6);
            MockERC20 wSToken = new MockERC20("Wrapped S", "wS", 18);
            usdc = address(usdcToken);
            wS = address(wSToken);
            vault.setTokenAllowed(usdc, true);
            vault.setTokenAllowed(wS, true);
            vault.setTvlCap(usdc, 10_000_000e6);
            vault.setTvlCap(wS, 1_000_000e18);
        } else {
            usdc = vm.envAddress("USDC");
            wS = vm.envAddress("WS");
            vault.setTokenAllowed(usdc, true);
            vault.setTokenAllowed(wS, true);
            uint256 usdcCap = vm.envOr("TVL_CAP_USDC", uint256(100_000e6));
            uint256 wSCap = vm.envOr("TVL_CAP_WS", uint256(50_000e18));
            vault.setTvlCap(usdc, usdcCap);
            vault.setTvlCap(wS, wSCap);
        }

        FeeRouter fees = new FeeRouter(admin, vault, treasury);
        vault.grantRole(vault.FEE_CLAIMER_ROLE(), address(fees));

        MarketRegistry registry = new MarketRegistry(admin);
        MarketFactory factory = new MarketFactory(admin, vault, fees, registry, gate);
        vault.grantRole(vault.MARKET_ADMIN_ROLE(), address(factory));
        registry.grantRole(registry.MARKET_ADMIN_ROLE(), address(factory));
        fees.grantRole(fees.FEE_ADMIN_ROLE(), address(factory));

        // Separate hot pauser (may equal admin on local)
        if (pauser != admin) {
            vault.grantRole(vault.PAUSER_ROLE(), pauser);
        }

        bytes32 marketId = keccak256("S_USDC");
        address book = factory.createMarket("S/USDC", marketId, wS, usdc, 1e16, 1e6, 32, 50_000, 5, 10, 0);
        fees.setDefaultFees(10, 0); // 0.10% taker
        gate.setFeature(gate.FEATURE_MATCHING(), true);

        // Optionally renounce deploy-time admin to timelock for production
        if (useTimelock && governance != admin) {
            vault.grantRole(vault.DEFAULT_ADMIN_ROLE(), governance);
            vault.grantRole(vault.MARKET_ADMIN_ROLE(), governance);
            vault.grantRole(vault.PAUSER_ROLE(), governance);
            fees.grantRole(fees.DEFAULT_ADMIN_ROLE(), governance);
            fees.grantRole(fees.FEE_ADMIN_ROLE(), governance);
            registry.grantRole(registry.DEFAULT_ADMIN_ROLE(), governance);
            registry.grantRole(registry.MARKET_ADMIN_ROLE(), governance);
            factory.grantRole(factory.DEFAULT_ADMIN_ROLE(), governance);
            factory.grantRole(factory.MARKET_ADMIN_ROLE(), governance);
            gate.grantRole(gate.DEFAULT_ADMIN_ROLE(), governance);
            gate.grantRole(gate.FEATURE_ADMIN_ROLE(), governance);

            // Keep factory as market admin on vault/registry for createMarket; revoke human admin later via timelock ops.
            vault.renounceRole(vault.DEFAULT_ADMIN_ROLE(), admin);
            fees.renounceRole(fees.DEFAULT_ADMIN_ROLE(), admin);
            registry.renounceRole(registry.DEFAULT_ADMIN_ROLE(), admin);
            factory.renounceRole(factory.DEFAULT_ADMIN_ROLE(), admin);
            gate.renounceRole(gate.DEFAULT_ADMIN_ROLE(), admin);
        }

        vm.stopBroadcast();

        console2.log("=== LP-1.0 Deployment ===");
        console2.log("FeatureGate", address(gate));
        console2.log("AssetVault", address(vault));
        console2.log("FeeRouter", address(fees));
        console2.log("MarketRegistry", address(registry));
        console2.log("MarketFactory", address(factory));
        console2.log("OrderBook", book);
        console2.log("USDC", usdc);
        console2.log("wS", wS);
        console2.log("Treasury", treasury);
        console2.log("Admin", admin);
        console2.log("Governance", governance);
        console2.log("Pauser", pauser);
        console2.log("MarketId");
        console2.logBytes32(marketId);
    }
}
