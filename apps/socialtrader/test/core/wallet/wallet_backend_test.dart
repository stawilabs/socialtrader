import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:reown_appkit/reown_appkit.dart';
import 'package:socialtrader/core/config.dart';
import 'package:socialtrader/core/wallet/wallet_backend.dart';
import 'package:socialtrader/core/wallet/wallet_backend_selector.dart';
import 'package:socialtrader/core/wallet/walletconnect_backend.dart';

void main() {
  group('hex helpers', () {
    test('hexQuantity encodes decimal wei and passes hex through', () {
      expect(hexQuantity('0'), '0x0');
      expect(hexQuantity('255'), '0xff');
      expect(hexQuantity('1000000000000000000'), '0xde0b6b3a7640000');
      expect(hexQuantity('0xFF'), '0xff');
      expect(hexQuantity(''), '0x0');
    });

    test('hexUtf8 encodes a message for personal_sign', () {
      expect(hexUtf8('hello'), '0x68656c6c6f');
    });
  });

  group('ReadOnlyWalletBackend', () {
    const backend = ReadOnlyWalletBackend();

    test('cannot sign and rejects every operation with a clear message', () async {
      expect(backend.kind, WalletBackendKind.readOnly);
      expect(backend.canSign, isFalse);
      await expectLater(backend.connect(), throwsA(isA<UnsupportedError>()));
      await expectLater(
        backend.sendTransaction(from: '0x1', to: '0x2', data: '0x', value: '0', chainId: 1),
        throwsA(isA<StateError>().having((e) => e.message, 'message', contains('read-only'))),
      );
      await expectLater(backend.personalSign(address: '0x1', message: 'm'), throwsA(isA<StateError>()));
      await expectLater(backend.switchChain(1), throwsA(isA<StateError>()));
      await backend.disconnect();
    });
  });

  group('selectWalletBackend', () {
    const disabled = AppConfig(apiBaseUrl: 'http://x', appName: 'T', walletConnectProjectId: '');
    const enabled = AppConfig(apiBaseUrl: 'http://x', appName: 'T', walletConnectProjectId: 'pid');

    test('web always uses the injected provider', () {
      final b = selectWalletBackend(config: enabled, contextResolver: () => null, isWeb: true);
      expect(b.kind, WalletBackendKind.injected);
      expect(b.canSign, isTrue);
    });

    test('non-web without a project id is read-only', () {
      final b = selectWalletBackend(config: disabled, contextResolver: () => null, isWeb: false);
      expect(b.kind, WalletBackendKind.readOnly);
    });

    test('non-web with a project id uses WalletConnect', () {
      final b = selectWalletBackend(config: enabled, contextResolver: () => null, isWeb: false);
      expect(b, isA<WalletConnectBackend>());
      expect(b.kind, WalletBackendKind.walletConnect);
      expect(b.canSign, isTrue);
    });
  });

  group('WalletConnectBackend', () {
    test('connect fails clearly before the UI can host the modal', () async {
      final b = WalletConnectBackend(projectId: 'pid', contextResolver: () => null);
      await expectLater(b.connect(), throwsA(isA<StateError>()));
    });

    test('operations without a session fail with StateError', () async {
      final b = WalletConnectBackend(projectId: 'pid', contextResolver: () => null);
      await expectLater(
        b.sendTransaction(from: '0x1', to: '0x2', data: '0x', value: '0', chainId: 14601),
        throwsA(isA<StateError>()),
      );
      await expectLater(b.personalSign(address: '0x1', message: 'm'), throwsA(isA<StateError>()));
      await expectLater(b.switchChain(14601), throwsA(isA<StateError>()));
    });

    test('connect fails with a clear error when the relay never answers', () async {
      var attempts = 0;
      final b = WalletConnectBackend(
        projectId: 'pid',
        contextResolver: () => null,
        initTimeout: const Duration(milliseconds: 50),
        createModal: () {
          attempts++;
          return Completer<IReownAppKitModal>().future;
        },
      );
      await expectLater(
        b.connect(),
        throwsA(isA<StateError>().having((e) => e.message, 'message', contains('WALLETCONNECT_PROJECT_ID'))),
      );
      // A later attempt starts a fresh initialisation instead of waiting on the stuck one.
      await expectLater(b.connect(), throwsA(isA<StateError>()));
      expect(attempts, 2);
    });

    test('a modal that finishes initialising after the timeout is disposed, not attached', () async {
      final late = Completer<IReownAppKitModal>();
      final b = WalletConnectBackend(
        projectId: 'pid',
        contextResolver: () => null,
        initTimeout: const Duration(milliseconds: 50),
        createModal: () => late.future,
      );
      await expectLater(b.connect(), throwsA(isA<StateError>()));

      final straggler = _FakeModal();
      late.complete(straggler);
      await Future<void>.delayed(Duration.zero);

      expect(straggler.disposed, isTrue, reason: 'the abandoned attempt must release its relay connection');
      expect(straggler.subscribed, isFalse, reason: 'listeners must not be attached to an abandoned modal');
      // Nothing was attached, so a session-dependent call still reports "not connected".
      await expectLater(b.personalSign(address: '0x1', message: 'm'), throwsA(isA<StateError>()));
    });

    test('knows the Sonic networks and rejects unknown chains', () {
      expect(WalletConnectBackend.networkFor(146), isNotNull);
      expect(WalletConnectBackend.networkFor(14601)?.isTestNetwork, isTrue);
      expect(WalletConnectBackend.networkFor(999999), isNull);
    });
  });
}

/// Records the two calls a backend may make on a modal it decides not to keep.
class _FakeModal implements IReownAppKitModal {
  bool disposed = false;
  bool subscribed = false;

  @override
  Future<void> dispose() async => disposed = true;

  @override
  Event<ModalDisconnect> get onModalDisconnect {
    subscribed = true;
    return Event<ModalDisconnect>();
  }

  @override
  dynamic noSuchMethod(Invocation invocation) {
    subscribed = true;
    return super.noSuchMethod(invocation);
  }
}
