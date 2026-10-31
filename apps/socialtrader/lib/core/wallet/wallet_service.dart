import 'package:flutter/foundation.dart';
import 'package:socialtrader/core/api/api_client.dart';
import 'package:socialtrader/core/wallet/wallet_stub.dart'
    if (dart.library.js_interop) 'package:socialtrader/core/wallet/wallet_web.dart';

/// Multi-platform wallet facade.
/// - Web: injected EIP-1193 provider (MetaMask / Rabby)
/// - Mobile / desktop: optional local testing account via address paste for read-only +
///   "send via external" messaging until WalletConnect is wired.
class WalletService extends ChangeNotifier {
  String? address;
  String? lastError;
  bool connecting = false;

  bool get isConnected => address != null && address!.isNotEmpty;

  Future<void> connect() async {
    connecting = true;
    lastError = null;
    notifyListeners();
    try {
      address = await platformConnect();
    } catch (e) {
      lastError = e.toString();
      address = null;
    } finally {
      connecting = false;
      notifyListeners();
    }
  }

  void disconnect() {
    address = null;
    lastError = null;
    notifyListeners();
  }

  /// Set address manually (desktop/mobile testing without WC).
  void setAddress(String addr) {
    if (!addr.startsWith('0x') || addr.length != 42) {
      lastError = 'Invalid address';
      notifyListeners();
      return;
    }
    address = addr;
    lastError = null;
    notifyListeners();
  }

  /// True when this platform can sign (web with an injected provider). Elsewhere the address is read-only.
  bool get canSign => kIsWeb;

  Future<String> sendPrepared(PreparedTx tx) async {
    if (!isConnected) throw StateError('Wallet not connected');
    if (!canSign) {
      throw StateError('This wallet is read-only here. Sign on the web app with an injected wallet.');
    }
    final hash = await platformSendTransaction(
      from: address!,
      to: tx.to,
      data: tx.data,
      value: tx.value,
      chainId: tx.chainId,
    );
    return hash;
  }

  String shortAddress() {
    if (address == null) return '';
    final a = address!;
    return '${a.substring(0, 6)}…${a.substring(a.length - 4)}';
  }

  static String platformLabel() {
    if (kIsWeb) return 'Web';
    switch (defaultTargetPlatform) {
      case TargetPlatform.android:
        return 'Android';
      case TargetPlatform.iOS:
        return 'iOS';
      case TargetPlatform.macOS:
        return 'macOS';
      case TargetPlatform.windows:
        return 'Windows';
      case TargetPlatform.linux:
        return 'Linux';
      default:
        return 'App';
    }
  }
}
