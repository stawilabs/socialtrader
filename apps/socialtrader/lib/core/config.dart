/// Runtime config. Override with:
/// `flutter run -d chrome --dart-define=API_BASE_URL=http://localhost:8080`
class AppConfig {
  const AppConfig({required this.apiBaseUrl, required this.appName});

  final String apiBaseUrl;
  final String appName;

  factory AppConfig.fromEnvironment() {
    const api = String.fromEnvironment(
      'API_BASE_URL',
      defaultValue: 'http://127.0.0.1:8080',
    );
    return const AppConfig(
      apiBaseUrl: api,
      appName: 'SocialTrader',
    );
  }
}
