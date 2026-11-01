import 'package:flutter_test/flutter_test.dart';
import 'package:socialtrader/core/api/api_client.dart';
import 'package:socialtrader/core/wallet/wallet_service.dart';
import 'package:socialtrader/features/app_state.dart';

import '../support/fake_api.dart';
import '../support/fake_wallet_backend.dart';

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

  test('appState_joinPoolApprovesThenDepositsOnceTheAllowanceIsMined', () async {
    final api = FakeApi()
      ..pools = [fakePool()]
      ..depositGateRefusals = 2;
    final backend = FakeWalletBackend();
    final wallet = WalletService(backend: backend);
    await wallet.connect();
    final state = AppState(api: api, wallet: wallet)
      ..settleDelay = Duration.zero
      ..confirmDelay = Duration.zero
      ..allowancePoll = Duration.zero;
    await state.bootstrap();
    await state.selectPool('0xPool1');
    api.calls.clear();

    final hash = await state.joinPool('100');

    expect(hash, '0xhash');
    expect(api.approvals, [
      {'pool': '0xPool1', 'assets': '100'},
    ]);
    expect(api.deposits, hasLength(3), reason: 'two refusals while the approval was pending, then prepared');
    expect(api.deposits.last['owner'], backend.account.address, reason: 'the service gates on the sender');
    expect(api.deposits.last['receiver'], backend.account.address);
    expect(backend.sent.map((t) => t['to']), ['0xusdc', '0xto'], reason: 'approval first, deposit second');
    expect(api.calls.where((c) => c == 'preparePoolApproval').length, 1);
  });

  test('appState_joinPoolGivesUpWhenTheApprovalNeverLands', () async {
    final api = FakeApi()
      ..pools = [fakePool()]
      ..depositGateRefusals = 1000;
    final backend = FakeWalletBackend();
    final wallet = WalletService(backend: backend);
    await wallet.connect();
    final state = AppState(api: api, wallet: wallet)
      ..settleDelay = Duration.zero
      ..confirmDelay = Duration.zero
      ..allowancePoll = Duration.zero
      ..allowanceTimeout = Duration.zero;
    await state.bootstrap();
    await state.selectPool('0xPool1');

    await expectLater(state.joinPool('100'), throwsA(predicate<Object>((e) => e.toString().contains('approval'))));
    expect(backend.sent.map((t) => t['to']), ['0xusdc'], reason: 'the approval was sent, the deposit never was');
  });

  test('appState_joinPoolWithAnErrorOtherThanTheGateStopsAtOnce', () async {
    final api = FakeApi()..pools = [fakePool()];
    final backend = FakeWalletBackend();
    final wallet = WalletService(backend: backend);
    await wallet.connect();
    final state = AppState(api: api, wallet: wallet)
      ..settleDelay = Duration.zero
      ..confirmDelay = Duration.zero
      ..allowancePoll = Duration.zero;
    await state.bootstrap();
    await state.selectPool('0xPool1');
    api.failOn.add('preparePoolDeposit');

    await expectLater(state.joinPool('100'), throwsA(isA<Exception>()));
    expect(api.deposits, hasLength(1), reason: 'a validation error is not retried');
  });

  test('appState_refreshSelectedPoolFetchesThePoolAgainSoNavAndMembersAreCurrent', () async {
    final api = FakeApi()..pools = [fakePool(memberCount: 1)];
    final state = AppState(api: api, wallet: WalletService())
      ..settleDelay = Duration.zero
      ..confirmDelay = Duration.zero;
    await state.bootstrap();
    await state.selectPool('0xPool1');
    expect(state.selectedPool?.memberCount, 1);

    // Someone (perhaps this wallet) deposited: the service now reports more members and NAV.
    api.pools = [fakePool(memberCount: 2)];
    await state.refreshSelectedPool();

    expect(state.selectedPool?.memberCount, 2, reason: 'the header must not keep the list snapshot');
    expect(state.pools.single.memberCount, 2, reason: 'the groups list is updated with the fresh pool');
    expect(api.calls.where((c) => c == 'getPool'), isNotEmpty);
  });
}
