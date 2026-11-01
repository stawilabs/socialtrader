import 'dart:convert';

/// A connected account: checksummed/hex address plus the chain the session is currently on.
class WalletAccount {
  const WalletAccount({required this.address, required this.chainId});

  final String address;
  final int chainId;

  WalletAccount withChain(int chainId) => WalletAccount(address: address, chainId: chainId);

  @override
  bool operator ==(Object other) =>
      other is WalletAccount && other.address.toLowerCase() == address.toLowerCase() && other.chainId == chainId;

  @override
  int get hashCode => Object.hash(address.toLowerCase(), chainId);

  @override
  String toString() => 'WalletAccount($address@$chainId)';
}

enum WalletBackendKind { injected, walletConnect, readOnly }

/// How the terminal talks to a wallet. One implementation per platform capability:
/// injected EIP-1193 provider (web), WalletConnect via Reown AppKit (mobile/desktop),
/// or read-only when neither is available.
abstract interface class WalletBackend {
  WalletBackendKind get kind;

  /// True when this backend can produce signatures. Read-only backends never can.
  bool get canSign;

  /// Session changes originating from the wallet: a new account/chain, or `null` when the session dropped.
  Stream<WalletAccount?> get changes;

  Future<WalletAccount> connect();

  Future<String> sendTransaction({
    required String from,
    required String to,
    required String data,
    required String value,
    required int chainId,
  });

  Future<String> personalSign({required String address, required String message});

  /// Ask the wallet to move the session to [chainId]. Completes once the wallet confirms.
  Future<void> switchChain(int chainId);

  Future<void> disconnect();
}

/// Fallback when no signing path exists: addresses can be pasted for portfolio views only.
class ReadOnlyWalletBackend implements WalletBackend {
  const ReadOnlyWalletBackend();

  static const connectMessage =
      'No signing wallet on this platform. Paste a wallet address for portfolio views, '
      'build with --dart-define=WALLETCONNECT_PROJECT_ID=<id> to sign with WalletConnect, '
      'or use Flutter web with MetaMask.';

  static const signMessage = 'This wallet is read-only here. Sign on the web app with an injected wallet.';

  @override
  WalletBackendKind get kind => WalletBackendKind.readOnly;

  @override
  bool get canSign => false;

  @override
  Stream<WalletAccount?> get changes => const Stream.empty();

  @override
  Future<WalletAccount> connect() async => throw UnsupportedError(connectMessage);

  @override
  Future<String> sendTransaction({
    required String from,
    required String to,
    required String data,
    required String value,
    required int chainId,
  }) async => throw StateError(signMessage);

  @override
  Future<String> personalSign({required String address, required String message}) async =>
      throw StateError(signMessage);

  @override
  Future<void> switchChain(int chainId) async => throw StateError(signMessage);

  @override
  Future<void> disconnect() async {}
}

/// JSON-RPC quantity encoding: decimal wei (as the API returns it) or an existing hex string → `0x…`.
String hexQuantity(String value) {
  final v = value.trim();
  if (v.isEmpty) return '0x0';
  if (v.startsWith('0x') || v.startsWith('0X')) {
    final digits = v.substring(2);
    return digits.isEmpty ? '0x0' : '0x${BigInt.parse(digits, radix: 16).toRadixString(16)}';
  }
  return '0x${BigInt.parse(v).toRadixString(16)}';
}

/// `personal_sign` takes the UTF-8 message as hex data.
String hexUtf8(String message) {
  final bytes = utf8.encode(message);
  final sb = StringBuffer('0x');
  for (final b in bytes) {
    sb.write(b.toRadixString(16).padLeft(2, '0'));
  }
  return sb.toString();
}
