import 'package:material_ui/material_ui.dart';

import '../core/jwt.dart';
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
    final hint = controller.authJwt
        ? 'Bu görünüm için yöneticinizden ${roleLabel(requiredRole)} rolü olan bir token isteyin.'
        : 'Bu görünümü açmak için üst çubuktaki önizleme rolünü ${roleLabel(requiredRole)} yapın.';
    return EmptyState(
      icon: Icons.lock_outline_rounded,
      title: '$featureName ${roleLabel(requiredRole)} rolü ister',
      message:
          'Şu anki rolünüz: ${roleLabel(current)}. $hint API de bu yetkiyi her istekte ayrıca kontrol eder.',
    );
  }
}
