// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

import {Test} from "forge-std/Test.sol";
import {AssetVault} from "../../src/vault/AssetVault.sol";
import {MockERC20} from "../../src/mocks/MockERC20.sol";
import {AssetVaultHandler} from "./AssetVaultHandler.sol";

contract AssetVaultInvariants is Test {
    AssetVault internal vault;
    MockERC20 internal token;
    AssetVaultHandler internal handler;

    address internal admin = makeAddr("admin");
    address internal operator = makeAddr("operator");
    bytes32 internal constant MARKET = keccak256("INV");

    function setUp() public {
        address[] memory actors = new address[](5);
        actors[0] = makeAddr("a0");
        actors[1] = makeAddr("a1");
        actors[2] = makeAddr("a2");
        actors[3] = makeAddr("a3");
        actors[4] = makeAddr("a4");

        vm.startPrank(admin);
        vault = new AssetVault(admin);
        token = new MockERC20("USDC", "USDC", 6);
        vault.setTokenAllowed(address(token), true);
        // Same token as base and quote for simplified settle handler
        vault.grantRole(vault.OPERATOR_ADMIN_ROLE(), admin);
        vault.setMarketOperator(operator, MARKET, address(token), address(token), true);
        vault.setTvlCap(address(token), 0);
        vm.stopPrank();

        handler = new AssetVaultHandler(vault, token, operator, MARKET, actors);

        targetContract(address(handler));

        bytes4[] memory selectors = new bytes4[](6);
        selectors[0] = handler.deposit.selector;
        selectors[1] = handler.withdraw.selector;
        selectors[2] = handler.reserve.selector;
        selectors[3] = handler.release.selector;
        selectors[4] = handler.claimToFree.selector;
        selectors[5] = handler.settleSameToken.selector;
        targetSelector(FuzzSelector({addr: address(handler), selectors: selectors}));
    }

    function invariant_vaultSolvency() public view {
        uint256 held = token.balanceOf(address(vault));
        uint256 owed = vault.totalUserLiability(address(token)) + vault.protocolFees(address(token));
        assertGe(held, owed, "solvency: held < owed");
        assertEq(held, owed, "solvency: dust/leak - held must equal owed for mock ERC20 vault");
    }

    function invariant_bucketSumEqualsLiability() public view {
        uint256 sum = handler.sumBuckets();
        assertEq(sum, vault.totalUserLiability(address(token)), "bucket sum != totalUserLiability");
    }

    function invariant_protocolFeesBounded() public view {
        uint256 fees = vault.protocolFees(address(token));
        uint256 held = token.balanceOf(address(vault));
        assertLe(fees, held, "fees > held");
    }
}
