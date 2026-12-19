// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

import {AccessControl} from "@openzeppelin/contracts/access/AccessControl.sol";
import {IFeatureGate} from "../interfaces/IFeatureGate.sol";

/// @title FeatureGate
/// @notice Settlement-affecting feature flags. Default false unless explicitly enabled.
contract FeatureGate is IFeatureGate, AccessControl {
    bytes32 public constant FEATURE_ADMIN_ROLE = keccak256("FEATURE_ADMIN_ROLE");

    // Canonical feature ids (bytes32 of string names used in design)
    bytes32 public constant FEATURE_MATCHING = keccak256("FEATURE_MATCHING");
    bytes32 public constant FEATURE_FILL_COMMIT = keccak256("FEATURE_FILL_COMMIT");
    bytes32 public constant FEATURE_STRATEGY_POOL = keccak256("FEATURE_STRATEGY_POOL");
    bytes32 public constant FEATURE_COPY_MODE_B = keccak256("FEATURE_COPY_MODE_B");
    bytes32 public constant FEATURE_REFERRALS = keccak256("FEATURE_REFERRALS");
    bytes32 public constant FEATURE_POINTS = keccak256("FEATURE_POINTS");

    mapping(bytes32 => bool) private _enabled;

    event FeatureUpdated(bytes32 indexed featureId, bool enabled);

    constructor(address admin) {
        require(admin != address(0), "FG: zero admin");
        _grantRole(DEFAULT_ADMIN_ROLE, admin);
        _grantRole(FEATURE_ADMIN_ROLE, admin);
        // LP-1.0 default: matching on when book is live; set by admin after deploy.
        // Leave all false at construction for safe deploy order.
    }

    function enabled(bytes32 featureId) external view override returns (bool) {
        return _enabled[featureId];
    }

    function setFeature(bytes32 featureId, bool isEnabled) external onlyRole(FEATURE_ADMIN_ROLE) {
        _enabled[featureId] = isEnabled;
        emit FeatureUpdated(featureId, isEnabled);
    }

    function setFeatures(bytes32[] calldata featureIds, bool[] calldata values) external onlyRole(FEATURE_ADMIN_ROLE) {
        require(featureIds.length == values.length, "FG: length mismatch");
        for (uint256 i = 0; i < featureIds.length; i++) {
            _enabled[featureIds[i]] = values[i];
            emit FeatureUpdated(featureIds[i], values[i]);
        }
    }
}
