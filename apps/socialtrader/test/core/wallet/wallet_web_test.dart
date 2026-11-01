@TestOn('browser')
library;

import 'dart:convert';
import 'dart:js_interop';
import 'dart:js_interop_unsafe';

import 'package:flutter_test/flutter_test.dart';
import 'package:socialtrader/core/wallet/wallet_backend.dart';
import 'package:socialtrader/core/wallet/wallet_web.dart';

const _account = '0x3c44cdddb6a900fa2b585dd299e03d12fa4293bc';

/// Installs an EIP-1193 provider that behaves like MetaMask: `request` takes one
/// plain object `{method, params}` and rejects anything else as "Invalid request".
void _installProvider() {
  globalContext.callMethod(
    'eval'.toJS,
    '''
    window.__calls = [];
    window.ethereum = {
      request(req) {
        window.__calls.push(req);
        if (Array.isArray(req) || typeof req !== 'object' || typeof req.method !== 'string') {
          return Promise.reject(new Error('Invalid request'));
        }
        switch (req.method) {
          case 'eth_requestAccounts': return Promise.resolve(['$_account']);
          case 'eth_chainId': return Promise.resolve('0x7a69');
          case 'personal_sign': return Promise.resolve('0xsig');
          case 'eth_sendTransaction': return Promise.resolve('0xhash');
          case 'wallet_switchEthereumChain': return Promise.resolve(null);
          default: return Promise.reject(new Error('Unsupported method ' + req.method));
        }
      },
    };
    '''
        .toJS,
  );
}

List<Map<String, Object?>> _calls() {
  final json = globalContext.callMethod<JSString>('eval'.toJS, 'JSON.stringify(window.__calls)'.toJS).toDart;
  return (jsonDecode(json) as List).cast<Map<String, Object?>>();
}

void main() {
  setUp(_installProvider);

  test('walletWeb_connectSendsOneRequestObjectLikeMetaMaskExpects', () async {
    final account = await platformConnect();

    expect(account.address, _account);
    expect(account.chainId, 31337);
    final calls = _calls();
    expect(calls.map((c) => c['method']), ['eth_requestAccounts', 'eth_chainId']);
    expect(calls.first.containsKey('params'), isFalse, reason: 'no params key when there are none');
  });

  test('walletWeb_personalSignPassesHexMessageThenAddress', () async {
    final sig = await platformPersonalSign(address: _account, message: 'hello');

    expect(sig, '0xsig');
    final call = _calls().single;
    expect(call['method'], 'personal_sign');
    expect(call['params'], [hexUtf8('hello'), _account]);
  });

  test('walletWeb_sendTransactionPassesTheTxObject', () async {
    final hash = await platformSendTransaction(
      from: _account,
      to: '0x4444444444444444444444444444444444444444',
      data: '0xabcdef',
      value: '0',
      chainId: 31337,
    );

    expect(hash, '0xhash');
    final call = _calls().single;
    expect(call['method'], 'eth_sendTransaction');
    expect(call['params'], [
      {'from': _account, 'to': '0x4444444444444444444444444444444444444444', 'data': '0xabcdef', 'value': '0x0'},
    ]);
  });
}
