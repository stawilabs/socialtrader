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

  /// Error from the last pool fetch; separate from [error] (bootstrap) so one never hides the other.
  String? poolError;
  int _poolRequest = 0;

  /// Wait after a transaction hash before the first refresh, then again before a confirming refresh.
  Duration settleDelay = const Duration(milliseconds: 1200);
  Duration confirmDelay = const Duration(seconds: 3);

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
    final req = ++_poolRequest;
    final sameAddress = selectedPool?.address.toLowerCase() == address.toLowerCase();
    if (!sameAddress) {
      // Never show the previous pool's data (or its join target) under the new route.
      selectedPool = null;
      performance = null;
      membership = null;
    }
    poolLoading = true;
    poolError = null;
    notifyListeners();
    try {
      // Always fetch: the groups list is a snapshot, and NAV and member count move with every
      // deposit, redeem and trade (including the ones this wallet just made).
      final pool = await api.getPool(address);
      final perf = await api.getPoolPerformance(pool.address);
      final mem = wallet.isConnected ? await api.getMembership(pool.address, wallet.address!) : null;
      if (req != _poolRequest) return; // superseded by a newer selection
      selectedPool = pool;
      final i = pools.indexWhere((p) => p.address.toLowerCase() == pool.address.toLowerCase());
      if (i >= 0) pools[i] = pool;
      performance = perf;
      performances[pool.address] = perf;
      membership = mem;
    } catch (e) {
      if (req != _poolRequest) return;
      poolError = e.toString();
      membership = null; // unknown, never \"no shares\"
      if (!sameAddress) selectedPool = null;
    } finally {
      if (req == _poolRequest) {
        poolLoading = false;
        notifyListeners();
      }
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
    final sel = selectedPool;
    if (sel != null) {
      try {
        membership = await api.getMembership(sel.address, addr);
        poolError = null;
      } catch (e) {
        poolError = e.toString();
      }
    }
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
    await Future<void>.delayed(settleDelay);
    return hash;
  }

  /// A hash only means "submitted": refresh now, then once more after [confirmDelay] so the UI
  /// catches up with the chain without the user pulling to refresh.
  Future<void> _afterTx(Future<void> Function() refresh) async {
    await refresh();
    if (confirmDelay > Duration.zero) await Future<void>.delayed(confirmDelay);
    await refresh();
  }

  /// Direct trading and vault intents (approve, deposit, withdraw, claim_to_free, place_limit, place_ioc, cancel, mint).
  Future<String> prepareAndSend(String intent, Map<String, String> params) async {
    log('${intent.toUpperCase()}…');
    final p = Map<String, String>.from(params);
    if (intent == 'place_limit' || intent == 'place_ioc' || intent == 'cancel') {
      p.putIfAbsent('market', () => marketId);
    }
    final hash = await _send(await api.prepareTx(intent, p));
    await _afterTx(() async {
      await refreshBook();
      await refreshPortfolio();
    });
    return hash;
  }

  /// How often the deposit is re-prepared while the approval is pending, and for how long.
  Duration allowancePoll = const Duration(seconds: 2);
  Duration allowanceTimeout = const Duration(minutes: 2);

  /// Joining is two signatures: approve the pool to pull the quote asset, then deposit. The service
  /// refuses to prepare the deposit until the approval is mined, so the deposit can never revert on
  /// allowance; this waits for that moment instead of asking the user to come back.
  Future<String> joinPool(String assets) async {
    final pool = selectedPool;
    final me = wallet.address;
    if (pool == null || me == null) throw StateError('Connect a wallet and open a group first');
    log('JOIN ${pool.label} with $assets…');
    final approval = await _send(await api.preparePoolApproval(pool: pool.address, assets: assets));
    final deposit = await _awaitAllowance(
      () => api.preparePoolDeposit(pool: pool.address, assets: assets, receiver: me, owner: me),
      approval,
    );
    final hash = await _send(deposit);
    await _afterTx(() async {
      await refreshSelectedPool();
      await refreshPortfolio();
    });
    return hash;
  }

  Future<PreparedTx> _awaitAllowance(Future<PreparedTx> Function() prepare, String approvalHash) async {
    final started = DateTime.now();
    var waited = false;
    while (true) {
      try {
        return await prepare();
      } on ApiException catch (e) {
        if (e.code != 'failed_precondition') rethrow;
        if (DateTime.now().difference(started) >= allowanceTimeout) {
          throw StateError(
            'The approval ($approvalHash) has not been confirmed yet. Commit again once it is mined; '
            'nothing was deposited.',
          );
        }
        if (!waited) log('waiting for the approval to be mined…');
        waited = true;
        await Future<void>.delayed(allowancePoll);
      }
    }
  }

  Future<String> redeemPool(String shares) async {
    final pool = selectedPool;
    final me = wallet.address;
    if (pool == null || me == null) throw StateError('Connect a wallet and open a group first');
    log('REDEEM $shares shares of ${pool.label}…');
    final hash = await _send(await api.preparePoolRedeem(pool: pool.address, shares: shares, receiver: me));
    await _afterTx(() async {
      await refreshSelectedPool();
      await refreshPortfolio();
    });
    return hash;
  }

  Future<String> leaderOrder(LeaderOrderRequest request) async {
    log('LEADER ${request.kind.name}…');
    final hash = await _send(await api.prepareLeaderOrder(request));
    await _afterTx(() async {
      await refreshBook();
      await refreshSelectedPool();
    });
    return hash;
  }
}
