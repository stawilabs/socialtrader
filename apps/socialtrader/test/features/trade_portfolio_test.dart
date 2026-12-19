import 'package:material_ui/material_ui.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:provider/provider.dart';
import 'package:socialtrader/core/api/api_client.dart';
import 'package:socialtrader/core/wallet/wallet_service.dart';
import 'package:socialtrader/features/app_state.dart';
import 'package:socialtrader/features/portfolio/portfolio_screen.dart';
import 'package:socialtrader/features/trade/trade_screen.dart';

import '../support/fake_api.dart';

Widget wrap(AppState state, WalletService wallet, Widget child) => MultiProvider(
  providers: [
    ChangeNotifierProvider.value(value: wallet),
    ChangeNotifierProvider.value(value: state),
  ],
  child: MaterialApp(home: Scaffold(body: child)),
);

void main() {
  testWidgets('tradeScreen_noMarkets', (tester) async {
    final api = FakeApi()
      ..agentInfo = AgentInfo(
        chainId: 14601,
        version: 'v',
        network: 'sonic-testnet',
        markets: [],
        canCreatePool: false,
      );
    final wallet = WalletService();
    final state = AppState(api: api, wallet: wallet);
    await state.bootstrap();

    await tester.pumpWidget(wrap(state, wallet, const TradeScreen()));
    await tester.pumpAndSettle();

    expect(find.textContaining('No markets'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('portfolio_faucetHiddenOffAnvil', (tester) async {
    final api = FakeApi();
    final wallet = WalletService()..setAddress('0x1111111111111111111111111111111111111111');
    final state = AppState(api: api, wallet: wallet);
    await state.bootstrap();

    await tester.pumpWidget(wrap(state, wallet, const PortfolioScreen()));
    await tester.pumpAndSettle();
    await tester.drag(find.byType(ListView), const Offset(0, -3000));
    await tester.pumpAndSettle();
    expect(find.textContaining(RegExp('faucet', caseSensitive: false)), findsNothing);

    api.agentInfo = AgentInfo(
      chainId: 31337,
      version: 'v',
      network: 'anvil',
      markets: api.agentInfo.markets,
      canCreatePool: false,
    );
    await state.bootstrap();
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(
      find.textContaining(RegExp('faucet', caseSensitive: false)),
      200,
      scrollable: find.byType(Scrollable).first,
    );
    expect(find.textContaining(RegExp('faucet', caseSensitive: false)), findsOneWidget);
  });

  testWidgets('portfolio_showsPoolPositions', (tester) async {
    const me = '0x1111111111111111111111111111111111111111';
    final api = FakeApi()
      ..pools = [fakePool(address: '0xP1', roomRef: 'alpha-group'), fakePool(address: '0xP2', roomRef: 'beta-group')]
      ..memberships['0xP1'] = Membership(
        pool: '0xP1',
        wallet: me,
        shares: '10',
        shareBps: 100,
        valueQuote: '42000000',
        queuedShares: '0',
      );
    final wallet = WalletService()..setAddress(me);
    final state = AppState(api: api, wallet: wallet);
    await state.bootstrap();

    await tester.pumpWidget(wrap(state, wallet, const PortfolioScreen()));
    await tester.pumpAndSettle();

    expect(find.text('alpha-group'), findsOneWidget);
    expect(find.text('beta-group'), findsNothing, reason: 'only pools where I hold shares');
    expect(find.textContaining('42 USDC'), findsOneWidget, reason: 'value formatted with quote decimals and symbol');
    expect(find.textContaining('1.00%'), findsOneWidget);
    expect(find.text('42000000'), findsNothing);
  });
}
