// SPDX-License-Identifier: MIT
pragma solidity ^0.8.28;

import {Test} from "forge-std/Test.sol";
import {AssetVault} from "../../src/vault/AssetVault.sol";
import {MockERC20} from "../../src/mocks/MockERC20.sol";

/// @notice Handler for invariant testing — all external calls go through here.
contract AssetVaultHandler is Test {
    AssetVault public vault;
    MockERC20 public token;
    address public operator;
    bytes32 public marketId;

    address[] public actors;
    mapping(address => bool) public isActor;

    uint256 public ghostDeposits;
    uint256 public ghostWithdrawals;
    uint256 public ghostFees;

    constructor(AssetVault vault_, MockERC20 token_, address operator_, bytes32 marketId_, address[] memory actors_) {
        vault = vault_;
        token = token_;
        operator = operator_;
        marketId = marketId_;
        for (uint256 i = 0; i < actors_.length; i++) {
            actors.push(actors_[i]);
            isActor[actors_[i]] = true;
        }
    }

    function actorCount() external view returns (uint256) {
        return actors.length;
    }

    function _actor(uint256 seed) internal view returns (address) {
        return actors[seed % actors.length];
    }

    function deposit(uint256 actorSeed, uint256 amount) external {
        address user = _actor(actorSeed);
        amount = bound(amount, 1, 10_000e6);
        token.mint(user, amount);
        vm.startPrank(user);
        token.approve(address(vault), amount);
        try vault.deposit(address(token), amount) {
            ghostDeposits += amount;
        } catch {}
        vm.stopPrank();
    }

    function withdraw(uint256 actorSeed, uint256 amount) external {
        address user = _actor(actorSeed);
        (uint256 freeBal,,) = vault.balanceOf(user, address(token));
        if (freeBal == 0) return;
        amount = bound(amount, 1, freeBal);
        vm.prank(user);
        try vault.withdraw(address(token), amount) {
            ghostWithdrawals += amount;
        } catch {}
    }

    function reserve(uint256 actorSeed, uint256 amount) external {
        address user = _actor(actorSeed);
        (uint256 freeBal,,) = vault.balanceOf(user, address(token));
        if (freeBal == 0) return;
        amount = bound(amount, 1, freeBal);
        vm.prank(operator);
        try vault.reserve(user, address(token), amount) {} catch {}
    }

    function release(uint256 actorSeed, uint256 amount) external {
        address user = _actor(actorSeed);
        uint256 m = vault.marketReservedOf(user, address(token), marketId);
        if (m == 0) return;
        amount = bound(amount, 1, m);
        vm.prank(operator);
        try vault.release(user, address(token), amount) {} catch {}
    }

    function reclassToClaimable(uint256 fromSeed, uint256 toSeed, uint256 amount) external {
        address from = _actor(fromSeed);
        address to = _actor(toSeed);
        uint256 m = vault.marketReservedOf(from, address(token), marketId);
        if (m == 0) return;
        amount = bound(amount, 1, m);
        vm.prank(operator);
        try vault.reclassReservedToClaimable(from, to, address(token), amount) {} catch {}
    }

    function claimToFree(uint256 actorSeed, uint256 amount) external {
        address user = _actor(actorSeed);
        (,, uint256 claimableBal) = vault.balanceOf(user, address(token));
        if (claimableBal == 0) return;
        amount = bound(amount, 1, claimableBal);
        vm.prank(user);
        try vault.claimToFree(address(token), amount) {} catch {}
    }

    /// @notice Simplified two-actor settle using only USDC as both sides for invariant pressure
    function settleSameToken(uint256 makerSeed, uint256 takerSeed, uint256 amount, uint256 fee) external {
        address maker = _actor(makerSeed);
        address taker = _actor(takerSeed);
        if (maker == taker) return;
        amount = bound(amount, 1, 1_000e6);
        fee = bound(fee, 0, amount / 10);

        (uint256 mFree,,) = vault.balanceOf(maker, address(token));
        (uint256 tFree,,) = vault.balanceOf(taker, address(token));
        if (mFree < amount) {
            token.mint(maker, amount);
            vm.startPrank(maker);
            token.approve(address(vault), amount);
            try vault.deposit(address(token), amount) {
                ghostDeposits += amount;
            } catch {
                vm.stopPrank();
                return;
            }
            vm.stopPrank();
        }
        // taker needs amount + fee for buy path
        uint256 takerNeed = amount + fee;
        if (tFree < takerNeed) {
            token.mint(taker, takerNeed);
            vm.startPrank(taker);
            token.approve(address(vault), takerNeed);
            try vault.deposit(address(token), takerNeed) {
                ghostDeposits += takerNeed;
            } catch {
                vm.stopPrank();
                return;
            }
            vm.stopPrank();
        }

        vm.startPrank(operator);
        try vault.reserve(maker, address(token), amount) {}
        catch {
            vm.stopPrank();
            return;
        }
        try vault.reserve(taker, address(token), takerNeed) {}
        catch {
            try vault.release(maker, address(token), amount) {} catch {}
            vm.stopPrank();
            return;
        }

        try vault.settleFill(
            maker, taker, address(token), address(token), amount, amount, true, fee, 0, address(0xFEE), marketId
        ) {
            ghostFees += fee;
        } catch {
            try vault.release(maker, address(token), amount) {} catch {}
            try vault.release(taker, address(token), takerNeed) {} catch {}
        }
        vm.stopPrank();
    }

    function sumBuckets() public view returns (uint256 total) {
        for (uint256 i = 0; i < actors.length; i++) {
            (uint256 f, uint256 r, uint256 c) = vault.balanceOf(actors[i], address(token));
            total += f + r + c;
        }
    }
}
