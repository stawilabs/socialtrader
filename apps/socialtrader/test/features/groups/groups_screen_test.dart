import 'package:material_ui/material_ui.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:provider/provider.dart';
import 'package:socialtrader/core/wallet/wallet_service.dart';
import 'package:socialtrader/features/app_state.dart';
import 'package:socialtrader/features/groups/groups_screen.dart';
import 'package:socialtrader/widgets/pool_card.dart';

import '../../support/fake_api.dart';

Widget wrap(AppState state, WalletService wallet, Widget child) => MultiProvider(
  providers: [
    ChangeNotifierProvider.value(value: wallet),
    ChangeNotifierProvider.value(value: state),
  ],
  child: MaterialApp(home: Scaffold(body: child)),
);

void main() {
  testWidgets('groupsScreen_showsPoolsWithTierBadges', (tester) async {
    final api = FakeApi()
      ..pools = [
        fakePool(address: '0xA', roomRef: 'alpha-group', tier: 'finalized'),
        fakePool(address: '0xB', roomRef: 'beta-group', tier: 'indexed'),
      ]
      ..performance['0xA'] = PoolPerformanceFixture.up()
      ..performance['0xB'] = PoolPerformanceFixture.down();
    final wallet = WalletService();
    final state = AppState(api: api, wallet: wallet);
    await state.bootstrap();

    await tester.pumpWidget(wrap(state, wallet, const GroupsScreen()));
    await tester.pumpAndSettle();

    expect(find.text('alpha-group'), findsOneWidget);
    expect(find.text('beta-group'), findsOneWidget);
    expect(find.byType(PoolCard), findsNWidgets(2));
    expect(find.text('+10.00%'), findsOneWidget);
    expect(find.text('-5.00%'), findsOneWidget);
    // exactly one green verified badge: the finalized pool
    expect(
      find.byWidgetPredicate((w) => w is Icon && w.icon == Icons.verified && w.color == Colors.green),
      findsOneWidget,
    );
    expect(find.textContaining('4 members'), findsNWidgets(2));
  });

  testWidgets('groupsScreen_emptyState', (tester) async {
    final api = FakeApi();
    final wallet = WalletService();
    final state = AppState(api: api, wallet: wallet);
    await state.bootstrap();

    await tester.pumpWidget(wrap(state, wallet, const GroupsScreen()));
    await tester.pumpAndSettle();

    expect(find.textContaining('No trading groups yet'), findsOneWidget);
    expect(find.byType(PoolCard), findsNothing);
  });

  testWidgets('groupsScreen_errorState', (tester) async {
    final api = FakeApi()..failWith = Exception('indexer offline');
    final wallet = WalletService();
    final state = AppState(api: api, wallet: wallet);
    await state.bootstrap();

    await tester.pumpWidget(wrap(state, wallet, const GroupsScreen()));
    await tester.pumpAndSettle();

    expect(find.textContaining('indexer offline'), findsWidgets);
    expect(find.text('Retry'), findsWidgets);
  });
}
