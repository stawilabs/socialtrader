import 'dart:convert';

import 'package:http/http.dart' as http;
import 'package:socialtrader/core/api/models.dart';
import 'package:socialtrader/core/api/socialtrader_api.dart';

export 'package:socialtrader/core/api/models.dart';
export 'package:socialtrader/core/api/socialtrader_api.dart';

/// Connect-protocol JSON client: `POST {base}/socialtrader.v1.<Service>/<Method>` with a JSON body.
/// Connect errors arrive as `{"code": "...", "message": "..."}` and surface as [ApiException].
class ApiClient implements SocialTraderApi {
  ApiClient({required this.baseUrl, http.Client? client})
    : _client = client ?? http.Client();

  final String baseUrl;
  final http.Client _client;

  static const _jsonHeaders = {'Content-Type': 'application/json'};

  Future<Map<String, dynamic>> _call(
    String service,
    String method,
    Map<String, dynamic> body,
  ) async {
    final res = await _client.post(
      Uri.parse('$baseUrl/socialtrader.v1.$service/$method'),
      headers: _jsonHeaders,
      body: jsonEncode(body),
    );
    return _decode(res);
  }

  Future<Map<String, dynamic>> _get(String path) async =>
      _decode(await _client.get(Uri.parse('$baseUrl$path')));

  Map<String, dynamic> _decode(http.Response res) {
    Object? parsed;
    try {
      parsed = res.body.isEmpty ? <String, dynamic>{} : jsonDecode(res.body);
    } catch (_) {
      parsed = null;
    }
    final map = parsed is Map ? Map<String, dynamic>.from(parsed) : null;
    if (res.statusCode >= 400) {
      throw ApiException(
        map?['message']?.toString() ??
            map?['error']?.toString() ??
            'HTTP ${res.statusCode}',
        statusCode: res.statusCode,
        code: map?['code']?.toString() ?? map?['error']?.toString(),
      );
    }
    return map ?? {'data': parsed};
  }

  static Map<String, dynamic> _obj(Map<String, dynamic> j, String key) =>
      j[key] is Map ? Map<String, dynamic>.from(j[key] as Map) : j;

  static List<Map<String, dynamic>> _arr(Map<String, dynamic> j, String key) {
    final v = j[key];
    if (v is! List) return const [];
    return v.map((e) => Map<String, dynamic>.from(e as Map)).toList();
  }

  @override
  Future<AgentInfo> agent() async =>
      AgentInfo.fromJson(await _get('/v1/agent'));

  @override
  Future<List<Market>> listMarkets() async => _arr(
    await _call('MarketService', 'ListMarkets', {}),
    'markets',
  ).map(Market.fromJson).toList();

  @override
  Future<BookSnapshot> getBook(String marketId) async => BookSnapshot.fromJson(
    await _call('MarketService', 'GetBook', {'marketId': marketId}),
  );

  @override
  Future<List<Pool>> listPools() async => _arr(
    await _call('PoolService', 'ListPools', {}),
    'pools',
  ).map(Pool.fromJson).toList();

  @override
  Future<Pool> getPool(String address) async => Pool.fromJson(
    _obj(await _call('PoolService', 'GetPool', {'pool': address}), 'pool'),
  );

  @override
  Future<Membership> getMembership(String pool, String wallet) async =>
      Membership.fromJson(
        _obj(
          await _call('PoolService', 'GetMembership', {
            'pool': pool,
            'wallet': wallet,
          }),
          'membership',
        ),
      );

  @override
  Future<PoolPerformance> getPoolPerformance(String pool) async =>
      PoolPerformance.fromJson(
        await _call('PoolService', 'GetPoolPerformance', {'pool': pool}),
      );

  @override
  Future<PreparedTx> preparePoolDeposit({
    required String pool,
    required String assets,
    required String receiver,
  }) async => PreparedTx.fromJson(
    await _call('PoolService', 'PreparePoolDeposit', {
      'pool': pool,
      'assets': assets,
      'receiver': receiver,
    }),
  );

  @override
  Future<PreparedTx> preparePoolRedeem({
    required String pool,
    required String shares,
    required String receiver,
  }) async => PreparedTx.fromJson(
    await _call('PoolService', 'PreparePoolRedeem', {
      'pool': pool,
      'shares': shares,
      'receiver': receiver,
    }),
  );

  @override
  Future<PreparedTx> prepareLeaderOrder(LeaderOrderRequest request) async =>
      PreparedTx.fromJson(
        await _call('PoolService', 'PrepareLeaderOrder', request.toJson()),
      );

  @override
  Future<PreparedTx> prepareTx(
    String intent,
    Map<String, String> params,
  ) async => PreparedTx.fromJson(
    await _call('TradingService', 'PrepareTx', {
      'intent': intent,
      'params': params,
    }),
  );

  @override
  Future<Map<String, VaultBalance>> getPortfolio(String wallet) async {
    final j = await _call('TradingService', 'GetPortfolio', {'wallet': wallet});
    final bals = j['balances'];
    if (bals is! Map) return {};
    return bals.map(
      (k, v) => MapEntry(
        k.toString(),
        VaultBalance.fromJson(Map<String, dynamic>.from(v as Map)),
      ),
    );
  }

  // ---------------------------------------------------------------------------
  // Transitional shims for screens not yet moved to the new API (removed in Task 2).
  // ---------------------------------------------------------------------------

  Future<Map<String, dynamic>> status() async {
    final a = await agent();
    return {'chain_id': a.chainId, 'version': a.version};
  }

  Future<Map<String, bool>> flags() async => {'trading': true};

  Future<Map<String, dynamic>> addresses() async => {};

  Future<List<Map<String, dynamic>>> markets() async => (await listMarkets())
      .map((m) => {'id': m.id, 'symbol': m.symbol})
      .toList();

  Future<BookSnapshot> book(String marketId) => getBook(marketId);

  Future<Map<String, dynamic>> platformCapabilities() async => {};

  Future<Map<String, VaultBalance>> portfolio(String address) =>
      getPortfolio(address);

  Future<PreparedTx> prepare(String intent, Map<String, String> params) =>
      prepareTx(intent, params);

  Future<List<Map<String, dynamic>>> leaderboard() async => [];

  Future<Map<String, dynamic>?> profile(String wallet) async => null;
}
