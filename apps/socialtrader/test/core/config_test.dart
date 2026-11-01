import 'package:flutter_test/flutter_test.dart';
import 'package:socialtrader/core/config.dart';

void main() {
  test('WalletConnect is off unless WALLETCONNECT_PROJECT_ID is defined', () {
    final c = AppConfig.fromEnvironment();
    expect(c.walletConnectProjectId, isEmpty);
    expect(c.walletConnectEnabled, isFalse);
  });

  test('a non-empty project id enables WalletConnect', () {
    const c = AppConfig(apiBaseUrl: 'http://x', appName: 'T', walletConnectProjectId: 'abc');
    expect(c.walletConnectEnabled, isTrue);
  });
}
