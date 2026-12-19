// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

/// @dev Optional post-match hook. Implementations MUST be gas-bounded and non-reverting preferred.
interface IMatchHook {
    function onMatch(bytes32 marketId, uint256 fillId, bytes calldata context) external;
}

interface IDepositHook {
    function onDeposit(address user, address token, uint256 amount) external;
}

interface IFeeHook {
    function onFeeAccrued(bytes32 marketId, address token, uint256 amount, uint8 feeType) external;
}
