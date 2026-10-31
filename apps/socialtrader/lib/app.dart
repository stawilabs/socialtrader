import 'package:flutter/material.dart';
import 'package:socialtrader/core/theme.dart';
import 'package:socialtrader/features/shell/app_shell.dart';

class SocialTraderApp extends StatelessWidget {
  const SocialTraderApp({super.key});

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'SocialTrader',
      debugShowCheckedModeBanner: false,
      theme: STTheme.dark(),
      home: const AppShell(),
    );
  }
}
