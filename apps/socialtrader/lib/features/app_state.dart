import 'package:flutter/foundation.dart';
import 'package:socialtrader/core/api/api_client.dart';
import 'package:socialtrader/core/wallet/wallet_service.dart';

/// Shared app state: chain info, markets, book, pools and the connected wallet's positions.
class AppState extends ChangeNotifier {
  AppState({required this.api, required this.wallet});

  final SocialTraderApi api;
  final WalletService wallet;

  bool loading = true;
  String? error;
  AgentInfo? agent;
  List<Market> markets = [];
  List<Pool> pools = [];
  Map<String, PoolPerformance> performances = {};
  String selectedMarketId = 'S_USDC';
  BookSnapshot? book;

  Pool? selectedPool;
  PoolPerformance? performance;
  Membership? membership;
  bool poolLoading = false;

  Map<String, VaultBalance> balances = {};
  Map<String, Membership> myMemberships = {};
  String activityLog = '';

  int get chainId => agent?.chainId ?? 0;
  bool get isLocalNetwork => agent?.isLocal ?? false;
  bool get isTradingLive => markets.isNotEmpty;
  String get marketId => selectedMarketId;

  Market? get selectedMarket {
    for (final m in markets) {
      if (m.id == selectedMarketId) return m;
    }
    return markets.isEmpty ? null : markets.first;
  }

  String get marketLabel => selectedMarket?.symbol ?? selectedMarketId;

  Future<void> bootstrap() async {
    loading = true;
    error = null;
    notifyListeners();
    try {
      agent = await api.agent();
      markets = agent!.markets;
      if (markets.isEmpty) {
        markets = await api.listMarkets();
      }
      if (markets.isNotEmpty && !markets.any((m) => m.id == selectedMarketId)) {
        selectedMarketId = markets.first.id;
      }
      await refreshPools();
      if (markets.isNotEmpty) await refreshBook();
      if (wallet.isConnected) await refreshPortfolio();
    } catch (e) {
      error = e.toString();
    } finally {
      loading = false;
      notifyListeners();
    }
  }

  Future<void> refreshPools() async {
    pools = await api.listPools();
    final perf = <String, PoolPerformance>{};
    for (final p in pools) {
      try {
        perf[p.address] = await api.getPoolPerformance(p.address);
      } catch (e) {
        log('Performance ${p.label}: $e');
      }
    }
    performances = perf;
    notifyListeners();
  }

  Future<void> selectPool(String address) async {
    poolLoading = true;
    error = null;
    notifyListeners();
    try {
      selectedPool =
          pools.where((p) => p.address.toLowerCase() == address.toLowerCase()).firstOrNull ??
          await api.getPool(address);
      performance = await api.getPoolPerformance(selectedPool!.address);
      performances[selectedPool!.address] = performance!;
      membership = wallet.isConnected ? await api.getMembership(selectedPool!.address, wallet.address!) : null;
    } catch (e) {
      error = e.toString();
    } finally {
      poolLoading = false;
      notifyListeners();
    }
  }

  Future<void> refreshSelectedPool() async {
    final p = selectedPool;
    if (p == null) return;
    await selectPool(p.address);
  }

  Future<void> selectMarket(String id) async {
    selectedMarketId = id;
    notifyListeners();
    await refreshBook();
  }

  Future<void> refreshBook() async {
    try {
      book = await api.getBook(marketId);
      notifyListeners();
    } catch (e) {
      log('Book: $e');
    }
  }

  Future<void> refreshPortfolio() async {
    final addr = wallet.address;
    if (addr == null) return;
    try {
      balances = await api.getPortfolio(addr);
    } catch (e) {
      log('Portfolio: $e');
    }
    final mine = <String, Membership>{};
    for (final p in pools) {
      try {
        final m = await api.getMembership(p.address, addr);
        if (m.hasShares || m.hasQueued) mine[p.address] = m;
      } catch (e) {
        log('Membership ${p.label}: $e');
      }
    }
    myMemberships = mine;
    notifyListeners();
  }

  void clearBalances() {
    balances = {};
    myMemberships = {};
    membership = null;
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

  Future<String> _send(PreparedTx tx) async {
    log(tx.description);
    final hash = await wallet.sendPrepared(tx);
    log('tx $hash');
    await Future<void>.delayed(const Duration(milliseconds: 1200));
    return hash;
  }

  /// Direct trading and vault intents (approve, deposit, withdraw, claim_to_free, place_limit, place_ioc, cancel, mint).
  Future<String> prepareAndSend(String intent, Map<String, String> params) async {
    log('${intent.toUpperCase()}…');
    final p = Map<String, String>.from(params);
    if (intent == 'place_limit' || intent == 'place_ioc' || intent == 'cancel') {
      p.putIfAbsent('market', () => marketId);
    }
    final hash = await _send(await api.prepareTx(intent, p));
    await refreshBook();
    await refreshPortfolio();
    return hash;
  }

  Future<String> joinPool(String assets) async {
    final pool = selectedPool;
    final me = wallet.address;
    if (pool == null || me == null) throw StateError('Connect a wallet and open a group first');
    log('JOIN ${pool.label} with $assets…');
    final hash = await _send(await api.preparePoolDeposit(pool: pool.address, assets: assets, receiver: me));
    await refreshSelectedPool();
    await refreshPortfolio();
    return hash;
  }

  Future<String> redeemPool(String shares) async {
    final pool = selectedPool;
    final me = wallet.address;
    if (pool == null || me == null) throw StateError('Connect a wallet and open a group first');
    log('REDEEM $shares shares of ${pool.label}…');
    final hash = await _send(await api.preparePoolRedeem(pool: pool.address, shares: shares, receiver: me));
    await refreshSelectedPool();
    await refreshPortfolio();
    return hash;
  }

  Future<String> leaderOrder(LeaderOrderRequest request) async {
    log('LEADER ${request.kind.name}…');
    final hash = await _send(await api.prepareLeaderOrder(request));
    await refreshBook();
    await refreshSelectedPool();
    return hash;
  }
}
