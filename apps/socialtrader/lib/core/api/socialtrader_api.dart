import 'package:socialtrader/core/api/models.dart';

/// Everything the app needs from the socialtrader service. Tests fake this.
abstract class SocialTraderApi {
  Future<AgentInfo> agent();
  Future<List<Market>> listMarkets();
  Future<BookSnapshot> getBook(String marketId);
  Future<List<Pool>> listPools();
  Future<Pool> getPool(String address);
  Future<Membership> getMembership(String pool, String wallet);
  Future<PoolPerformance> getPoolPerformance(String pool);

  /// Deposit calldata. With [owner] (the sending wallet) the service answers `failed_precondition`
  /// until that wallet's allowance to the pool covers [assets]; see [preparePoolApproval].
  Future<PreparedTx> preparePoolDeposit({
    required String pool,
    required String assets,
    required String receiver,
    String owner = '',
  });

  /// The quote-token approval a deposit needs: `approve(pool, assets)`, sent before the first deposit.
  Future<PreparedTx> preparePoolApproval({required String pool, required String assets});
  Future<PreparedTx> preparePoolRedeem({required String pool, required String shares, required String receiver});
  Future<PreparedTx> prepareLeaderOrder(LeaderOrderRequest request);
  Future<PreparedTx> prepareTx(String intent, Map<String, String> params);
  Future<Map<String, VaultBalance>> getPortfolio(String wallet);
}
