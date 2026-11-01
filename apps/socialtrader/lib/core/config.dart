/// Runtime config. Override with:
/// `flutter run -d chrome --dart-define=API_BASE_URL=http://localhost:8080`
/// `flutter run -d <device> --dart-define=WALLETCONNECT_PROJECT_ID=<reown cloud project id>`
class AppConfig {
  const AppConfig({required this.apiBaseUrl, required this.appName, this.walletConnectProjectId = ''});

  final String apiBaseUrl;
  final String appName;

  /// Reown (WalletConnect) cloud project id. Empty disables WalletConnect signing on mobile/desktop.
  /// Never hard-code one here: it is build-time configuration, not source.
  final String walletConnectProjectId;

  bool get walletConnectEnabled => walletConnectProjectId.isNotEmpty;

  factory AppConfig.fromEnvironment() {
    const api = String.fromEnvironment('API_BASE_URL', defaultValue: 'http://127.0.0.1:8080');
    const wcProjectId = String.fromEnvironment('WALLETCONNECT_PROJECT_ID', defaultValue: '');
    return const AppConfig(apiBaseUrl: api, appName: 'SocialTrader', walletConnectProjectId: wcProjectId);
  }
}
