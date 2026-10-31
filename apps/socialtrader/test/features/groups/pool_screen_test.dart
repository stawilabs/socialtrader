import 'package:flutter/material.dart';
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
    await tester.pumpWidget(wrap(state, wallet, const PoolScreen(address: '0xPool1')));
    await tester.pumpAndSettle();

    expect(find.textContaining('No history yet'), findsOneWidget);
    expect(find.textContaining('NaN'), findsNothing);
  });

  testWidgets('poolScreen_joinCardWhenNoShares', (tester) async {
    final (state, wallet, _) = await boot(wallet: kMember);
    await tester.pumpWidget(wrap(state, wallet, const PoolScreen(address: '0xPool1')));
    await tester.pumpAndSettle();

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
    await tester.pumpWidget(wrap(state, wallet, const PoolScreen(address: '0xPool1')));
    await tester.pumpAndSettle();

    expect(find.byType(JoinCard), findsNothing);
    expect(find.text('Redeem'), findsOneWidget);
    expect(find.textContaining('25.00%'), findsOneWidget);
  });

  testWidgets('poolScreen_leaderPanelCaseInsensitive', (tester) async {
    final (state, wallet, _) = await boot(wallet: kLeaderChecksum);
    await tester.pumpWidget(wrap(state, wallet, const PoolScreen(address: '0xPool1')));
    await tester.pumpAndSettle();

    expect(find.byType(LeaderPanel), findsOneWidget);
  });

  testWidgets('poolScreen_leaderPanelHiddenForMember', (tester) async {
    final (state, wallet, _) = await boot(wallet: kMember);
    await tester.pumpWidget(wrap(state, wallet, const PoolScreen(address: '0xPool1')));
    await tester.pumpAndSettle();

    expect(find.byType(LeaderPanel), findsNothing);
  });

  testWidgets('joinCard_rejectsBadAmount', (tester) async {
    final (state, wallet, api) = await boot(wallet: kMember);
    await tester.pumpWidget(wrap(state, wallet, const PoolScreen(address: '0xPool1')));
    await tester.pumpAndSettle();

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
    await tester.pumpWidget(wrap(state, wallet, const PoolScreen(address: '0xPool1')));
    await tester.pumpAndSettle();

    // Nothing prepared or sent on render, even with a prefilled amount.
    expect(api.deposits, isEmpty);
    await tester.enterText(find.byKey(const Key('join-amount')), '250000000');
    await tester.pump();
    expect(api.deposits, isEmpty, reason: 'typing never triggers a transaction');
  });
}
