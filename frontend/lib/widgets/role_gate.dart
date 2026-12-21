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
    final currentLabel = current?.label ?? 'none';
    final hint = controller.authJwt
        ? 'Ask an administrator for a token with the ${requiredRole.label} role.'
        : 'Switch the local preview role in the top bar to ${requiredRole.label} to open this view.';
    return EmptyState(
      icon: Icons.lock_outline_rounded,
      title: '$featureName needs the ${requiredRole.label} role',
      message:
          'The current role is $currentLabel. $hint The API also enforces this permission on every request.',
    );
  }
}
