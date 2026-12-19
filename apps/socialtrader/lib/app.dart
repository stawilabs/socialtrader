// The WalletConnect modal (reown_appkit) still uses Flutter's own Material
// widgets, which look up their own localizations type.
// ignore: deprecated_member_use
import 'package:flutter/material.dart' as flutter_material show DefaultMaterialLocalizations;
import 'package:material_ui/material_ui.dart';
import 'package:socialtrader/core/theme.dart';
import 'package:socialtrader/features/shell/app_shell.dart';

class SocialTraderApp extends StatelessWidget {
  const SocialTraderApp({super.key, this.navigatorKey, this.home = const AppShell()});

  /// Lets services that need a host context (the WalletConnect modal) reach the root navigator.
  final GlobalKey<NavigatorState>? navigatorKey;

  /// The first screen; tests replace it to check the app frame on its own.
  final Widget home;

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      navigatorKey: navigatorKey,
      title: 'SocialTrader',
      debugShowCheckedModeBanner: false,
      theme: STTheme.dark(),
      localizationsDelegates: const [flutter_material.DefaultMaterialLocalizations.delegate],
      home: home,
    );
  }
}
