import 'package:material_ui/material_ui.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:provider/provider.dart';
import 'package:socialtrader/core/api/api_client.dart';
import 'package:socialtrader/core/wallet/wallet_service.dart';
import 'package:socialtrader/features/app_state.dart';
import 'package:socialtrader/features/groups/join_card.dart';
import 'package:socialtrader/features/groups/leader_panel.dart';
import 'package:socialtrader/features/groups/pool_screen.dart';

import '../../support/fake_api.dart';

const kMember = '0x1111111111111111111111111111111111111111';
const kLeaderChecksum = '0xAbCdEf0000000000000000000000000000000001';

Widget wrap(AppState state, WalletService wallet, Widget child) => MultiProvider(
  providers: [
    ChangeNotifierProvider.value(value: wallet),
    ChangeNotifierProvider.value(value: state),
  ],
  child: MaterialApp(home: child),
);

/// Tall viewport so lazily built ListView children are present; findsNothing checks then mean something.
Future<void> pumpTall(WidgetTester tester, Widget w) async {
  tester.view.physicalSize = const Size(1200, 3000);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.reset);
  await tester.pumpWidget(w);
  await tester.pumpAndSettle();
}

Future<(AppState, WalletService, FakeApi)> boot({String? wallet, FakeApi? api}) async {
  final a = api ?? (FakeApi()..pools = [fakePool(leader: kLeaderChecksum.toLowerCase())]);
  final w = WalletService();
  if (wallet != null) w.setAddress(wallet);
  final s = AppState(api: a, wallet: w);
  await s.bootstrap();
  await s.selectPool('0xPool1');
  return (s, w, a);
}

