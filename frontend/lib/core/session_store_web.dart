import 'package:web/web.dart' as web;

import 'session_store.dart';

const _tokenKey = 'tranche_access_token';

String? readSessionToken() {
  final value = web.window.localStorage.getItem(_tokenKey);
  final trimmed = value?.trim() ?? '';
  return trimmed.isEmpty ? null : trimmed;
}

void writeSessionToken(String? token) {
  final value = token?.trim() ?? '';
  if (value.isEmpty) {
    web.window.localStorage.removeItem(_tokenKey);
  } else {
    web.window.localStorage.setItem(_tokenKey, value);
  }
}

AuthRedirectResult takeAuthRedirect() {
  final uri = Uri.base;
  String? token;
  String? error;
  if (uri.fragment.isNotEmpty) {
    final params = Uri.splitQueryString(uri.fragment);
    token = params['access_token'];
    error = params['auth_error'];
  }
  if (token == null && error == null && uri.queryParameters.isNotEmpty) {
    token = uri.queryParameters['access_token'];
    error = uri.queryParameters['auth_error'];
  }
  if (token != null || error != null) {
    final remaining = Map<String, String>.from(uri.queryParameters)
      ..remove('access_token')
      ..remove('auth_error');
    final query = remaining.isEmpty
        ? ''
        : '?${Uri(queryParameters: remaining).query}';
    final cleaned = '${uri.path.isEmpty ? '/' : uri.path}$query';
    web.window.history.replaceState(null, '', cleaned);
  }
  final trimmedToken = token?.trim() ?? '';
  final trimmedError = error?.trim() ?? '';
  return AuthRedirectResult(
    token: trimmedToken.isEmpty ? null : trimmedToken,
    error: trimmedError.isEmpty ? null : trimmedError,
  );
}

void openExternalUrl(String url) {
  web.window.location.assign(url);
}

const _languageKey = 'tranche_language';

String? readLanguageCode() {
  final value = web.window.localStorage.getItem(_languageKey)?.trim() ?? '';
  return value == 'tr' || value == 'en' ? value : null;
}

void writeLanguageCode(String code) {
  if (code == 'tr' || code == 'en') {
    web.window.localStorage.setItem(_languageKey, code);
  }
}

String defaultLanguageCode() {
  final browser = web.window.navigator.language.toLowerCase();
  return browser.startsWith('tr') ? 'tr' : 'en';
}
