// Wire models for the socialtrader Connect API. Field names arrive in protojson
// lowerCamelCase; the agent discovery document uses snake_case. Readers accept both.

String _s(
  Map<String, dynamic> j,
  String camel, [
  String? snake,
  String fallback = '',
]) {
  final v = j[camel] ?? j[snake ?? _snake(camel)];
  return v == null ? fallback : v.toString();
}

int _i(
  Map<String, dynamic> j,
  String camel, [
  String? snake,
  int fallback = 0,
]) {
  final v = j[camel] ?? j[snake ?? _snake(camel)];
  if (v == null) return fallback;
  if (v is num) return v.toInt();
  return int.tryParse(v.toString()) ?? fallback;
}

bool _b(Map<String, dynamic> j, String camel, [String? snake]) {
  final v = j[camel] ?? j[snake ?? _snake(camel)];
  return v == true;
}

String _snake(String camel) =>
    camel.replaceAllMapped(RegExp(r'[A-Z]'), (m) => '_${m[0]!.toLowerCase()}');

Map<String, dynamic> _m(Object? v) =>
    v is Map ? Map<String, dynamic>.from(v) : const <String, dynamic>{};

List<Map<String, dynamic>> _list(Object? v) =>
    v is List ? v.map(_m).toList() : const <Map<String, dynamic>>[];

class ApiException implements Exception {
  ApiException(this.message, {this.statusCode, this.code});
  final String message;
  final int? statusCode;
  final String? code;

  @override
  String toString() => message;
}

class PreparedTx {
  PreparedTx({
    required this.to,
    required this.data,
    required this.value,
    required this.chainId,
    required this.description,
  });

  final String to;
  final String data;
  final String value;
  final int chainId;
  final String description;

  factory PreparedTx.fromJson(Map<String, dynamic> j) => PreparedTx(
    to: _s(j, 'to'),
    data: _s(j, 'data'),
    value: _s(j, 'value', null, '0'),
    chainId: _i(j, 'chainId'),
    description: _s(j, 'description'),
  );
}

class Market {
  Market({
    required this.id,
    required this.symbol,
    required this.marketId,
    required this.base,
    required this.quote,
    required this.orderBook,
    required this.baseSymbol,
    required this.quoteSymbol,
    required this.baseDecimals,
    required this.quoteDecimals,
    required this.lotSize,
    required this.minNotional,
    required this.takerFeeBps,
    required this.active,
  });

  final String id;
  final String symbol;
  final String marketId;
  final String base;
  final String quote;
  final String orderBook;
  final String baseSymbol;
  final String quoteSymbol;
  final int baseDecimals;
  final int quoteDecimals;
  final String lotSize;
  final String minNotional;
  final int takerFeeBps;
  final bool active;

  factory Market.fromJson(Map<String, dynamic> j) => Market(
    id: _s(j, 'id'),
    symbol: _s(j, 'symbol', null, _s(j, 'id')),
    marketId: _s(j, 'marketId'),
    base: _s(j, 'base'),
    quote: _s(j, 'quote'),
    orderBook: _s(j, 'orderBook'),
    baseSymbol: _s(j, 'baseSymbol'),
    quoteSymbol: _s(j, 'quoteSymbol'),
    baseDecimals: _i(j, 'baseDecimals', null, 18),
    quoteDecimals: _i(j, 'quoteDecimals', null, 6),
    lotSize: _s(j, 'lotSize'),
    minNotional: _s(j, 'minNotional'),
    takerFeeBps: _i(j, 'takerFeeBps'),
    active: j['active'] == null ? true : _b(j, 'active'),
  );
}

class BookLevel {
  BookLevel({required this.price, required this.size});
  final String price;
  final String size;
}

class BookSnapshot {
  BookSnapshot({
    required this.bids,
    required this.asks,
    this.lastTradePrice,
    this.bestBid,
    this.bestAsk,
    this.asOfBlock = 0,
  });

  final List<BookLevel> bids;
  final List<BookLevel> asks;
  final String? lastTradePrice;
  final String? bestBid;
  final String? bestAsk;
  final int asOfBlock;

  factory BookSnapshot.fromJson(Map<String, dynamic> j) {
    List<BookLevel> parse(String key) => _list(j[key])
        .map((e) => BookLevel(price: _s(e, 'price'), size: _s(e, 'size')))
        .toList();
    return BookSnapshot(
      bids: parse('bids'),
      asks: parse('asks'),
      lastTradePrice: _s(j, 'lastTradePrice'),
      bestBid: _s(j, 'bestBid'),
      bestAsk: _s(j, 'bestAsk'),
      asOfBlock: _i(j, 'asOfBlock'),
    );
  }
}

class VaultBalance {
  VaultBalance({
    required this.free,
    required this.reserved,
    required this.claimable,
  });
  final String free;
  final String reserved;
  final String claimable;

  factory VaultBalance.fromJson(Map<String, dynamic> j) => VaultBalance(
    free: _s(j, 'free', null, '0'),
    reserved: _s(j, 'reserved', null, '0'),
    claimable: _s(j, 'claimable', null, '0'),
  );
}

class Pool {
  Pool({
    required this.address,
    required this.marketId,
    required this.leader,
    required this.roomRef,
    required this.nav,
    required this.navPerShare,
    required this.totalShares,
    required this.memberCount,
    required this.performanceFeeBps,
    required this.minLeaderSkinBps,
    required this.maxTvlQuote,
    required this.paused,
    required this.asOfBlock,
    required this.tier,
  });

  final String address;
  final String marketId;
  final String leader;
  final String roomRef;
  final String nav;
  final String navPerShare;
  final String totalShares;
  final int memberCount;
  final int performanceFeeBps;
  final int minLeaderSkinBps;
  final String maxTvlQuote;
  final bool paused;
  final int asOfBlock;
  final String tier;

