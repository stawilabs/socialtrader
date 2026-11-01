import 'package:flutter_test/flutter_test.dart';
import 'package:socialtrader/core/api/api_client.dart';
import 'package:socialtrader/core/wallet/wallet_backend.dart';
import 'package:socialtrader/core/wallet/wallet_service.dart';

import '../../support/fake_wallet_backend.dart';

PreparedTx tx({int chainId = 14601, String value = '0'}) =>
    PreparedTx(to: '0xto', data: '0xdead', value: value, chainId: chainId, description: 'test tx');

void main() {
  group('WalletService with a signing backend', () {
    test('connect stores the account and chain and can sign', () async {
      final backend = FakeWalletBackend();
      final service = WalletService(backend: backend);
      var notified = 0;
      service.addListener(() => notified++);

      expect(service.isConnected, isFalse);
      expect(service.canSign, isTrue, reason: 'capability reflects the backend before any session');

      await service.connect();

      expect(service.isConnected, isTrue);
      expect(service.address, '0x1111111111111111111111111111111111111111');
      expect(service.chainId, 14601);
      expect(service.lastError, isNull);
      expect(service.connecting, isFalse);
      expect(service.kind, WalletBackendKind.walletConnect);
      expect(backend.calls, ['connect']);
      expect(notified, greaterThanOrEqualTo(2), reason: 'start and end of connect notify');
    });

    test('connect failure surfaces the error and leaves the wallet disconnected', () async {
      final backend = FakeWalletBackend()..connectError = StateError('user rejected');
      final service = WalletService(backend: backend);

      await service.connect();

      expect(service.isConnected, isFalse);
      expect(service.address, isNull);
      expect(service.lastError, contains('user rejected'));
      expect(service.connecting, isFalse);
    });

    test('disconnect clears the session and tells the backend', () async {
      final backend = FakeWalletBackend();
      final service = WalletService(backend: backend);
      await service.connect();

      await service.disconnect();

      expect(service.isConnected, isFalse);
      expect(service.address, isNull);
      expect(service.chainId, isNull);
      expect(backend.calls, ['connect', 'disconnect']);
    });

    test('sendPrepared on the session chain forwards the prepared tx and returns the hash', () async {
      final backend = FakeWalletBackend()..hash = '0xabc';
      final service = WalletService(backend: backend);
      await service.connect();

      final hash = await service.sendPrepared(tx(value: '5'));

      expect(hash, '0xabc');
      expect(backend.switchedTo, isEmpty);
      expect(backend.sent, [
        {
          'from': '0x1111111111111111111111111111111111111111',
          'to': '0xto',
          'data': '0xdead',
          'value': '5',
          'chainId': 14601,
        },
      ]);
    });

    test('sendPrepared requests a chain switch first when the tx targets another chain', () async {
      final backend = FakeWalletBackend(
        account: const WalletAccount(address: '0xabc0000000000000000000000000000000000000', chainId: 1),
      );
      final service = WalletService(backend: backend);
      await service.connect();
      expect(service.chainId, 1);

      await service.sendPrepared(tx(chainId: 14601));

      expect(backend.calls, ['connect', 'switchChain', 'sendTransaction']);
      expect(backend.switchedTo, [14601]);
      expect(service.chainId, 14601, reason: 'session chain follows the switch');
      expect(backend.sent.single['chainId'], 14601);
    });

    test('sendPrepared does not send when the chain switch is refused', () async {
      final backend = FakeWalletBackend(
        account: const WalletAccount(address: '0xabc0000000000000000000000000000000000000', chainId: 1),
      )..switchError = StateError('switch rejected');
      final service = WalletService(backend: backend);
      await service.connect();

      await expectLater(service.sendPrepared(tx(chainId: 14601)), throwsA(isA<StateError>()));

      expect(backend.sent, isEmpty);
      expect(service.chainId, 1);
    });

    test('sendPrepared requires a connected wallet', () async {
      final service = WalletService(backend: FakeWalletBackend());

      await expectLater(service.sendPrepared(tx()), throwsA(isA<StateError>()));
    });

    test('personalSign forwards the message for the connected address', () async {
      final backend = FakeWalletBackend()..signature = '0xsigned';
      final service = WalletService(backend: backend);
      await service.connect();

      final sig = await service.personalSign('hello');

      expect(sig, '0xsigned');
      expect(backend.signed, ['0x1111111111111111111111111111111111111111:hello']);
    });

    test('personalSign requires a connected wallet', () async {
      final service = WalletService(backend: FakeWalletBackend());

      await expectLater(service.personalSign('hello'), throwsA(isA<StateError>()));
    });

    test('backend session changes update the service', () async {
      final backend = FakeWalletBackend();
      final service = WalletService(backend: backend);
      await service.connect();

      backend.emit(const WalletAccount(address: '0x1111111111111111111111111111111111111111', chainId: 146));
      await Future<void>.delayed(Duration.zero);
      expect(service.chainId, 146);

      backend.emit(null);
      await Future<void>.delayed(Duration.zero);
      expect(service.isConnected, isFalse);
      expect(service.address, isNull);
    });

    test('a pasted address is view-only even on a signing backend', () async {
      final backend = FakeWalletBackend();
      final service = WalletService(backend: backend);

      service.setAddress('0x2222222222222222222222222222222222222222');

      expect(service.isConnected, isTrue);
      expect(service.canSign, isFalse);
      await expectLater(service.sendPrepared(tx()), throwsA(isA<StateError>()));
      expect(backend.sent, isEmpty);
    });
  });

  group('WalletService with the read-only backend', () {
    test('is the default and cannot sign', () {
      final service = WalletService();
      expect(service.kind, WalletBackendKind.readOnly);
      expect(service.canSign, isFalse);
    });

    test('connect explains how to get a signing wallet', () async {
      final service = WalletService(backend: const ReadOnlyWalletBackend());
      await service.connect();
      expect(service.isConnected, isFalse);
      expect(service.lastError, contains('WALLETCONNECT_PROJECT_ID'));
    });

    test('setAddress validates and sendPrepared keeps the read-only message', () async {
      final service = WalletService(backend: const ReadOnlyWalletBackend());

      service.setAddress('nope');
      expect(service.isConnected, isFalse);
      expect(service.lastError, 'Invalid address');

      service.setAddress('0x1111111111111111111111111111111111111111');
      expect(service.isConnected, isTrue);
      expect(service.lastError, isNull);
      expect(service.shortAddress(), '0x1111…1111');

      await expectLater(
        service.sendPrepared(tx()),
        throwsA(isA<StateError>().having((e) => e.message, 'message', contains('read-only'))),
      );
    });
  });
}
