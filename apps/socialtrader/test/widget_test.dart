import 'package:flutter_test/flutter_test.dart';
import 'package:provider/provider.dart';
import 'package:socialtrader/app.dart';
import 'package:socialtrader/core/wallet/wallet_service.dart';
import 'package:socialtrader/features/app_state.dart';

import 'support/fake_api.dart';

void main() {
  testWidgets('App shell renders Groups', (tester) async {
    final wallet = WalletService();
    final state = AppState(api: FakeApi(), wallet: wallet);
    await state.bootstrap();

    await tester.pumpWidget(
      MultiProvider(
        providers: [
          ChangeNotifierProvider.value(value: wallet),
          ChangeNotifierProvider.value(value: state),
        ],
        child: const SocialTraderApp(),
      ),
    );
    await tester.pump();
    expect(find.textContaining('SocialTrader'), findsWidgets);
    expect(find.text('Trading groups'), findsOneWidget);
  });
}
