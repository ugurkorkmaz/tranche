import 'package:material_ui/material_ui.dart';

import '../core/jwt.dart';
import '../core/l10n.dart';
import '../state/app_controller.dart';
import 'ui.dart';

/// Shows a clear locked state when the current role cannot use a view.
class RoleGate extends StatelessWidget {
  const RoleGate({
    super.key,
    required this.controller,
    required this.requiredRole,
    required this.featureName,
    required this.child,
  });

  final AppController controller;
  final Role requiredRole;
  final String featureName;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    if (controller.allows(requiredRole)) {
      return child;
    }
    final current = controller.effectiveRole;
    final requiredName = roleLowerName(context, requiredRole);
    final currentName = roleLowerName(context, current);
    final hint = controller.authJwt
        ? context.s(
            'Bu görünüm için yöneticinizden $requiredName rolü olan bir hesapla giriş yapmanızı isteyin.',
            'Ask your administrator for an account with the $requiredName role to open this view.',
          )
        : context.s(
            'Bu görünümü açmak için üst çubuktaki önizleme rolünü $requiredName yapın.',
            'Set the preview role in the top bar to $requiredName to open this view.',
          );
    return EmptyState(
      icon: Icons.lock_outline_rounded,
      title: context.s(
        '$featureName $requiredName rolü ister',
        '$featureName requires the $requiredName role',
      ),
      message: context.s(
        'Şu anki rolünüz: $currentName. $hint Sunucu da bu yetkiyi her istekte ayrıca kontrol eder.',
        'Your current role: $currentName. $hint The server also checks this permission on every request.',
      ),
    );
  }
}
