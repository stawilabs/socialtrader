// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

/// @notice On-chain feature flags for settlement-affecting capabilities.
interface IFeatureGate {
    function enabled(bytes32 featureId) external view returns (bool);
}
