// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

import {IMatchHook, IDepositHook, IFeeHook} from "../interfaces/IHooks.sol";

/// @notice Default no-op hooks for day-one extensibility without side effects.
contract NoopHook is IMatchHook, IDepositHook, IFeeHook {
    function onMatch(bytes32, uint256, bytes calldata) external pure override {}

    function onDeposit(address, address, uint256) external pure override {}

    function onFeeAccrued(bytes32, address, uint256, uint8) external pure override {}
}
