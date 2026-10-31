import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:provider/provider.dart';
import 'package:socialtrader/app.dart';
import 'package:socialtrader/core/wallet/wallet_service.dart';
import 'package:socialtrader/features/app_state.dart';

import '../support/fake_api.dart';

Widget harness(AppState state, WalletService wallet) => MultiProvider(
  providers: [
    ChangeNotifierProvider.value(value: wallet),
    ChangeNotifierProvider.value(value: state),
  ],
  child: const SocialTraderApp(),
);

void main() {
  testWidgets('shell_showsChainIdNoVerifiedIcon', (tester) async {
    final api = FakeApi();
    final wallet = WalletService();
    final state = AppState(api: api, wallet: wallet);
    await state.bootstrap();

    await tester.pumpWidget(harness(state, wallet));
    await tester.pump();

    expect(find.textContaining('chain 14601'), findsOneWidget);
    expect(find.byIcon(Icons.verified), findsNothing, reason: 'no unconditional verified badge');
    expect(find.text('Groups'), findsWidgets);
    expect(find.text('Feed'), findsNothing);
  });

  testWidgets('shell_showsErrorBannerWithRetry', (tester) async {
    final api = FakeApi()..failWith = Exception('rpc down');
    final wallet = WalletService();
    final state = AppState(api: api, wallet: wallet);
    await state.bootstrap();

    await tester.pumpWidget(harness(state, wallet));
    await tester.pump();

    expect(find.descendant(of: find.byType(MaterialBanner), matching: find.textContaining('rpc down')), findsOneWidget);
    expect(find.descendant(of: find.byType(MaterialBanner), matching: find.text('Retry')), findsOneWidget);
  });
}
