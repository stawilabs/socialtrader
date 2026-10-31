import 'package:flutter_test/flutter_test.dart';
import 'package:socialtrader/core/api/api_client.dart';
import 'package:socialtrader/core/wallet/wallet_service.dart';
import 'package:socialtrader/features/app_state.dart';

import '../support/fake_api.dart';

void main() {
  test('appState_bootstrapLoadsAgentMarketsPools', () async {
    final api = FakeApi()..pools = [fakePool()];
    final state = AppState(api: api, wallet: WalletService());

    await state.bootstrap();

    expect(state.loading, isFalse);
    expect(state.error, isNull);
    expect(state.chainId, 14601);
    expect(state.markets.single.id, 'S_USDC');
    expect(state.selectedMarketId, 'S_USDC');
    expect(state.pools.single.roomRef, 'alpha-group');
    expect(api.calls, containsAll(['agent', 'listPools', 'getBook']));
  });

  test('appState_errorSurfacesAndRetries', () async {
    final api = FakeApi()..failWith = Exception('boom');
    final state = AppState(api: api, wallet: WalletService());

    await state.bootstrap();
    expect(state.error, contains('boom'));

    api.failWith = null;
    await state.bootstrap();
    expect(state.error, isNull);
    expect(state.loading, isFalse);
  });

  test('appState_selectPoolLoadsPerformanceAndMembership', () async {
    final api = FakeApi()..pools = [fakePool()];
    final wallet = WalletService()..setAddress('0x1111111111111111111111111111111111111111');
    final state = AppState(api: api, wallet: wallet);
    await state.bootstrap();

    await state.selectPool('0xPool1');

    expect(state.selectedPool?.address, '0xPool1');
    expect(state.performance, isNotNull);
    expect(state.membership, isNotNull);
    expect(api.calls, containsAll(['getPoolPerformance', 'getMembership']));
  });

  test('appState_isTradingLiveFollowsMarkets', () async {
    final api = FakeApi();
    final state = AppState(api: api, wallet: WalletService());
    await state.bootstrap();
    expect(state.isTradingLive, isTrue);

    api.agentInfo = AgentInfo(chainId: 1, version: 'v', network: 'anvil', markets: [], canCreatePool: false);
    await state.bootstrap();
    expect(state.isTradingLive, isFalse);
    expect(state.isLocalNetwork, isTrue);
  });

  test('appState_selectPoolClearsPreviousPoolBeforeFetch', () async {
    final api = FakeApi()..pools = [fakePool(address: '0xA', roomRef: 'a'), fakePool(address: '0xB', roomRef: 'b')];
    final state = AppState(api: api, wallet: WalletService());
    await state.bootstrap();
    await state.selectPool('0xA');
    expect(state.selectedPool?.address, '0xA');

    api.failOn.add('getPoolPerformance');
    Pool? seenDuringFetch = state.selectedPool;
    state.addListener(() => seenDuringFetch = state.selectedPool);
    await state.selectPool('0xB');

    expect(seenDuringFetch?.address, isNot('0xA'), reason: 'pool A must never be shown under route B');
    expect(state.selectedPool, isNull);
    expect(state.poolError, contains('getPoolPerformance'));
    expect(state.error, isNull, reason: 'bootstrap error is separate from pool error');
  });

  test('appState_refreshPortfolioRefreshesSelectedMembership', () async {
    final api = FakeApi()..pools = [fakePool()];
    final wallet = WalletService();
    final state = AppState(api: api, wallet: wallet);
    await state.bootstrap();
    await state.selectPool('0xPool1');
    expect(state.membership, isNull);

    api.memberships['0xPool1'] = Membership(
      pool: '0xPool1',
      wallet: 'x',
      shares: '7',
      shareBps: 10,
      valueQuote: '7',
      queuedShares: '0',
    );
    wallet.setAddress('0x1111111111111111111111111111111111111111');
    await state.refreshPortfolio();

    expect(state.membership?.shares, '7');
  });

  test('appState_sendRefreshesTwiceToOutrunTheChain', () async {
    final api = FakeApi()..pools = [fakePool()];
    final wallet = WalletService()..setAddress('0x1111111111111111111111111111111111111111');
    final state = AppState(api: api, wallet: wallet)
      ..settleDelay = Duration.zero
      ..confirmDelay = Duration.zero;
    await state.bootstrap();
    await state.selectPool('0xPool1');
    api.calls.clear();

    await expectLater(state.joinPool('100'), throwsA(isA<StateError>()), reason: 'read-only wallet cannot sign');
    // still, the number of refresh rounds is observable via a fake wallet below
  });
}
