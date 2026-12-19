import 'package:material_ui/material_ui.dart';
import 'package:provider/provider.dart';
import 'package:socialtrader/app.dart';
import 'package:socialtrader/core/api/api_client.dart';
import 'package:socialtrader/core/config.dart';
import 'package:socialtrader/core/wallet/wallet_backend_selector.dart';
import 'package:socialtrader/core/wallet/wallet_service.dart';
import 'package:socialtrader/features/app_state.dart';

void main() {
  WidgetsFlutterBinding.ensureInitialized();
  final config = AppConfig.fromEnvironment();
  final SocialTraderApi api = ApiClient(baseUrl: config.apiBaseUrl);
  final navigatorKey = GlobalKey<NavigatorState>();
  final wallet = WalletService(
    backend: selectWalletBackend(config: config, contextResolver: () => navigatorKey.currentContext),
  );

  runApp(
    MultiProvider(
      providers: [
        Provider.value(value: config),
        Provider.value(value: api),
        ChangeNotifierProvider.value(value: wallet),
        ChangeNotifierProvider(
          create: (_) => AppState(api: api, wallet: wallet)..bootstrap(),
        ),
      ],
      child: SocialTraderApp(navigatorKey: navigatorKey),
    ),
  );
}
