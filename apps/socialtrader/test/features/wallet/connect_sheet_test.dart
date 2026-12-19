import 'package:material_ui/material_ui.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:provider/provider.dart';
import 'package:socialtrader/core/wallet/wallet_backend.dart';
import 'package:socialtrader/core/wallet/wallet_service.dart';
import 'package:socialtrader/features/app_state.dart';
import 'package:socialtrader/features/wallet/connect_sheet.dart';

import '../../support/fake_api.dart';
import '../../support/fake_wallet_backend.dart';

Future<void> openSheet(WidgetTester tester, WalletService wallet) async {
  final state = AppState(api: FakeApi(), wallet: wallet);
  await tester.pumpWidget(
    MultiProvider(
      providers: [
        ChangeNotifierProvider.value(value: wallet),
        ChangeNotifierProvider.value(value: state),
      ],
      child: MaterialApp(
        home: Scaffold(
          body: Builder(
            builder: (context) => TextButton(onPressed: () => showConnectSheet(context), child: const Text('open')),
          ),
        ),
      ),
    ),
  );
  await tester.tap(find.text('open'));
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('WalletConnect backend offers the WalletConnect button and connects', (tester) async {
    final backend = FakeWalletBackend();
    final wallet = WalletService(backend: backend);
    await openSheet(tester, wallet);

    expect(find.text('Connect with WalletConnect'), findsOneWidget);
    expect(find.textContaining('WALLETCONNECT_PROJECT_ID'), findsNothing);

    await tester.tap(find.text('Connect with WalletConnect'));
    await tester.pumpAndSettle();

    expect(wallet.isConnected, isTrue);
    expect(backend.calls, contains('connect'));
    expect(find.text('Connect with WalletConnect'), findsNothing, reason: 'sheet closes after connecting');
  });

  testWidgets('WalletConnect connection failure is shown and the sheet stays open', (tester) async {
    final backend = FakeWalletBackend()..connectError = StateError('Connection cancelled');
    final wallet = WalletService(backend: backend);
    await openSheet(tester, wallet);

    await tester.tap(find.text('Connect with WalletConnect'));
    await tester.pumpAndSettle();

    expect(wallet.isConnected, isFalse);
    expect(find.textContaining('Connection cancelled'), findsWidgets);
    expect(find.text('Connect with WalletConnect'), findsOneWidget);
  });

  testWidgets('read-only backend explains the missing project id and keeps address paste', (tester) async {
    final wallet = WalletService(backend: const ReadOnlyWalletBackend());
    await openSheet(tester, wallet);

    expect(find.text('Connect with WalletConnect'), findsNothing);
    expect(find.textContaining('WALLETCONNECT_PROJECT_ID'), findsOneWidget);
    expect(find.text('Use address'), findsOneWidget);

    await tester.enterText(find.byType(TextField), '0x1111111111111111111111111111111111111111');
    await tester.tap(find.text('Use address'));
    await tester.pumpAndSettle();

    expect(wallet.isConnected, isTrue);
    expect(wallet.canSign, isFalse);
  });

  testWidgets('connected session shows the address and disconnects', (tester) async {
    final backend = FakeWalletBackend();
    final wallet = WalletService(backend: backend);
    await wallet.connect();
    await openSheet(tester, wallet);

    expect(find.text('0x1111…1111'), findsOneWidget);
    expect(find.text('Connected'), findsOneWidget);

    await tester.tap(find.text('Disconnect'));
    await tester.pumpAndSettle();

    expect(wallet.isConnected, isFalse);
    expect(backend.calls, contains('disconnect'));
  });
}