  bool get isFinalized => tier == 'finalized';

  String get label => roomRef.isNotEmpty ? roomRef : shortAddress;

  String get shortAddress => address.length > 10
      ? '${address.substring(0, 6)}…${address.substring(address.length - 4)}'
      : address;

  bool isLedBy(String? wallet) =>
      wallet != null && wallet.toLowerCase() == leader.toLowerCase();

  factory Pool.fromJson(Map<String, dynamic> j) => Pool(
    address: _s(j, 'address'),
    marketId: _s(j, 'marketId'),
    leader: _s(j, 'leader'),
    roomRef: _s(j, 'roomRef'),
    nav: _s(j, 'nav', null, '0'),
    navPerShare: _s(j, 'navPerShare', null, '0'),
    totalShares: _s(j, 'totalShares', null, '0'),
    memberCount: _i(j, 'memberCount'),
    performanceFeeBps: _i(j, 'performanceFeeBps'),
    minLeaderSkinBps: _i(j, 'minLeaderSkinBps'),
    maxTvlQuote: _s(j, 'maxTvlQuote', null, '0'),
    paused: _b(j, 'paused'),
    asOfBlock: _i(j, 'asOfBlock'),
    tier: _s(j, 'tier', null, 'indexed'),
  );
}

class Membership {
  Membership({
    required this.pool,
    required this.wallet,
    required this.shares,
    required this.shareBps,
    required this.valueQuote,
    required this.queuedShares,
  });

  final String pool;
  final String wallet;
  final String shares;
  final int shareBps;
  final String valueQuote;
  final String queuedShares;

  bool get hasShares => shares.isNotEmpty && shares != '0';
  bool get hasQueued => queuedShares.isNotEmpty && queuedShares != '0';

  factory Membership.fromJson(Map<String, dynamic> j) => Membership(
    pool: _s(j, 'pool'),
    wallet: _s(j, 'wallet'),
    shares: _s(j, 'shares', null, '0'),
    shareBps: _i(j, 'shareBps'),
    valueQuote: _s(j, 'valueQuote', null, '0'),
    queuedShares: _s(j, 'queuedShares', null, '0'),
  );
}

class NavPoint {
  NavPoint({
    required this.block,
    required this.at,
    required this.navPerShare,
    required this.nav,
  });
  final int block;
  final DateTime? at;
  final String navPerShare;
  final String nav;

  factory NavPoint.fromJson(Map<String, dynamic> j) => NavPoint(
    block: _i(j, 'block'),
    at: DateTime.tryParse(_s(j, 'at')),
    navPerShare: _s(j, 'navPerShare', null, '0'),
    nav: _s(j, 'nav', null, '0'),
  );
}

class PoolPerformance {
  PoolPerformance({
    required this.series,
    required this.returnBps,
    required this.maxDrawdownBps,
    required this.asOfBlock,
    required this.tier,
    required this.formulaVersion,
  });

  final List<NavPoint> series;
  final int returnBps;
  final int maxDrawdownBps;
  final int asOfBlock;
  final String tier;
  final String formulaVersion;

  bool get isFinalized => tier == 'finalized';
  bool get isEmpty => series.isEmpty;

  factory PoolPerformance.fromJson(Map<String, dynamic> j) => PoolPerformance(
    series: _list(j['series']).map(NavPoint.fromJson).toList(),
    returnBps: _i(j, 'returnBps'),
    maxDrawdownBps: _i(j, 'maxDrawdownBps'),
    asOfBlock: _i(j, 'asOfBlock'),
    tier: _s(j, 'tier', null, 'indexed'),
    formulaVersion: _s(j, 'formulaVersion'),
  );
}

enum LeaderOrderKind { limit, ioc, cancel, claim, sellForRedeems }

class LeaderOrderRequest {
  const LeaderOrderRequest({
    required this.pool,
    required this.kind,
    this.isBid = true,
    this.price = '',
    this.baseAmount = '',
    this.orderId = 0,
    this.maxLevels = 5,
    this.hintPrice = '',
  });

  final String pool;
  final LeaderOrderKind kind;
  final bool isBid;
  final String price;
  final String baseAmount;
  final int orderId;
  final int maxLevels;
  final String hintPrice;

  Map<String, dynamic> toJson() => {
    'pool': pool,
    'kind': switch (kind) {
      LeaderOrderKind.limit => 'LIMIT',
      LeaderOrderKind.ioc => 'IOC',
      LeaderOrderKind.cancel => 'CANCEL',
      LeaderOrderKind.claim => 'CLAIM',
      LeaderOrderKind.sellForRedeems => 'SELL_FOR_REDEEMS',
    },
    'isBid': isBid,
    'price': price,
    'baseAmount': baseAmount,
    'orderId': orderId,
    'maxLevels': maxLevels,
    'hintPrice': hintPrice,
  };
}

/// The agent discovery document: chain, version, markets, capabilities.
class AgentInfo {
  AgentInfo({
    required this.chainId,
    required this.version,
    required this.network,
    required this.markets,
    required this.canCreatePool,
  });

  final int chainId;
  final String version;
  final String network;
  final List<Market> markets;
  final bool canCreatePool;

  bool get isLocal => network == 'anvil' || network.startsWith('local');

  factory AgentInfo.fromJson(Map<String, dynamic> j) {
    final caps = _m(j['capabilities']);
    return AgentInfo(
      chainId: _i(j, 'chainId'),
      version: _s(j, 'version'),
      network: _s(j, 'network'),
      markets: _list(j['markets']).map(Market.fromJson).toList(),
      canCreatePool: caps['socialtrader_create_pool'] == true,
    );
  }
}
