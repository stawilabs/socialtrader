import 'package:flutter/foundation.dart';
import 'package:socialtrader/core/api/api_client.dart';
import 'package:socialtrader/core/wallet/wallet_service.dart';

/// Shared app state: API health, flags, addresses, book, portfolio.
class AppState extends ChangeNotifier {
  AppState({required this.api, required this.wallet});

  final ApiClient api;
  final WalletService wallet;

  bool loading = true;
  String? error;
  Map<String, dynamic>? status;
  Map<String, bool> flags = {};
  Map<String, dynamic>? addresses;
  Map<String, dynamic>? platformCaps;
  List<Map<String, dynamic>> markets = [];
  List<Map<String, dynamic>> leaderboard = [];
  BookSnapshot? book;
  Map<String, VaultBalance> balances = {};
  String activityLog = '';
  String selectedMarketId = 'S_USDC';

  String get marketId => selectedMarketId;

  Map<String, dynamic>? get selectedMarket {
    for (final m in markets) {
      if (m['id'] == selectedMarketId || m['symbol'] == selectedMarketId)
        return m;
    }
    return markets.isEmpty ? null : markets.first;
  }

  String get marketLabel {
    final m = selectedMarket;
    return m?['symbol']?.toString() ?? selectedMarketId;
  }

  Future<void> bootstrap() async {
    loading = true;
    error = null;
    notifyListeners();
    try {
      status = await api.status();
      flags = await api.flags();
      addresses = await api.addresses();
      try {
        platformCaps = await api.platformCapabilities();
      } catch (_) {}
      markets = await api.markets();
      if (markets.isNotEmpty) {
        final ids = markets
            .map((m) => m['id']?.toString() ?? '')
            .where((s) => s.isNotEmpty)
            .toList();
        if (!ids.contains(selectedMarketId)) {
          selectedMarketId = ids.first;
        }
      }
      await refreshBook();
      await refreshLeaderboard();
      if (wallet.isConnected) await refreshPortfolio();
    } catch (e) {
      error = e.toString();
    } finally {
      loading = false;
      notifyListeners();
    }
  }

  Future<void> refreshLeaderboard() async {
    try {
      leaderboard = await api.leaderboard();
      notifyListeners();
    } catch (e) {
      log('Leaderboard: $e');
      leaderboard = [];
      notifyListeners();
    }
  }

  Future<void> selectMarket(String id) async {
    selectedMarketId = id;
    notifyListeners();
    await refreshBook();
  }

  Future<void> refreshBook() async {
    try {
      book = await api.book(marketId);
      notifyListeners();
    } catch (e) {
      log('Book: $e');
    }
  }

  Future<void> refreshPortfolio() async {
    final addr = wallet.address;
    if (addr == null) return;
    try {
      balances = await api.portfolio(addr);
      notifyListeners();
    } catch (e) {
      log('Portfolio: $e');
    }
  }

  void clearBalances() {
    balances = {};
    notifyListeners();
  }

  void log(String msg) {
    final t = DateTime.now().toIso8601String().substring(11, 19);
    activityLog = '[$t] $msg\n$activityLog';
    if (activityLog.length > 4000) {
      activityLog = activityLog.substring(0, 4000);
    }
    notifyListeners();
  }

  String? contract(String name) {
    final c = addresses?['contracts'];
    if (c is Map && c[name] != null) return c[name].toString();
    return null;
  }

  Future<String> prepareAndSend(
    String intent,
    Map<String, String> params,
  ) async {
    log('${intent.toUpperCase()}…');
    final p = Map<String, String>.from(params);
    if (intent == 'place_limit' ||
        intent == 'place_ioc' ||
        intent == 'cancel') {
      p.putIfAbsent('market', () => marketId);
    }
    final tx = await api.prepare(intent, p);
    log(tx.description);
    final hash = await wallet.sendPrepared(tx);
    log('tx $hash');
    await Future<void>.delayed(const Duration(milliseconds: 1200));
    await refreshBook();
    await refreshPortfolio();
    return hash;
  }

  bool get isTradingLive =>
      flags['trading'] == true && status?['matching_paused'] != true;

  bool get hasOnChainVerification => true; // protocol design: CLOB settlement
}
