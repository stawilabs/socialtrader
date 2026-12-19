// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

import {Test} from "forge-std/Test.sol";
import {TimelockController} from "@openzeppelin/contracts/governance/TimelockController.sol";
import {DeployLP1} from "../../script/DeployLP1.s.sol";
import {AssetVault} from "../../src/vault/AssetVault.sol";
import {FeeRouter} from "../../src/fees/FeeRouter.sol";
import {MarketRegistry} from "../../src/clob/MarketRegistry.sol";
import {MarketFactory} from "../../src/clob/MarketFactory.sol";
import {FeatureGate} from "../../src/upgrade/FeatureGate.sol";
import {PoolFactory} from "../../src/pool/PoolFactory.sol";
import {MockERC20} from "../../src/mocks/MockERC20.sol";

/// @notice The production deploy must leave the hot deployer key without any power over funds.
contract DeployLP1Test is Test {
    address internal deployer = DEFAULT_SENDER;
    address internal pauser = makeAddr("pauser");
    address internal treasury = makeAddr("treasury");
    address internal poolCreator = makeAddr("poolCreator");

    function _params(bool useTimelock) internal view returns (DeployLP1.Params memory p) {
        p.admin = deployer;
        p.treasury = treasury;
        p.pauser = pauser;
        p.deployMocks = true;
        p.useTimelock = useTimelock;
        p.minDelay = 86400;
    }

    function _deploy(bool useTimelock) internal returns (DeployLP1 s) {
        s = new DeployLP1();
        s.runWith(_params(useTimelock));
    }

    function test_timelock_deployerHoldsNoRolesAnywhere() public {
        DeployLP1 s = _deploy(true);
        AssetVault vault = s.vault();
        FeeRouter fees = s.fees();
        MarketRegistry registry = s.registry();
        MarketFactory factory = s.factory();
        FeatureGate gate = s.gate();
        address tl = s.governance();

        assertTrue(tl != deployer && tl != address(0), "governance must be the timelock");

        assertFalse(vault.hasRole(vault.DEFAULT_ADMIN_ROLE(), deployer));
        assertFalse(vault.hasRole(vault.MARKET_ADMIN_ROLE(), deployer));
        assertFalse(vault.hasRole(vault.OPERATOR_ADMIN_ROLE(), deployer));
        assertFalse(vault.hasRole(vault.PAUSER_ROLE(), deployer));
        assertFalse(vault.hasRole(vault.FEE_CLAIMER_ROLE(), deployer));
        assertFalse(fees.hasRole(fees.DEFAULT_ADMIN_ROLE(), deployer));
        assertFalse(fees.hasRole(fees.FEE_ADMIN_ROLE(), deployer));
        assertFalse(registry.hasRole(registry.DEFAULT_ADMIN_ROLE(), deployer));
        assertFalse(registry.hasRole(registry.MARKET_ADMIN_ROLE(), deployer));
        assertFalse(factory.hasRole(factory.DEFAULT_ADMIN_ROLE(), deployer));
        assertFalse(factory.hasRole(factory.MARKET_ADMIN_ROLE(), deployer));
        assertFalse(gate.hasRole(gate.DEFAULT_ADMIN_ROLE(), deployer));
        assertFalse(gate.hasRole(gate.FEATURE_ADMIN_ROLE(), deployer));

        // Timelock governs everything, and the deployer is not the timelock's admin either.
        assertTrue(vault.hasRole(vault.DEFAULT_ADMIN_ROLE(), tl));
        assertTrue(fees.hasRole(fees.DEFAULT_ADMIN_ROLE(), tl));
        assertTrue(registry.hasRole(registry.DEFAULT_ADMIN_ROLE(), tl));
        assertTrue(factory.hasRole(factory.DEFAULT_ADMIN_ROLE(), tl));
        assertTrue(gate.hasRole(gate.DEFAULT_ADMIN_ROLE(), tl));
        TimelockController timelock = TimelockController(payable(tl));
        assertFalse(timelock.hasRole(timelock.DEFAULT_ADMIN_ROLE(), deployer), "deployer must not bypass the delay");
        assertTrue(timelock.hasRole(timelock.PROPOSER_ROLE(), deployer), "deployer proposes, timelock executes");

        // Operational split: factory binds operators, hot pauser pauses, nothing else.
        assertTrue(vault.hasRole(vault.OPERATOR_ADMIN_ROLE(), address(factory)));
        assertFalse(vault.hasRole(vault.OPERATOR_ADMIN_ROLE(), pauser));
        assertTrue(vault.hasRole(vault.PAUSER_ROLE(), pauser));
    }

    function test_timelock_marketIsLiveAfterDeploy() public {
        DeployLP1 s = _deploy(true);
        assertTrue(s.gate().enabled(s.gate().FEATURE_MATCHING()));
        assertTrue(s.registry().getMarket(keccak256("S_USDC")).active);
        assertEq(s.registry().getMarket(keccak256("S_USDC")).orderBook, s.book());
    }

    function test_local_deployerKeepsAdminForDevelopment() public {
        DeployLP1 s = _deploy(false);
        assertEq(s.governance(), deployer);
        assertTrue(s.vault().hasRole(s.vault().DEFAULT_ADMIN_ROLE(), deployer));
        assertFalse(
            s.vault().hasRole(s.vault().OPERATOR_ADMIN_ROLE(), deployer), "even locally the key never binds operators"
        );
    }

    // ------------------------------------------------------------------
    // PoolFactory (Task 8)
    // ------------------------------------------------------------------

    function test_timelock_poolFactoryGovernedByTimelock() public {
        DeployLP1 s = _deploy(true);
        PoolFactory pf = s.poolFactory();
        address tl = s.governance();
        assertTrue(address(pf) != address(0), "factory deployed");
        assertTrue(pf.hasRole(pf.DEFAULT_ADMIN_ROLE(), tl));
        assertFalse(pf.hasRole(pf.DEFAULT_ADMIN_ROLE(), deployer));
        assertFalse(pf.hasRole(pf.POOL_CREATOR_ROLE(), deployer));
        assertEq(pf.poolAdmin(), tl, "pools are administered by governance, never the deployer");
        assertEq(address(pf.registry()), address(s.registry()));
        assertEq(address(pf.vault()), address(s.vault()));
    }

    function test_poolCreatorFromParams() public {
        DeployLP1 s = new DeployLP1();
        DeployLP1.Params memory p = _params(true);
        p.poolCreator = poolCreator;
        s.runWith(p);
        PoolFactory pf = s.poolFactory();
        assertTrue(pf.hasRole(pf.POOL_CREATOR_ROLE(), poolCreator), "service principal may create pools");
        assertFalse(pf.hasRole(pf.DEFAULT_ADMIN_ROLE(), poolCreator), "but cannot administer the factory");
        assertFalse(pf.hasRole(pf.POOL_CREATOR_ROLE(), deployer));
    }

    function test_poolCreatorUnsetGrantsNobody() public {
        DeployLP1 s = _deploy(false);
        PoolFactory pf = s.poolFactory();
        assertFalse(pf.hasRole(pf.POOL_CREATOR_ROLE(), deployer));
        assertFalse(pf.hasRole(pf.POOL_CREATOR_ROLE(), address(0)));
    }

    function test_strategyPoolFeatureOffInProduction() public {
        MockERC20 usdc = new MockERC20("USD Coin", "USDC", 6);
        MockERC20 wS = new MockERC20("Wrapped S", "wS", 18);
        DeployLP1 s = new DeployLP1();
        DeployLP1.Params memory p = _params(true);
        p.deployMocks = false;
        p.usdcToken = address(usdc);
        p.wsToken = address(wS);
        p.tvlCapUsdc = 100_000e6;
        p.tvlCapWs = 50_000e18;
        s.runWith(p);
        FeatureGate gate = s.gate();
        assertTrue(gate.enabled(gate.FEATURE_MATCHING()));
        assertFalse(gate.enabled(gate.FEATURE_STRATEGY_POOL()), "pools stay dark until governance flips the flag");
        assertTrue(address(s.poolFactory()) != address(0), "factory is deployed so the flag is the only gate");
    }

    function test_local_strategyPoolFeatureOn() public {
        DeployLP1 s = _deploy(false);
        FeatureGate gate = s.gate();
        assertTrue(gate.enabled(gate.FEATURE_STRATEGY_POOL()));
        assertEq(s.poolFactory().poolAdmin(), deployer);
    }
}
