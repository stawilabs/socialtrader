import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:socialtrader/core/config.dart';
import 'package:socialtrader/core/wallet/injected_backend.dart';
import 'package:socialtrader/core/wallet/wallet_backend.dart';
import 'package:socialtrader/core/wallet/walletconnect_backend.dart';

/// Picks the signing path once at startup:
/// web → injected provider; mobile/desktop → WalletConnect when a project id is configured;
/// otherwise read-only.
WalletBackend selectWalletBackend({
  required AppConfig config,
  required BuildContext? Function() contextResolver,
  bool isWeb = kIsWeb,
}) {
  if (isWeb) return const InjectedWalletBackend();
  if (config.walletConnectEnabled) {
    return WalletConnectBackend(projectId: config.walletConnectProjectId, contextResolver: contextResolver);
  }
  return const ReadOnlyWalletBackend();
}
