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
/// @dev USE_TIMELOCK=true is the production shape: every admin role moves to a self-administered
///      TimelockController and the deployer key ends holding nothing but the proposer role. The hot
///      PAUSER key can only pause. OPERATOR_ADMIN_ROLE (binding books to user funds) is held by the
///      MarketFactory contract and governance only; it is never granted to a key, even locally.
contract DeployLP1 is Script {
    FeatureGate public gate;
    AssetVault public vault;
    FeeRouter public fees;
    MarketRegistry public registry;
    MarketFactory public factory;
    address public book;
    address public usdc;
    address public wS;
    address public governance;
    address public admin;
    address public treasury;
    address public pauser;

    function run() external {
        admin = vm.envOr("ADMIN", msg.sender);
        treasury = vm.envOr("TREASURY", admin);
        pauser = vm.envOr("PAUSER", admin);
        bool deployMocks = vm.envOr("DEPLOY_MOCKS", true);
        bool useTimelock = vm.envOr("USE_TIMELOCK", false);
        uint256 minDelay = vm.envOr("TIMELOCK_MIN_DELAY", uint256(1 days));

        vm.startBroadcast();

        governance = admin;
        if (useTimelock) {
            address[] memory proposers = new address[](1);
            proposers[0] = admin;
            address[] memory executors = new address[](1);
            executors[0] = address(0); // anyone can execute after delay
            // admin = address(0): the timelock administers itself; nobody can skip the delay.
            TimelockController tl = new TimelockController(minDelay, proposers, executors, address(0));
            governance = address(tl);
            console2.log("TimelockController", governance);
        }

        gate = new FeatureGate(admin);
        NoopHook noop = new NoopHook();
        vault = new AssetVault(admin);
        vault.setDepositHook(address(noop));

        if (deployMocks) {
            usdc = address(new MockERC20("USD Coin", "USDC", 6));
            wS = address(new MockERC20("Wrapped S", "wS", 18));
            vault.setTokenAllowed(usdc, true);
            vault.setTokenAllowed(wS, true);
            vault.setTvlCap(usdc, 10_000_000e6);
            vault.setTvlCap(wS, 1_000_000e18);
        } else {
            usdc = vm.envAddress("USDC");
            wS = vm.envAddress("WS");
            vault.setTokenAllowed(usdc, true);
            vault.setTokenAllowed(wS, true);
            vault.setTvlCap(usdc, vm.envOr("TVL_CAP_USDC", uint256(100_000e6)));
            vault.setTvlCap(wS, vm.envOr("TVL_CAP_WS", uint256(50_000e18)));
        }

        fees = new FeeRouter(admin, vault, treasury);
        vault.grantRole(vault.FEE_CLAIMER_ROLE(), address(fees));

        registry = new MarketRegistry(admin);
        factory = new MarketFactory(admin, vault, fees, registry, gate);
        vault.grantRole(vault.OPERATOR_ADMIN_ROLE(), address(factory));
        registry.grantRole(registry.MARKET_ADMIN_ROLE(), address(factory));
        fees.grantRole(fees.FEE_ADMIN_ROLE(), address(factory));

        if (pauser != admin) {
            vault.grantRole(vault.PAUSER_ROLE(), pauser);
        }

        bytes32 marketId = keccak256("S_USDC");
        book = factory.createMarket("S/USDC", marketId, wS, usdc, 1e16, 1e6, 32, 50_000, 5, 10, 0);
        fees.setDefaultFees(10, 0); // 0.10% taker
        gate.setFeature(gate.FEATURE_MATCHING(), true);

        if (useTimelock) {
            _handOverToTimelock();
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

    /// @dev Grant every role to the timelock, then strip the deployer of all of them (DEFAULT_ADMIN last).
    function _handOverToTimelock() internal {
        vault.grantRole(vault.DEFAULT_ADMIN_ROLE(), governance);
        vault.grantRole(vault.MARKET_ADMIN_ROLE(), governance);
        vault.grantRole(vault.OPERATOR_ADMIN_ROLE(), governance);
        vault.grantRole(vault.PAUSER_ROLE(), governance);
        fees.grantRole(fees.DEFAULT_ADMIN_ROLE(), governance);
        fees.grantRole(fees.FEE_ADMIN_ROLE(), governance);
        registry.grantRole(registry.DEFAULT_ADMIN_ROLE(), governance);
        registry.grantRole(registry.MARKET_ADMIN_ROLE(), governance);
        factory.grantRole(factory.DEFAULT_ADMIN_ROLE(), governance);
        factory.grantRole(factory.MARKET_ADMIN_ROLE(), governance);
        gate.grantRole(gate.DEFAULT_ADMIN_ROLE(), governance);
        gate.grantRole(gate.FEATURE_ADMIN_ROLE(), governance);

        vault.renounceRole(vault.MARKET_ADMIN_ROLE(), admin);
        vault.renounceRole(vault.PAUSER_ROLE(), admin);
        vault.renounceRole(vault.DEFAULT_ADMIN_ROLE(), admin);
        fees.renounceRole(fees.FEE_ADMIN_ROLE(), admin);
        fees.renounceRole(fees.DEFAULT_ADMIN_ROLE(), admin);
        registry.renounceRole(registry.MARKET_ADMIN_ROLE(), admin);
        registry.renounceRole(registry.DEFAULT_ADMIN_ROLE(), admin);
        factory.renounceRole(factory.MARKET_ADMIN_ROLE(), admin);
        factory.renounceRole(factory.DEFAULT_ADMIN_ROLE(), admin);
        gate.renounceRole(gate.FEATURE_ADMIN_ROLE(), admin);
        gate.renounceRole(gate.DEFAULT_ADMIN_ROLE(), admin);
    }
}
