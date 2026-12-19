// SPDX-License-Identifier: Apache-2.0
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
import {PoolFactory} from "../src/pool/PoolFactory.sol";

/// @notice Full LP-1.0 deploy. Set DEPLOY_MOCKS=true for local/test tokens.
/// @dev USE_TIMELOCK=true is the production shape: every admin role moves to a self-administered
///      TimelockController and the deployer key ends holding nothing but the proposer role. The hot
///      PAUSER key can only pause. OPERATOR_ADMIN_ROLE (binding books to user funds) is held by the
///      MarketFactory contract and governance only; it is never granted to a key, even locally.
///      PoolFactory is deployed in every mode but FEATURE_STRATEGY_POOL is enabled only with mocks; in
///      production governance flips it. POOL_CREATOR (the socialtrader service principal) may create pools
///      and nothing else.
contract DeployLP1 is Script {
    FeatureGate public gate;
    AssetVault public vault;
    FeeRouter public fees;
    MarketRegistry public registry;
    MarketFactory public factory;
    PoolFactory public poolFactory;
    address public book;
    address public usdc;
    address public wS;
    address public governance;
    address public admin;
    address public treasury;
    address public pauser;

    struct Params {
        address admin;
        address treasury;
        address pauser;
        bool deployMocks;
        bool useTimelock;
        uint256 minDelay;
        address usdcToken; // when !deployMocks
        address wsToken; // when !deployMocks
        uint256 tvlCapUsdc;
        uint256 tvlCapWs;
        address poolCreator; // optional: granted POOL_CREATOR_ROLE on PoolFactory
    }

    function run() external {
        runWith(paramsFromEnv());
    }

    function paramsFromEnv() public view returns (Params memory p) {
        p.admin = vm.envOr("ADMIN", msg.sender);
        p.treasury = vm.envOr("TREASURY", p.admin);
        p.pauser = vm.envOr("PAUSER", p.admin);
        p.deployMocks = vm.envOr("DEPLOY_MOCKS", true);
        p.useTimelock = vm.envOr("USE_TIMELOCK", false);
        p.minDelay = vm.envOr("TIMELOCK_MIN_DELAY", uint256(1 days));
        if (!p.deployMocks) {
            p.usdcToken = vm.envAddress("USDC");
            p.wsToken = vm.envAddress("WS");
        }
        p.tvlCapUsdc = vm.envOr("TVL_CAP_USDC", uint256(100_000e6));
        p.tvlCapWs = vm.envOr("TVL_CAP_WS", uint256(50_000e18));
        p.poolCreator = vm.envOr("POOL_CREATOR", address(0));
    }

    /// @dev Deploy with explicit parameters (tests call this directly; `run` reads them from env).
    function runWith(Params memory p) public {
        admin = p.admin;
        treasury = p.treasury;
        pauser = p.pauser;
        bool deployMocks = p.deployMocks;
        bool useTimelock = p.useTimelock;
        uint256 minDelay = p.minDelay;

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
            usdc = p.usdcToken;
            wS = p.wsToken;
            vault.setTokenAllowed(usdc, true);
            vault.setTokenAllowed(wS, true);
            vault.setTvlCap(usdc, p.tvlCapUsdc);
            vault.setTvlCap(wS, p.tvlCapWs);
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

        poolFactory = new PoolFactory(admin, registry, vault, gate);
        if (p.poolCreator != address(0)) {
            poolFactory.grantRole(poolFactory.POOL_CREATOR_ROLE(), p.poolCreator);
        }
        if (deployMocks) {
            gate.setFeature(gate.FEATURE_STRATEGY_POOL(), true);
        }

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
        console2.log("PoolFactory", address(poolFactory));
        console2.log("PoolCreator", p.poolCreator);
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
        poolFactory.grantRole(poolFactory.DEFAULT_ADMIN_ROLE(), governance);
        poolFactory.setPoolAdmin(governance);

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
        poolFactory.renounceRole(poolFactory.DEFAULT_ADMIN_ROLE(), admin);
    }
}
