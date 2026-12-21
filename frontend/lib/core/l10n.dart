import 'package:flutter/foundation.dart';
import 'package:material_ui/material_ui.dart';

import 'jwt.dart';

/// Locale-aware string table. Call sites provide Turkish and English copy
/// inline so new strings stay close to where they are rendered.
class AppStrings {
  const AppStrings(this.locale);

  final Locale locale;

  bool get isTurkish => locale.languageCode == 'tr';

  String t(String turkish, String english) => isTurkish ? turkish : english;

  static const List<Locale> supportedLocales = <Locale>[
    Locale('tr'),
    Locale('en'),
  ];

  static const LocalizationsDelegate<AppStrings> delegate =
      _AppStringsDelegate();

  static List<LocalizationsDelegate<dynamic>> get localizationsDelegates =>
      <LocalizationsDelegate<dynamic>>[
        delegate,
        ...GlobalMaterialLocalizations.delegates,
      ];
}

class _AppStringsDelegate extends LocalizationsDelegate<AppStrings> {
  const _AppStringsDelegate();

  @override
  bool isSupported(Locale locale) =>
      locale.languageCode == 'tr' || locale.languageCode == 'en';

  @override
  Future<AppStrings> load(Locale locale) =>
      SynchronousFuture<AppStrings>(AppStrings(locale));

  @override
  bool shouldReload(_AppStringsDelegate old) => false;
}

extension AppStringsContext on BuildContext {
  AppStrings get l10n =>
      Localizations.of<AppStrings>(this, AppStrings) ??
      const AppStrings(Locale('tr'));

  String s(String turkish, String english) => l10n.t(turkish, english);
}

String languageLabel(String code) => code == 'en' ? 'English' : 'Türkçe';

/// Localized display name for a role.
String roleDisplayName(BuildContext context, Role? role) {
  return switch (role) {
    Role.member => context.s('Katılımcı', 'Member'),
    Role.operator => context.s('Operatör', 'Operator'),
    Role.admin => context.s('Yönetici', 'Admin'),
    null => context.s('Rol yok', 'No role'),
  };
}

/// Localized lower-case role name for sentences.
String roleLowerName(BuildContext context, Role? role) {
  return switch (role) {
    Role.member => context.s('katılımcı', 'member'),
    Role.operator => context.s('operatör', 'operator'),
    Role.admin => context.s('yönetici', 'admin'),
    null => context.s('rol yok', 'no role'),
  };
}
