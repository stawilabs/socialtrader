// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.28;

import {ReentrancyGuard} from "@openzeppelin/contracts/utils/ReentrancyGuard.sol";
import {AssetVault} from "../vault/AssetVault.sol";
import {FeeRouter} from "../fees/FeeRouter.sol";
import {MarketRegistry} from "./MarketRegistry.sol";
import {IFeatureGate} from "../interfaces/IFeatureGate.sol";

/// @title OrderBook
/// @notice On-chain spot CLOB with price-time priority, vault custody, and protocol fees.
/// @dev Price is quote raw units per 1e18 base units, quantized to market priceTick.
///      Maker proceeds land in vault claimable (lazy claim). Taker receives free balances eagerly.
///      Taker buy fees are paid on top of notional (reserved extra); maker fee reduces maker proceeds.
///      Work per transaction is bounded: at most `maxLevelsPerTx` fills happen in one call. An IOC returns
///      the unfilled remainder; a limit order that would still cross after the cap reverts FillCapReached.
///      A maker remainder whose notional rounds to zero quote units is cancelled (reserve released) so a
///      level can never be bricked by dust.
contract OrderBook is ReentrancyGuard {
    uint256 public constant PRICE_SCALE = 1e18;
    bytes32 public constant FEATURE_MATCHING = keccak256("FEATURE_MATCHING");

    AssetVault public immutable vault;
    FeeRouter public immutable feeRouter;
    MarketRegistry public immutable registry;
    IFeatureGate public immutable featureGate;
    bytes32 public immutable marketId;
    address public immutable base;
    address public immutable quote;

    struct Order {
        address trader;
        bool isBid;
        uint128 price; // quote per 1e18 base
        uint128 baseRemaining;
        uint64 next; // next order at same price (FIFO)
        uint64 prev; // previous order at same price (O(1) cancel)
        bool active;
        /// @dev Exact quote still reserved in the vault for a resting bid (tracks per-fill rounding).
        uint256 quoteReserved;
    }

    struct Level {
        uint64 head;
        uint64 tail;
        uint128 totalBase;
        uint128 nextPrice; // next worse price (bids: lower; asks: higher). 0 = none
        uint128 prevPrice; // next better price
        bool exists;
    }

    mapping(uint64 => Order) public orders;
    mapping(uint128 => Level) public bidLevels;
    mapping(uint128 => Level) public askLevels;

    uint128 public bestBid; // 0 if empty
    uint128 public bestAsk; // 0 = empty

    uint64 public nextOrderId = 1;
    uint32 public openOrderCount;
    mapping(address => uint16) public openOrdersOf;

    uint128 public lastTradePrice;

    bool public fillCommitmentsEnabled;
    mapping(uint256 => bytes32) public fillCommit;
    mapping(uint256 => uint64) public fillTimestamp;
    /// @notice Retention window after which anyone may prune fill commitments (seconds).
    uint64 public fillRetention = 2 hours;
    uint256 public nextFillId = 1;

    address public admin;

    event OrderPlaced(
        bytes32 indexed marketId,
        uint256 indexed orderId,
        address indexed trader,
        bool isBid,
        uint128 price,
        uint128 baseAmount
    );
    event OrderCanceled(bytes32 indexed marketId, uint256 indexed orderId, uint128 remainingBase);
    event OrderMatched(
        bytes32 indexed marketId,
        uint256 indexed fillId,
        address maker,
        address indexed taker,
        uint256 makerOrderId,
        bool takerIsBuy,
        uint128 price,
        uint128 baseAmount,
        uint256 quoteAmount,
        uint256 takerFeeQuote,
        uint256 makerFeeQuote
    );
    event MatchingPaused(bool paused);
    event FillCommitment(uint256 indexed fillId, bytes32 commit, address trader, uint64 timestamp);
    event FillPruned(uint256 indexed fillId);
    event FillRetentionUpdated(uint64 retention);
    event AdminUpdated(address admin);

    error ZeroAddress();
    error ZeroAmount();
    error InvalidPrice();
    error MarketInactive();
    error MatchingIsPaused();
    error MatchingDisabled();
    error NotLotMultiple();
    error MinNotional();
    error TooManyOpenOrders();
    error BookFull();
    error NotOrderOwner();
    error OrderInactive();
    error Unauthorized();
    error BadTick();
    error FillNotPrunable();
    error FillCapReached();

    modifier onlyAdmin() {
        if (msg.sender != admin) revert Unauthorized();
        _;
    }

    constructor(
        address admin_,
        AssetVault vault_,
        FeeRouter feeRouter_,
        MarketRegistry registry_,
        IFeatureGate featureGate_,
        bytes32 marketId_,
        address base_,
        address quote_
    ) {
        if (
            admin_ == address(0) || address(vault_) == address(0) || address(feeRouter_) == address(0)
                || address(registry_) == address(0) || base_ == address(0) || quote_ == address(0)
        ) {
            revert ZeroAddress();
        }
        admin = admin_;
        vault = vault_;
        feeRouter = feeRouter_;
        registry = registry_;
        featureGate = featureGate_;
        marketId = marketId_;
        base = base_;
        quote = quote_;
    }

    function setAdmin(address a) external onlyAdmin {
        if (a == address(0)) revert ZeroAddress();
        admin = a;
        emit AdminUpdated(a);
    }

    function setFillCommitmentsEnabled(bool enabled) external onlyAdmin {
        fillCommitmentsEnabled = enabled;
    }

    function setFillRetention(uint64 retention) external onlyAdmin {
        if (retention < 1 hours) revert InvalidPrice(); // reuse; retention too short
        fillRetention = retention;
        emit FillRetentionUpdated(retention);
    }

    /// @notice Permissionless prune of expired fill commitments to bound storage.
    function pruneFill(uint256 fillId) external {
        uint64 ts = fillTimestamp[fillId];
        if (ts == 0) revert FillNotPrunable();
        if (block.timestamp < uint256(ts) + uint256(fillRetention)) revert FillNotPrunable();
        delete fillCommit[fillId];
        delete fillTimestamp[fillId];
        emit FillPruned(fillId);
    }

    // -------------------------------------------------------------------------
    // Trading
    // -------------------------------------------------------------------------

    /// @notice Place GTC limit order. Crosses the spread if price is marketable.
    function placeLimit(bool isBid, uint128 price, uint128 baseAmount) external nonReentrant returns (uint64 orderId) {
        return _placeLimit(isBid, price, baseAmount, 0);
    }

    /// @notice Same as placeLimit, with `hintPrice`: an existing level on the same side immediately better than
    ///         `price`. A correct hint makes resting O(1) regardless of book depth; a wrong hint is ignored.
    function placeLimitHinted(bool isBid, uint128 price, uint128 baseAmount, uint128 hintPrice)
        external
        nonReentrant
        returns (uint64 orderId)
    {
        return _placeLimit(isBid, price, baseAmount, hintPrice);
    }

    function _placeLimit(bool isBid, uint128 price, uint128 baseAmount, uint128 hintPrice)
        internal
        returns (uint64 orderId)
    {
        MarketRegistry.Market memory m = _liveMarket();
        _validateOrder(m, price, baseAmount);
        _requireMatchingEnabled();

        uint128 remaining = baseAmount;
        if (m.matchingPaused) {
            // A paused market may accept resting liquidity but must never build a crossed book.
            if (_crosses(isBid, price)) revert MatchingIsPaused();
        } else {
            bool capHit;
            (remaining, capHit) = _match(isBid, price, remaining, m.maxLevelsPerTx);
            if (remaining == 0) {
                return 0; // fully matched as taker
            }
            // Still marketable after the fill cap: resting would cross the book, so refuse instead.
            if (capHit && _crosses(isBid, price)) revert FillCapReached();
        }

        if (openOrderCount >= m.maxOpenOrdersGlobal) revert BookFull();
        if (openOrdersOf[msg.sender] >= m.maxOpenOrdersPerUser) revert TooManyOpenOrders();

        uint256 quoteLocked = 0;
        if (isBid) {
            quoteLocked = _quoteFor(remaining, price);
            vault.reserve(msg.sender, quote, quoteLocked);
        } else {
            vault.reserve(msg.sender, base, remaining);
        }

        orderId = nextOrderId++;
        orders[orderId] = Order({
            trader: msg.sender,
            isBid: isBid,
            price: price,
            baseRemaining: remaining,
            next: 0,
            prev: 0,
            active: true,
            quoteReserved: quoteLocked
        });
        _enqueue(isBid, price, orderId, remaining, hintPrice);
        openOrderCount++;
        openOrdersOf[msg.sender]++;

        emit OrderPlaced(marketId, orderId, msg.sender, isBid, price, remaining);
    }

    /// @notice IOC: take liquidity up to maxLevels; remainder not rested.
    function placeIoc(bool isBuy, uint128 limitPrice, uint128 baseAmount, uint8 maxLevels)
        external
        nonReentrant
        returns (uint128 filledBase, uint256 firstFillId, uint256 lastFillId)
    {
        MarketRegistry.Market memory m = _liveMarket();
        if (m.matchingPaused) revert MatchingIsPaused();
        _requireMatchingEnabled();
        _validateOrder(m, limitPrice, baseAmount);
        if (maxLevels == 0 || maxLevels > m.maxLevelsPerTx) {
            maxLevels = m.maxLevelsPerTx;
        }

        uint256 fillBefore = nextFillId;
        (uint128 remaining,) = _match(isBuy, limitPrice, baseAmount, maxLevels);
        filledBase = baseAmount - remaining;
        if (filledBase > 0) {
            firstFillId = fillBefore;
            lastFillId = nextFillId - 1;
        }
    }

    function cancel(uint64 orderId) external nonReentrant {
        Order storage o = orders[orderId];
        if (!o.active) revert OrderInactive();
        if (o.trader != msg.sender) revert NotOrderOwner();

        _cancelOrder(orderId, o);
    }

    /// @dev Removes a resting order from its level and releases exactly what it still has reserved.
    function _cancelOrder(uint64 orderId, Order storage o) internal {
        uint128 remaining = o.baseRemaining;
        bool isBid = o.isBid;
        uint128 price = o.price;
        address trader = o.trader;
        uint256 quoteLeft = o.quoteReserved;

        _dequeue(isBid, price, orderId, remaining);
        o.active = false;
        o.baseRemaining = 0;
        o.quoteReserved = 0;
        openOrderCount--;
        openOrdersOf[trader]--;

        if (isBid) {
            if (quoteLeft > 0) vault.release(trader, quote, quoteLeft);
        } else if (remaining > 0) {
            vault.release(trader, base, remaining);
        }

        emit OrderCanceled(marketId, orderId, remaining);
    }

    // -------------------------------------------------------------------------
    // Views
    // -------------------------------------------------------------------------

    function getOrder(uint64 orderId)
        external
        view
        returns (address trader, bool isBid, uint128 price, uint128 baseRemaining, bool active)
    {
        Order storage o = orders[orderId];
        return (o.trader, o.isBid, o.price, o.baseRemaining, o.active);
    }

    function levelDepth(bool isBid, uint128 price) external view returns (uint128 totalBase) {
        Level storage lvl = isBid ? bidLevels[price] : askLevels[price];
        return lvl.totalBase;
    }

    /// @notice Top-of-book snapshot (up to `limit` levels each side).
    function topOfBook(uint8 limit)
        external
        view
        returns (
            uint128[] memory bidPrices,
            uint128[] memory bidSizes,
            uint128[] memory askPrices,
            uint128[] memory askSizes
        )
    {
        if (limit == 0) limit = 10;
        bidPrices = new uint128[](limit);
        bidSizes = new uint128[](limit);
        askPrices = new uint128[](limit);
        askSizes = new uint128[](limit);

        uint128 p = bestBid;
        for (uint8 i = 0; i < limit && p != 0; i++) {
            bidPrices[i] = p;
            bidSizes[i] = bidLevels[p].totalBase;
            p = bidLevels[p].nextPrice;
        }
        p = bestAsk;
        for (uint8 i = 0; i < limit && p != 0; i++) {
            askPrices[i] = p;
            askSizes[i] = askLevels[p].totalBase;
            p = askLevels[p].nextPrice;
        }
    }

    function quoteFor(uint128 baseAmount, uint128 price) external pure returns (uint256) {
        return _quoteFor(baseAmount, price);
    }

    // -------------------------------------------------------------------------
    // Internal matching
    // -------------------------------------------------------------------------

    function _requireMatchingEnabled() internal view {
        // featureGate address(0) = no gate (tests may omit); otherwise FEATURE_MATCHING must be on
        if (address(featureGate) != address(0)) {
            if (!featureGate.enabled(FEATURE_MATCHING)) revert MatchingDisabled();
        }
    }

    function _liveMarket() internal view returns (MarketRegistry.Market memory m) {
        m = registry.getMarket(marketId);
        if (m.orderBook != address(this)) revert MarketInactive();
        if (!m.active) revert MarketInactive();
    }

    function _validateOrder(MarketRegistry.Market memory m, uint128 price, uint128 baseAmount) internal pure {
        if (price == 0) revert InvalidPrice();
        if (baseAmount == 0) revert ZeroAmount();
        if (baseAmount % m.lotSize != 0) revert NotLotMultiple();
        if (m.priceTick != 0 && price % m.priceTick != 0) revert BadTick();
        uint256 notional = _quoteFor(baseAmount, price);
        if (notional < m.minNotional) revert MinNotional();
    }

    function _quoteFor(uint128 baseAmount, uint128 price) internal pure returns (uint256) {
        return (uint256(baseAmount) * uint256(price)) / PRICE_SCALE;
    }

    /// @dev True when an order at `price` would trade against the opposite side right now.
    function _crosses(bool isBid, uint128 price) internal view returns (bool) {
        if (isBid) return bestAsk != 0 && bestAsk <= price;
        return bestBid != 0 && bestBid >= price;
    }

    /// @dev Price-time matching bounded to `maxFills` fills. Returns the unfilled base and whether the cap stopped it.
    function _match(bool takerIsBuy, uint128 limitPrice, uint128 remaining, uint8 maxFills)
        internal
        returns (uint128, bool capHit)
    {
        uint8 fills = 0;
        // Self-trade prevention rotates own orders to the tail of a level. When the rotated order comes back
        // to the head without any other fill in between, only own orders remain at that level: stop.
        uint64 ownCycleStart = 0;
        uint128 cyclePrice = 0;
        while (remaining > 0) {
            if (fills >= maxFills) {
                capHit = true;
                break;
            }
            uint128 makePrice = takerIsBuy ? bestAsk : bestBid;
            if (makePrice == 0) break;
            if (takerIsBuy && makePrice > limitPrice) break;
            if (!takerIsBuy && makePrice < limitPrice) break;
            if (makePrice != cyclePrice) {
                cyclePrice = makePrice;
                ownCycleStart = 0;
            }

            Level storage lvl = takerIsBuy ? askLevels[makePrice] : bidLevels[makePrice];
            if (!lvl.exists || lvl.head == 0) {
                _removeEmptyLevel(takerIsBuy, makePrice);
                continue;
            }

            uint64 oid = lvl.head;
            Order storage makerOrder = orders[oid];
            if (!makerOrder.active) {
                // Defensive: never expected with O(1) dequeue, but keep the list consistent.
                lvl.head = makerOrder.next;
                if (lvl.head != 0) orders[lvl.head].prev = 0;
                else lvl.tail = 0;
                continue;
            }

            if (makerOrder.trader == msg.sender) {
                if (makerOrder.next == 0 || oid == ownCycleStart) {
                    break; // alone at level, or we have cycled through every remaining (own) order
                }
                if (ownCycleStart == 0) ownCycleStart = oid;
                // rotate head -> tail
                uint64 nxt = makerOrder.next;
                lvl.head = nxt;
                orders[nxt].prev = 0;
                orders[lvl.tail].next = oid;
                makerOrder.prev = lvl.tail;
                makerOrder.next = 0;
                lvl.tail = oid;
                continue;
            }

            uint128 tradeBase = remaining < makerOrder.baseRemaining ? remaining : makerOrder.baseRemaining;
            uint256 quoteAmt = _quoteFor(tradeBase, makePrice);
            if (quoteAmt == 0) {
                if (_quoteFor(makerOrder.baseRemaining, makePrice) == 0) {
                    // Maker remainder is dust (rounds to zero quote): cancel it so the level stays tradeable.
                    _cancelOrder(oid, makerOrder);
                    continue;
                }
                // The taker's own remainder is the dust: stop matching, never punish the maker.
                break;
            }
            _executeFill(oid, makerOrder, makePrice, tradeBase, quoteAmt, takerIsBuy);
            lvl.totalBase -= tradeBase;
            remaining -= tradeBase;
            fills++;
            ownCycleStart = 0;

            if (makerOrder.baseRemaining == 0) {
                // Fully filled maker: release any rounding dust still reserved and drop it from the level.
                if (makerOrder.quoteReserved > 0) {
                    vault.release(makerOrder.trader, quote, makerOrder.quoteReserved);
                    makerOrder.quoteReserved = 0;
                }
                makerOrder.active = false;
                lvl.head = makerOrder.next;
                if (lvl.head != 0) orders[lvl.head].prev = 0;
                openOrderCount--;
                openOrdersOf[makerOrder.trader]--;
                if (lvl.head == 0) {
                    lvl.tail = 0;
                    lvl.totalBase = 0;
                    _removeEmptyLevel(takerIsBuy, makePrice);
                }
            }
        }
        return (remaining, capHit);
    }

    /// @dev Reserve taker funds, settle one fill in the vault, update maker bookkeeping and emit events.
    function _executeFill(
        uint64 oid,
        Order storage makerOrder,
        uint128 makePrice,
        uint128 tradeBase,
        uint256 quoteAmt,
        bool takerIsBuy
    ) internal {
        (uint256 takerFee, uint256 makerFee) = feeRouter.quoteFees(marketId, quoteAmt);
        if (makerFee > quoteAmt) makerFee = quoteAmt;
        if (takerFee > quoteAmt) takerFee = quoteAmt;

        // Reserve taker funds: buy pays notional + takerFee; sell locks base only.
        if (takerIsBuy) {
            vault.reserve(msg.sender, quote, quoteAmt + takerFee);
        } else {
            vault.reserve(msg.sender, base, tradeBase);
        }

        vault.settleFill(
            makerOrder.trader,
            msg.sender,
            base,
            quote,
            tradeBase,
            quoteAmt,
            takerIsBuy,
            takerFee,
            makerFee,
            address(feeRouter),
            marketId
        );

        makerOrder.baseRemaining -= tradeBase;
        if (!takerIsBuy) {
            // maker is a bid: its reserved quote shrank by exactly quoteAmt
            makerOrder.quoteReserved -= quoteAmt;
        }
        lastTradePrice = makePrice;

        uint256 fillId = nextFillId++;
        emit OrderMatched(
            marketId,
            fillId,
            makerOrder.trader,
            msg.sender,
            oid,
            takerIsBuy,
            makePrice,
            tradeBase,
            quoteAmt,
            takerFee,
            makerFee
        );

        if (fillCommitmentsEnabled) {
            address attested = makerOrder.trader;
            bytes32 commit = keccak256(
                abi.encode(fillId, marketId, attested, !takerIsBuy, makePrice, tradeBase, block.timestamp, block.number)
            );
            fillCommit[fillId] = commit;
            fillTimestamp[fillId] = uint64(block.timestamp);
            emit FillCommitment(fillId, commit, attested, uint64(block.timestamp));
        }
    }

    function _enqueue(bool isBid, uint128 price, uint64 orderId, uint128 baseAmount, uint128 hintPrice) internal {
        Level storage lvl = isBid ? bidLevels[price] : askLevels[price];
        if (!lvl.exists) {
            lvl.exists = true;
            lvl.head = orderId;
            lvl.tail = orderId;
            lvl.totalBase = baseAmount;
            if (!_insertAfterHint(isBid, price, hintPrice)) {
                _insertPrice(isBid, price);
            }
        } else {
            uint64 tail = lvl.tail;
            orders[tail].next = orderId;
            orders[orderId].prev = tail;
            lvl.tail = orderId;
            lvl.totalBase += baseAmount;
        }
    }

    /// @dev O(1) unlink using the doubly linked level list.
    function _dequeue(bool isBid, uint128 price, uint64 orderId, uint128 baseAmount) internal {
        Level storage lvl = isBid ? bidLevels[price] : askLevels[price];
        if (!lvl.exists) return;

        Order storage o = orders[orderId];
        uint64 prev = o.prev;
        uint64 next = o.next;
        if (prev != 0) orders[prev].next = next;
        else lvl.head = next;
        if (next != 0) orders[next].prev = prev;
        else lvl.tail = prev;
        o.next = 0;
        o.prev = 0;

        if (baseAmount > lvl.totalBase) {
            lvl.totalBase = 0;
        } else {
            lvl.totalBase -= baseAmount;
        }
        if (lvl.head == 0) {
            _removeEmptyLevel(!isBid, price);
        }
    }

    /// @dev Insert `price` directly after `hint` when `hint` is a live level immediately better than `price`.
    function _insertAfterHint(bool isBid, uint128 price, uint128 hint) internal returns (bool) {
        if (hint == 0 || hint == price) return false;
        Level storage h = isBid ? bidLevels[hint] : askLevels[hint];
        if (!h.exists) return false;
        bool hintBetter = isBid ? hint > price : hint < price;
        if (!hintBetter) return false;
        uint128 nxt = h.nextPrice;
        bool nextWorse = nxt == 0 || (isBid ? price > nxt : price < nxt);
        if (!nextWorse) return false;

        Level storage lvl = isBid ? bidLevels[price] : askLevels[price];
        h.nextPrice = price;
        lvl.prevPrice = hint;
        lvl.nextPrice = nxt;
        if (nxt != 0) {
            if (isBid) bidLevels[nxt].prevPrice = price;
            else askLevels[nxt].prevPrice = price;
        }
        return true;
    }

    function _insertPrice(bool isBid, uint128 price) internal {
        if (isBid) {
            if (bestBid == 0 || price > bestBid) {
                bidLevels[price].nextPrice = bestBid;
                if (bestBid != 0) bidLevels[bestBid].prevPrice = price;
                bestBid = price;
                bidLevels[price].prevPrice = 0;
                return;
            }
            uint128 cur = bestBid;
            while (true) {
                uint128 nxt = bidLevels[cur].nextPrice;
                if (nxt == 0 || price > nxt) {
                    bidLevels[cur].nextPrice = price;
                    bidLevels[price].prevPrice = cur;
                    bidLevels[price].nextPrice = nxt;
                    if (nxt != 0) bidLevels[nxt].prevPrice = price;
                    return;
                }
                cur = nxt;
            }
        } else {
            if (bestAsk == 0 || price < bestAsk) {
                askLevels[price].nextPrice = bestAsk;
                if (bestAsk != 0) askLevels[bestAsk].prevPrice = price;
                bestAsk = price;
                askLevels[price].prevPrice = 0;
                return;
            }
            uint128 cur = bestAsk;
            while (true) {
                uint128 nxt = askLevels[cur].nextPrice;
                if (nxt == 0 || price < nxt) {
                    askLevels[cur].nextPrice = price;
                    askLevels[price].prevPrice = cur;
                    askLevels[price].nextPrice = nxt;
                    if (nxt != 0) askLevels[nxt].prevPrice = price;
                    return;
                }
                cur = nxt;
            }
        }
    }

    function _removeEmptyLevel(bool isAskSide, uint128 price) internal {
        if (isAskSide) {
            Level storage lvl = askLevels[price];
            uint128 prev = lvl.prevPrice;
            uint128 nxt = lvl.nextPrice;
            if (bestAsk == price) bestAsk = nxt;
            if (prev != 0) askLevels[prev].nextPrice = nxt;
            if (nxt != 0) askLevels[nxt].prevPrice = prev;
            delete askLevels[price];
        } else {
            Level storage lvl = bidLevels[price];
            uint128 prev = lvl.prevPrice;
            uint128 nxt = lvl.nextPrice;
            if (bestBid == price) bestBid = nxt;
            if (prev != 0) bidLevels[prev].nextPrice = nxt;
            if (nxt != 0) bidLevels[nxt].prevPrice = prev;
            delete bidLevels[price];
        }
    }
}
