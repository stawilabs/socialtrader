import 'dart:async';

import 'package:socialtrader/core/wallet/wallet_backend.dart';

/// Scriptable [WalletBackend] for unit and widget tests. Records every call and
/// returns the configured values or throws the configured errors.
class FakeWalletBackend implements WalletBackend {
  FakeWalletBackend({
    this.kind = WalletBackendKind.walletConnect,
    this.canSign = true,
    this.account = const WalletAccount(address: '0x1111111111111111111111111111111111111111', chainId: 14601),
  });

  @override
  final WalletBackendKind kind;
  @override
  final bool canSign;

  WalletAccount account;
  Object? connectError;
  Object? sendError;
  Object? switchError;
  Object? signError;
  String hash = '0xhash';
  String signature = '0xsig';

  final List<String> calls = [];
  final List<Map<String, Object>> sent = [];
  final List<int> switchedTo = [];
  final List<String> signed = [];

  final StreamController<WalletAccount?> _changes = StreamController<WalletAccount?>.broadcast();

  /// Simulates the wallet app changing account/chain (or dropping the session when null).
  void emit(WalletAccount? next) => _changes.add(next);

  @override
  Stream<WalletAccount?> get changes => _changes.stream;

  @override
  Future<WalletAccount> connect() async {
    calls.add('connect');
    if (connectError != null) throw connectError!;
    return account;
  }

  @override
  Future<String> sendTransaction({
    required String from,
    required String to,
    required String data,
    required String value,
    required int chainId,
  }) async {
    calls.add('sendTransaction');
    if (sendError != null) throw sendError!;
    sent.add({'from': from, 'to': to, 'data': data, 'value': value, 'chainId': chainId});
    return hash;
  }

  @override
  Future<String> personalSign({required String address, required String message}) async {
    calls.add('personalSign');
    if (signError != null) throw signError!;
    signed.add('$address:$message');
    return signature;
  }

  @override
  Future<void> switchChain(int chainId) async {
    calls.add('switchChain');
    if (switchError != null) throw switchError!;
    switchedTo.add(chainId);
    account = WalletAccount(address: account.address, chainId: chainId);
  }

  @override
  Future<void> disconnect() async {
    calls.add('disconnect');
  }
}
