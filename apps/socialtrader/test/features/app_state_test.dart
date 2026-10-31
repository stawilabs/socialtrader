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
}
