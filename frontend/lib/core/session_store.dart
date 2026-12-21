import 'session_store_stub.dart'
    if (dart.library.js_interop) 'session_store_web.dart'
    as implementation;

class AuthRedirectResult {
  const AuthRedirectResult({this.token, this.error});

  final String? token;
  final String? error;
}

String? readSessionToken() => implementation.readSessionToken();

void writeSessionToken(String? token) =>
    implementation.writeSessionToken(token);

AuthRedirectResult takeAuthRedirect() => implementation.takeAuthRedirect();

void openExternalUrl(String url) => implementation.openExternalUrl(url);

String? readLanguageCode() => implementation.readLanguageCode();

void writeLanguageCode(String code) => implementation.writeLanguageCode(code);

String defaultLanguageCode() => implementation.defaultLanguageCode();
