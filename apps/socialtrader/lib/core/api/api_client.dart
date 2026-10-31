import 'dart:convert';

import 'package:http/http.dart' as http;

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
        to: j['to'] as String,
        data: j['data'] as String,
        value: (j['value'] ?? '0').toString(),
        chainId: (j['chain_id'] as num).toInt(),
        description: (j['description'] ?? '').toString(),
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
  });

  final List<BookLevel> bids;
  final List<BookLevel> asks;
  final String? lastTradePrice;
  final String? bestBid;
  final String? bestAsk;

  factory BookSnapshot.fromJson(Map<String, dynamic> j) {
    List<BookLevel> parse(String key) {
      final raw = j[key];
      if (raw is! List) return [];
      return raw
          .map((e) => BookLevel(
                price: '${(e as Map)['price']}',
                size: '${e['size']}',
              ))
          .toList();
    }

    return BookSnapshot(
      bids: parse('bids'),
      asks: parse('asks'),
      lastTradePrice: j['last_trade_price']?.toString(),
      bestBid: j['best_bid']?.toString(),
      bestAsk: j['best_ask']?.toString(),
    );
  }
}

class VaultBalance {
  VaultBalance({required this.free, required this.reserved, required this.claimable});
  final String free;
  final String reserved;
  final String claimable;

  factory VaultBalance.fromJson(Map<String, dynamic> j) => VaultBalance(
        free: '${j['free'] ?? 0}',
        reserved: '${j['reserved'] ?? 0}',
        claimable: '${j['claimable'] ?? 0}',
      );
}

class ApiClient {
  ApiClient({required this.baseUrl, http.Client? client}) : _client = client ?? http.Client();

  final String baseUrl;
  final http.Client _client;

  Uri _u(String path) => Uri.parse('$baseUrl$path');

  Future<Map<String, dynamic>> _get(String path) async {
    final res = await _client.get(_u(path));
    return _decode(res);
  }

  Future<Map<String, dynamic>> _post(String path, Map<String, dynamic> body) async {
    final res = await _client.post(
      _u(path),
      headers: {'Content-Type': 'application/json'},
      body: jsonEncode(body),
    );
    return _decode(res);
  }

  Map<String, dynamic> _decode(http.Response res) {
    final map = jsonDecode(res.body.isEmpty ? '{}' : res.body);
    if (res.statusCode >= 400) {
      if (map is Map<String, dynamic>) {
        throw ApiException(
          map['message']?.toString() ?? map['error']?.toString() ?? 'HTTP ${res.statusCode}',
          statusCode: res.statusCode,
          code: map['error']?.toString(),
        );
      }
      throw ApiException('HTTP ${res.statusCode}', statusCode: res.statusCode);
    }
    if (map is Map<String, dynamic>) return map;
    return {'data': map};
  }

  Future<Map<String, dynamic>> status() => _get('/v1/system/status');

  Future<Map<String, bool>> flags() async {
    final j = await _get('/v1/system/flags');
    return j.map((k, v) => MapEntry(k, v == true));
  }

  Future<Map<String, dynamic>> addresses() => _get('/v1/system/addresses');

  Future<List<Map<String, dynamic>>> markets() async {
    final j = await _get('/v1/markets');
    final list = j['markets'];
    if (list is! List) return [];
    return list.map((e) => Map<String, dynamic>.from(e as Map)).toList();
  }

  Future<BookSnapshot> book(String marketId) async {
    final j = await _get('/v1/markets/$marketId/book');
    return BookSnapshot.fromJson(j);
  }

  Future<Map<String, dynamic>> platformCapabilities() => _get('/v1/platform/capabilities');

  Future<Map<String, VaultBalance>> portfolio(String address) async {
    final j = await _get('/v1/portfolio/$address');
    final bals = j['balances'];
    if (bals is! Map) return {};
    return bals.map((k, v) => MapEntry(
          k.toString(),
          VaultBalance.fromJson(Map<String, dynamic>.from(v as Map)),
        ));
  }

  Future<PreparedTx> prepare(String intent, Map<String, String> params) async {
    final j = await _post('/v1/tx/prepare', {
      'intent': intent,
      'params': params,
    });
    return PreparedTx.fromJson(j);
  }

  /// On-chain fill leaderboard (verification_tier: indexed | finalized).
  Future<List<Map<String, dynamic>>> leaderboard() async {
    final j = await _get('/v1/leaderboard');
    final list = j['traders'];
    if (list is! List) return [];
    return list.map((e) => Map<String, dynamic>.from(e as Map)).toList();
  }

  Future<Map<String, dynamic>?> profile(String wallet) async {
    try {
      return await _get('/v1/profiles/$wallet');
    } catch (_) {
      return null;
    }
  }
}
