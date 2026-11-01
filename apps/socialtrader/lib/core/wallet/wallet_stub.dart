import 'package:socialtrader/core/wallet/wallet_backend.dart';

/// Non-web compile target for the injected-provider functions. Never selected at runtime
/// (see `selectWalletBackend`); exists so `wallet_web.dart` can be conditionally imported.
Never _noInjected() => throw UnsupportedError('Injected EIP-1193 providers only exist on web.');

Future<WalletAccount> platformConnect() async => _noInjected();

Future<String> platformSendTransaction({
  required String from,
  required String to,
  required String data,
  required String value,
  required int chainId,
}) async => _noInjected();

Future<String> platformPersonalSign({required String address, required String message}) async => _noInjected();

Future<void> platformSwitchChain(int chainId) async => _noInjected();
