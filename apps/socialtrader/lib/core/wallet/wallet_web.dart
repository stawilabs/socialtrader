import 'dart:js_interop';
import 'dart:js_interop_unsafe';

@JS('ethereum')
external JSAny? get _ethereum;

Future<String> platformConnect() async {
  final eth = _ethereum;
  if (eth == null) {
    throw StateError(
      'No injected wallet. Install MetaMask (or another EIP-1193 wallet).',
    );
  }
  final provider = eth as JSObject;
  final args = [_request('eth_requestAccounts')].toJS;
  final result = await provider
      .callMethod<JSPromise>('request'.toJS, args)
      .toDart;
  final list = (result as JSArray).toDart;
  if (list.isEmpty) throw StateError('No accounts returned');
  return (list.first as JSString).toDart;
}

Future<String> platformSendTransaction({
  required String from,
  required String to,
  required String data,
  required String value,
  required int chainId,
}) async {
  final eth = _ethereum;
  if (eth == null) throw StateError('No injected wallet');
  final provider = eth as JSObject;

  final tx = <String, Object?>{
    'from': from,
    'to': to,
    'data': data,
    'value': '0x0',
  };

  final args = [
    _request('eth_sendTransaction', [tx]),
  ].toJS;
  final result = await provider
      .callMethod<JSPromise>('request'.toJS, args)
      .toDart;
  return (result as JSString).toDart;
}

JSObject _request(String method, [List<Object?>? params]) {
  final o = JSObject();
  o.setProperty('method'.toJS, method.toJS);
  if (params != null) {
    o.setProperty('params'.toJS, params.jsify());
  }
  return o;
}
