// SPDX-License-Identifier: MIT
pragma solidity ^0.8.28;

import {Test} from "forge-std/Test.sol";
import {TimelockController} from "@openzeppelin/contracts/governance/TimelockController.sol";
import {DeployLP1} from "../../script/DeployLP1.s.sol";
import {AssetVault} from "../../src/vault/AssetVault.sol";
import {FeeRouter} from "../../src/fees/FeeRouter.sol";
import {MarketRegistry} from "../../src/clob/MarketRegistry.sol";
import {MarketFactory} from "../../src/clob/MarketFactory.sol";
import {FeatureGate} from "../../src/upgrade/FeatureGate.sol";

/// @notice The production deploy must leave the hot deployer key without any power over funds.
contract DeployLP1Test is Test {
    address internal deployer = DEFAULT_SENDER;
    address internal pauser = makeAddr("pauser");
    address internal treasury = makeAddr("treasury");

    function _deploy(bool useTimelock) internal returns (DeployLP1 s) {
        s = new DeployLP1();
        s.runWith(
            DeployLP1.Params({
                admin: deployer,
                treasury: treasury,
                pauser: pauser,
                deployMocks: true,
                useTimelock: useTimelock,
                minDelay: 86400,
                usdcToken: address(0),
                wsToken: address(0),
                tvlCapUsdc: 0,
                tvlCapWs: 0
            })
        );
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
}
