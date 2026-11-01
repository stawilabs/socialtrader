import 'package:socialtrader/core/api/api_client.dart';

/// Scriptable fake for widget and state tests. Every method returns the
/// configured value or throws the configured error.
class FakeApi implements SocialTraderApi {
  AgentInfo agentInfo = AgentInfo(
    chainId: 14601,
    version: 'test',
    network: 'sonic-testnet',
    markets: [
      Market.fromJson({
        'id': 'S_USDC',
        'symbol': 'S/USDC',
        'order_book': '0xbook',
        'base_symbol': 'wS',
        'quote_symbol': 'USDC',
        'base_decimals': 18,
        'quote_decimals': 6,
      }),
    ],
    canCreatePool: false,
  );
  List<Pool> pools = [];
  Map<String, PoolPerformance> performance = {};
  Map<String, Membership> memberships = {};
  BookSnapshot bookSnapshot = BookSnapshot(bids: [], asks: []);
  Map<String, VaultBalance> balances = {};
  Object? failWith;

  /// Method names (e.g. 'getMembership') that throw [failWith] or a generic error.
  final Set<String> failOn = {};
  final List<String> calls = [];
  final List<LeaderOrderRequest> leaderOrders = [];
  final List<Map<String, String>> deposits = [];
  final List<Map<String, String>> approvals = [];

  /// How many preparePoolDeposit calls answer FAILED_PRECONDITION (allowance not mined yet) before succeeding.
  int depositGateRefusals = 0;
  PreparedTx prepared = PreparedTx(to: '0xto', data: '0x', value: '0', chainId: 14601, description: 'test tx');

  T _ok<T>(String name, T v) {
    calls.add(name);
    if (failWith != null) throw failWith!;
    if (failOn.contains(name)) throw Exception('$name failed');
    return v;
  }

  @override
  Future<AgentInfo> agent() async => _ok('agent', agentInfo);
  @override
  Future<List<Market>> listMarkets() async => _ok('listMarkets', agentInfo.markets);
  @override
  Future<BookSnapshot> getBook(String marketId) async => _ok('getBook', bookSnapshot);
  @override
  Future<List<Pool>> listPools() async => _ok('listPools', pools);
  @override
  Future<Pool> getPool(String address) async {
    final found = pools.where((p) => p.address == address).firstOrNull;
    return _ok('getPool', found ?? (throw Exception('getPool failed: unknown pool $address')));
  }

  @override
  Future<Membership> getMembership(String pool, String wallet) async => _ok(
    'getMembership',
    memberships[pool] ??
        Membership(pool: pool, wallet: wallet, shares: '0', shareBps: 0, valueQuote: '0', queuedShares: '0'),
  );
  @override
  Future<PoolPerformance> getPoolPerformance(String pool) async => _ok(
    'getPoolPerformance',
    performance[pool] ??
        PoolPerformance(
          series: [],
          returnBps: 0,
          maxDrawdownBps: 0,
          asOfBlock: 0,
          tier: 'indexed',
          formulaVersion: 'v1',
        ),
  );
  @override
  Future<PreparedTx> preparePoolDeposit({
    required String pool,
    required String assets,
    required String receiver,
    String owner = '',
  }) async {
    deposits.add({'pool': pool, 'assets': assets, 'receiver': receiver, 'owner': owner});
    calls.add('preparePoolDeposit');
    if (failWith != null) throw failWith!;
    if (failOn.contains('preparePoolDeposit')) throw Exception('preparePoolDeposit failed');
    if (depositGateRefusals > 0) {
      depositGateRefusals--;
      throw ApiException(
        'allowance 0 USDC is below the 100 committed; approve the pool first and retry once that transaction is mined',
        code: 'failed_precondition',
      );
    }
    return prepared;
  }

  @override
  Future<PreparedTx> preparePoolApproval({required String pool, required String assets}) async {
    approvals.add({'pool': pool, 'assets': assets});
    return _ok('preparePoolApproval', approval);
  }

  PreparedTx approval = PreparedTx(to: '0xusdc', data: '0xapprove', value: '0', chainId: 14601, description: 'approve');

  @override
  Future<PreparedTx> preparePoolRedeem({
    required String pool,
    required String shares,
    required String receiver,
  }) async => _ok('preparePoolRedeem', prepared);
  @override
  Future<PreparedTx> prepareLeaderOrder(LeaderOrderRequest request) async {
    leaderOrders.add(request);
    return _ok('prepareLeaderOrder', prepared);
  }

  @override
  Future<PreparedTx> prepareTx(String intent, Map<String, String> params) async => _ok('prepareTx', prepared);
  @override
  Future<Map<String, VaultBalance>> getPortfolio(String wallet) async => _ok('getPortfolio', balances);
}

Pool fakePool({
  String address = '0xPool1',
  String leader = '0xLeader',
  String roomRef = 'alpha-group',
  String tier = 'indexed',
  int memberCount = 4,
}) => Pool(
  address: address,
  marketId: 'S_USDC',
  leader: leader,
  roomRef: roomRef,
  nav: '4000000000',
  navPerShare: '1050000000000000000',
  totalShares: '3809523809',
  memberCount: memberCount,
  performanceFeeBps: 1000,
  minLeaderSkinBps: 1000,
  maxTvlQuote: '0',
  paused: false,
  asOfBlock: 100,
  tier: tier,
);

class PoolPerformanceFixture {
  static PoolPerformance up() => PoolPerformance(
    series: [
      NavPoint(block: 1, at: DateTime.utc(2026, 11, 1), navPerShare: '1000000000000000000', nav: '1000'),
      NavPoint(block: 2, at: DateTime.utc(2026, 11, 2), navPerShare: '1100000000000000000', nav: '1100'),
    ],
    returnBps: 1000,
    maxDrawdownBps: 0,
    asOfBlock: 5,
    tier: 'finalized',
    formulaVersion: 'pool-nav-v1',
  );

  static PoolPerformance down() => PoolPerformance(
    series: [
      NavPoint(block: 1, at: DateTime.utc(2026, 11, 1), navPerShare: '1000000000000000000', nav: '1000'),
      NavPoint(block: 2, at: DateTime.utc(2026, 11, 2), navPerShare: '950000000000000000', nav: '950'),
    ],
    returnBps: -500,
    maxDrawdownBps: 700,
    asOfBlock: 5,
    tier: 'indexed',
    formulaVersion: 'pool-nav-v1',
  );
}