void main() {
  testWidgets('poolScreen_handlesEmptySeries', (tester) async {
    final (state, wallet, _) = await boot();
    await pumpTall(tester, wrap(state, wallet, const PoolScreen(address: '0xPool1')));

    expect(find.textContaining('No history yet'), findsOneWidget);
    expect(find.textContaining('NaN'), findsNothing);
  });

  testWidgets('poolScreen_joinCardWhenNoShares', (tester) async {
    final (state, wallet, _) = await boot(wallet: kMember);
    await pumpTall(tester, wrap(state, wallet, const PoolScreen(address: '0xPool1')));

    expect(find.byType(JoinCard), findsOneWidget);
    expect(find.text('Redeem'), findsNothing);
  });

  testWidgets('poolScreen_redeemWhenShares', (tester) async {
    final api = FakeApi()
      ..pools = [fakePool(leader: kLeaderChecksum.toLowerCase())]
      ..memberships['0xPool1'] = Membership(
        pool: '0xPool1',
        wallet: kMember,
        shares: '500000000',
        shareBps: 2500,
        valueQuote: '525000000',
        queuedShares: '0',
      );
    final (state, wallet, _) = await boot(wallet: kMember, api: api);
    await pumpTall(tester, wrap(state, wallet, const PoolScreen(address: '0xPool1')));

    expect(find.byType(JoinCard), findsNothing);
    expect(find.text('Redeem'), findsOneWidget);
    expect(find.textContaining('25.00%'), findsOneWidget);
  });

  testWidgets('poolScreen_leaderPanelCaseInsensitive', (tester) async {
    final (state, wallet, _) = await boot(wallet: kLeaderChecksum);
    await pumpTall(tester, wrap(state, wallet, const PoolScreen(address: '0xPool1')));

    expect(find.byType(LeaderPanel), findsOneWidget);
  });

  testWidgets('poolScreen_leaderPanelHiddenForMember', (tester) async {
    final (state, wallet, _) = await boot(wallet: kMember);
    await pumpTall(tester, wrap(state, wallet, const PoolScreen(address: '0xPool1')));

    expect(find.byType(LeaderPanel), findsNothing);
  });

  testWidgets('joinCard_rejectsBadAmount', (tester) async {
    final (state, wallet, api) = await boot(wallet: kMember);
    await pumpTall(tester, wrap(state, wallet, const PoolScreen(address: '0xPool1')));

    await tester.enterText(find.byKey(const Key('join-amount')), '0');
    await tester.tap(find.text('Commit'));
    await tester.pump();
    expect(find.textContaining('positive whole number'), findsOneWidget);
    expect(api.deposits, isEmpty);

    await tester.enterText(find.byKey(const Key('join-amount')), 'abc');
    await tester.tap(find.text('Commit'));
    await tester.pump();
    expect(api.deposits, isEmpty);
  });

  testWidgets('joinCard_requiresTapToSign', (tester) async {
    final (state, wallet, api) = await boot(wallet: kMember);
    await pumpTall(tester, wrap(state, wallet, const PoolScreen(address: '0xPool1')));

    // Nothing prepared or sent on render, even with a prefilled amount.
    expect(api.deposits, isEmpty);
    await tester.enterText(find.byKey(const Key('join-amount')), '250000000');
    await tester.pump();
    expect(api.deposits, isEmpty, reason: 'typing never triggers a transaction');
  });

  testWidgets('poolScreen_loadingAndNotFoundStates', (tester) async {
    final api = FakeApi()..pools = [fakePool()];
    final wallet = WalletService();
    final state = AppState(api: api, wallet: wallet);
    await state.bootstrap();
    api.failOn.add('getPool');
    await pumpTall(tester, wrap(state, wallet, const PoolScreen(address: '0xMissing')));
    expect(find.textContaining('getPool failed'), findsOneWidget);
    expect(find.byType(JoinCard), findsNothing);
  });

  testWidgets('poolScreen_showsPoolErrorBannerWhenRefreshFails', (tester) async {
    final (state, wallet, api) = await boot(wallet: kMember);
    api.failOn.add('getMembership');
    await state.refreshSelectedPool();
    await pumpTall(tester, wrap(state, wallet, const PoolScreen(address: '0xPool1')));
    expect(find.textContaining('getMembership failed'), findsOneWidget);
    expect(find.byType(JoinCard), findsNothing, reason: 'unknown membership must not look like "no shares"');
  });

  testWidgets('poolScreen_pausedRowShown', (tester) async {
    final api = FakeApi()..pools = [fakePool()];
    api.pools = [
      Pool.fromJson({'address': '0xPool1', 'marketId': 'S_USDC', 'leader': '0xL', 'roomRef': 'r', 'paused': true}),
    ];
    final (state, wallet, _) = await boot(api: api);
    await pumpTall(tester, wrap(state, wallet, const PoolScreen(address: '0xPool1')));
    expect(find.textContaining('PAUSED'), findsOneWidget);
  });

  testWidgets('joinCard_commitValidAmountPreparesDepositAndSurfacesWalletError', (tester) async {
    final (state, wallet, api) = await boot(wallet: kMember);
    state.settleDelay = Duration.zero;
    state.confirmDelay = Duration.zero;
    await pumpTall(tester, wrap(state, wallet, const PoolScreen(address: '0xPool1')));

    await tester.enterText(find.byKey(const Key('join-amount')), '250000000');
    await tester.tap(find.text('Commit'));
    await tester.pumpAndSettle();

    // Joining starts with the approval; a read-only wallet cannot sign it, so no deposit is prepared.
    expect(api.approvals.single, {'pool': '0xPool1', 'assets': '250000000'});
    expect(api.deposits, isEmpty);
    // the error is shown and the amount is kept
    expect(find.textContaining('read-only'), findsOneWidget);
    expect(find.text('250000000'), findsOneWidget);
  });

  testWidgets('joinCard_showsApiError', (tester) async {
    final (state, wallet, api) = await boot(wallet: kMember);
    api.failOn.add('preparePoolApproval');
    await pumpTall(tester, wrap(state, wallet, const PoolScreen(address: '0xPool1')));
    await tester.enterText(find.byKey(const Key('join-amount')), '5');
    await tester.tap(find.text('Commit'));
    await tester.pumpAndSettle();
    expect(find.textContaining('preparePoolApproval failed'), findsOneWidget);
  });

  testWidgets('poolScreen_redeemDialogCancelAndConfirm', (tester) async {
    final api = FakeApi()
      ..pools = [fakePool(leader: kLeaderChecksum.toLowerCase())]
      ..memberships['0xPool1'] = Membership(
        pool: '0xPool1',
        wallet: kMember,
        shares: '500000000',
        shareBps: 2500,
        valueQuote: '525000000',
        queuedShares: '0',
      );
    final (state, wallet, _) = await boot(wallet: kMember, api: api);
    state.settleDelay = Duration.zero;
    state.confirmDelay = Duration.zero;
    await pumpTall(tester, wrap(state, wallet, const PoolScreen(address: '0xPool1')));

    await tester.tap(find.text('Redeem'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(api.calls.where((c) => c == 'preparePoolRedeem'), isEmpty);

    await tester.tap(find.text('Redeem'));
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(FilledButton, 'Redeem'));
    await tester.pumpAndSettle();
    expect(api.calls.where((c) => c == 'preparePoolRedeem'), hasLength(1));
  });

  testWidgets('leaderPanel_placeLimitSendsHintAndKind', (tester) async {
    final api = FakeApi()
      ..pools = [fakePool(leader: kLeaderChecksum.toLowerCase())]
      ..bookSnapshot = BookSnapshot(bids: [], asks: [], bestBid: '1990000', bestAsk: '2010000');
    final (state, wallet, _) = await boot(wallet: kLeaderChecksum, api: api);
    state.settleDelay = Duration.zero;
    state.confirmDelay = Duration.zero;
    await pumpTall(tester, wrap(state, wallet, const PoolScreen(address: '0xPool1')));

    expect(
      (tester.widget(find.byKey(const Key('leader-price'))) as TextField).controller!.text,
      '2010000',
      reason: 'buy price prefilled from best ask',
    );
    await tester.enterText(find.byKey(const Key('leader-size')), '1000000000000000000');
    await tester.tap(find.text('Place limit'));
    await tester.pumpAndSettle();

    final req = api.leaderOrders.single;
    expect(req.kind, LeaderOrderKind.limit);
    expect(req.isBid, isTrue);
    expect(req.price, '2010000');
    expect(req.hintPrice, '1990000');
    expect(req.pool, '0xPool1');
  });
}
