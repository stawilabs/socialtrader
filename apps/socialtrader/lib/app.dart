import 'package:flutter/material.dart';
import 'package:socialtrader/core/theme.dart';
import 'package:socialtrader/features/shell/app_shell.dart';

class SocialTraderApp extends StatelessWidget {
  const SocialTraderApp({super.key, this.navigatorKey});

  /// Lets services that need a host context (the WalletConnect modal) reach the root navigator.
  final GlobalKey<NavigatorState>? navigatorKey;

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      navigatorKey: navigatorKey,
      title: 'SocialTrader',
      debugShowCheckedModeBanner: false,
      theme: STTheme.dark(),
      home: const AppShell(),
    );
  }
}
