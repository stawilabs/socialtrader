import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:socialtrader/core/api/api_client.dart';
import 'package:socialtrader/core/wallet/wallet_backend.dart';

/// Multi-platform wallet facade over a [WalletBackend]:
/// - Web: injected EIP-1193 provider (MetaMask / Rabby)
/// - Mobile / desktop: WalletConnect (Reown AppKit) when `WALLETCONNECT_PROJECT_ID` is defined
/// - Otherwise read-only: a pasted address for portfolio views.
class WalletService extends ChangeNotifier {
  WalletService({WalletBackend? backend}) : backend = backend ?? const ReadOnlyWalletBackend() {
    _changes = this.backend.changes.listen(_onBackendChange);
  }

  final WalletBackend backend;
  late final StreamSubscription<WalletAccount?> _changes;

  WalletAccount? _account;
  String? _manualAddress;
  String? lastError;
  bool connecting = false;

  String? get address => _account?.address ?? _manualAddress;
  int? get chainId => _account?.chainId;
  bool get isConnected => address != null && address!.isNotEmpty;
  WalletBackendKind get kind => backend.kind;

  /// True when transactions can be signed from here: the backend can sign and the address
  /// came from a wallet session rather than being pasted.
  bool get canSign => backend.canSign && _manualAddress == null;

  Future<void> connect() async {
    connecting = true;
    lastError = null;
    notifyListeners();
    try {
      _account = await backend.connect();
      _manualAddress = null;
    } catch (e) {
      lastError = _message(e);
      _account = null;
    } finally {
      connecting = false;
      notifyListeners();
    }
  }

  Future<void> disconnect() async {
    _account = null;
    _manualAddress = null;
    lastError = null;
    notifyListeners();
    try {
      await backend.disconnect();
    } catch (e) {
      lastError = _message(e);
      notifyListeners();
    }
  }

  /// Set a view-only address manually (portfolio views without a wallet session).
  void setAddress(String addr) {
    if (!addr.startsWith('0x') || addr.length != 42) {
      lastError = 'Invalid address';
      notifyListeners();
      return;
    }
    _account = null;
    _manualAddress = addr;
    lastError = null;
    notifyListeners();
  }

  Future<String> sendPrepared(PreparedTx tx) async {
    final account = _requireSigner();
    if (account.chainId != tx.chainId) {
      await backend.switchChain(tx.chainId);
      _account = account.withChain(tx.chainId);
      notifyListeners();
    }
    return backend.sendTransaction(
      from: account.address,
      to: tx.to,
      data: tx.data,
      value: tx.value,
      chainId: tx.chainId,
    );
  }

  Future<String> personalSign(String message) async {
    final account = _requireSigner();
    return backend.personalSign(address: account.address, message: message);
  }

  WalletAccount _requireSigner() {
    if (!isConnected) throw StateError('Wallet not connected');
    final account = _account;
    if (!canSign || account == null) throw StateError(ReadOnlyWalletBackend.signMessage);
    return account;
  }

  void _onBackendChange(WalletAccount? next) {
    if (next == null) {
      if (_account == null) return;
      _account = null;
    } else {
      _account = next;
      _manualAddress = null;
    }
    notifyListeners();
  }

  static String _message(Object e) => switch (e) {
    StateError(:final message) => message,
    UnsupportedError(:final message?) => message,
    _ => e.toString(),
  };

  String shortAddress() {
    if (address == null) return '';
    final a = address!;
    return '${a.substring(0, 6)}…${a.substring(a.length - 4)}';
  }

  @override
  void dispose() {
    _changes.cancel();
    super.dispose();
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
