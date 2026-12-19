// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

import {Test} from "forge-std/Test.sol";
import {FeatureGate} from "../../src/upgrade/FeatureGate.sol";

contract FeatureGateTest is Test {
    FeatureGate internal gate;
    address internal admin = makeAddr("admin");

    function setUp() public {
        gate = new FeatureGate(admin);
    }

    function test_constructor_rejectsZeroAdmin() public {
        vm.expectRevert(bytes("FG: zero admin"));
        new FeatureGate(address(0));
    }

    function test_batchSetFeatures() public {
        bytes32[] memory ids = new bytes32[](2);
        bool[] memory vals = new bool[](2);
        ids[0] = gate.FEATURE_MATCHING();
        ids[1] = gate.FEATURE_STRATEGY_POOL();
        vals[0] = true;
        vals[1] = false;

        vm.prank(admin);
        gate.setFeatures(ids, vals);

        assertTrue(gate.enabled(ids[0]));
        assertFalse(gate.enabled(ids[1]));
    }

    function test_batchSet_lengthMismatch() public {
        bytes32[] memory ids = new bytes32[](1);
        bool[] memory vals = new bool[](2);
        ids[0] = gate.FEATURE_MATCHING();
        vals[0] = true;
        vals[1] = true;
        vm.prank(admin);
        vm.expectRevert(bytes("FG: length mismatch"));
        gate.setFeatures(ids, vals);
    }

    function testFuzz_setFeature(bytes32 id, bool on) public {
        vm.prank(admin);
        gate.setFeature(id, on);
        assertEq(gate.enabled(id), on);
    }
}
