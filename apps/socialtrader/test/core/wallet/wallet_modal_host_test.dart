// The WalletConnect modal (reown_appkit) still draws with Flutter's own
// Material widgets, while the app uses material_ui. Their localizations are
// separate types, so the app has to provide both or opening the modal throws.
// ignore: deprecated_member_use
import 'package:flutter/material.dart' as flutter_material;
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter/widgets.dart';
import 'package:socialtrader/app.dart';

void main() {
  testWidgets('the app can host the WalletConnect sheet and dialog', (tester) async {
    final key = GlobalKey<NavigatorState>();
    await tester.pumpWidget(SocialTraderApp(navigatorKey: key, home: const SizedBox()));

    flutter_material.showModalBottomSheet<void>(
      context: key.currentContext!,
      useRootNavigator: true,
      builder: (_) => const Text('wallet sheet'),
    );
    await tester.pumpAndSettle();
    expect(find.text('wallet sheet'), findsOneWidget);
    key.currentState!.pop();
    await tester.pumpAndSettle();

    flutter_material.showDialog<void>(context: key.currentContext!, builder: (_) => const Text('wallet dialog'));
    await tester.pumpAndSettle();
    expect(find.text('wallet dialog'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });
}
