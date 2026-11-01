import 'package:socialtrader/core/wallet/wallet_backend.dart';
import 'package:socialtrader/core/wallet/wallet_stub.dart'
    if (dart.library.js_interop) 'package:socialtrader/core/wallet/wallet_web.dart'
    as platform;

/// Web: the page's injected EIP-1193 provider (MetaMask, Rabby, …).
class InjectedWalletBackend implements WalletBackend {
  const InjectedWalletBackend();

  @override
  WalletBackendKind get kind => WalletBackendKind.injected;

  @override
  bool get canSign => true;

  @override
  Stream<WalletAccount?> get changes => const Stream.empty();

  @override
  Future<WalletAccount> connect() => platform.platformConnect();

  @override
  Future<String> sendTransaction({
    required String from,
    required String to,
    required String data,
    required String value,
    required int chainId,
  }) => platform.platformSendTransaction(from: from, to: to, data: data, value: value, chainId: chainId);

  @override
  Future<String> personalSign({required String address, required String message}) =>
      platform.platformPersonalSign(address: address, message: message);

  @override
  Future<void> switchChain(int chainId) => platform.platformSwitchChain(chainId);

  @override
  Future<void> disconnect() async {}
}
