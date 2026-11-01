import 'dart:js_interop';
import 'dart:js_interop_unsafe';

import 'package:socialtrader/core/wallet/wallet_backend.dart';

@JS('ethereum')
external JSAny? get _ethereum;

JSObject _provider() {
  final eth = _ethereum;
  if (eth == null) {
    throw StateError('No injected wallet. Install MetaMask (or another EIP-1193 wallet).');
  }
  return eth as JSObject;
}

Future<JSAny?> _rpc(String method, [List<Object?>? params]) async {
  // EIP-1193: request takes one plain object {method, params}. callMethod takes the
  // call's arguments positionally, so the request object is passed as-is (wrapping it
  // in a list hands the provider an array, which MetaMask rejects as "Invalid request").
  return _provider().callMethod<JSPromise>('request'.toJS, _request(method, params)).toDart;
}

Future<WalletAccount> platformConnect() async {
  final result = await _rpc('eth_requestAccounts');
  final list = (result as JSArray).toDart;
  if (list.isEmpty) throw StateError('No accounts returned');
  final address = (list.first as JSString).toDart;
  final chainHex = ((await _rpc('eth_chainId')) as JSString).toDart;
  return WalletAccount(address: address, chainId: int.parse(chainHex.replaceFirst('0x', ''), radix: 16));
}

Future<String> platformSendTransaction({
  required String from,
  required String to,
  required String data,
  required String value,
  required int chainId,
}) async {
  final tx = <String, Object?>{'from': from, 'to': to, 'data': data, 'value': hexQuantity(value)};
  final result = await _rpc('eth_sendTransaction', [tx]);
  return (result as JSString).toDart;
}

Future<String> platformPersonalSign({required String address, required String message}) async {
  final result = await _rpc('personal_sign', [hexUtf8(message), address]);
  return (result as JSString).toDart;
}

Future<void> platformSwitchChain(int chainId) async {
  await _rpc('wallet_switchEthereumChain', [
    {'chainId': '0x${chainId.toRadixString(16)}'},
  ]);
}

JSObject _request(String method, [List<Object?>? params]) {
  final o = JSObject();
  o.setProperty('method'.toJS, method.toJS);
  if (params != null) {
    o.setProperty('params'.toJS, params.jsify());
  }
  return o;
}
