/// Build-time configuration for the web client.
class AppConfig {
  const AppConfig._();

  /// API base URL. Override with:
  /// `--dart-define=API_BASE_URL=http://localhost:8080`.
  static const String apiBaseUrl = String.fromEnvironment(
    'API_BASE_URL',
    defaultValue: 'http://localhost:8080',
  );
}
