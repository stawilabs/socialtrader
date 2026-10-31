import 'package:flutter_test/flutter_test.dart';
import 'package:provider/provider.dart';
import 'package:socialtrader/app.dart';
import 'package:socialtrader/core/api/api_client.dart';
import 'package:socialtrader/core/config.dart';
import 'package:socialtrader/core/wallet/wallet_service.dart';
import 'package:socialtrader/features/app_state.dart';

void main() {
  testWidgets('App shell renders Discover', (tester) async {
    final api = ApiClient(
      baseUrl: 'http://127.0.0.1:9',
    ); // unreachable — offline UI
    final wallet = WalletService();
    final state = AppState(api: api, wallet: wallet);

    await tester.pumpWidget(
      MultiProvider(
        providers: [
          Provider.value(
            value: const AppConfig(
              apiBaseUrl: 'http://127.0.0.1:9',
              appName: 'ST',
            ),
          ),
          Provider.value(value: api),
          ChangeNotifierProvider.value(value: wallet),
          ChangeNotifierProvider.value(value: state),
        ],
        child: const SocialTraderApp(),
      ),
    );
    await tester.pump();
    expect(find.textContaining('SocialTrader'), findsWidgets);
  });
}
