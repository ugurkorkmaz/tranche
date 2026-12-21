import 'package:material_ui/material_ui.dart';

import '../core/jwt.dart';
import '../state/app_controller.dart';
import '../widgets/role_gate.dart';
import '../widgets/ui.dart';
import 'operator/operator_audit_tab.dart';
import 'operator/operator_collateral_tab.dart';
import 'operator/operator_liquidity_tab.dart';
import 'operator/operator_pools_tab.dart';

class OperatorView extends StatefulWidget {
  const OperatorView({super.key, required this.controller});

  final AppController controller;

  @override
  State<OperatorView> createState() => _OperatorViewState();
}

class _OperatorViewState extends State<OperatorView> {
  int _tab = 0;

  @override
  Widget build(BuildContext context) {
    final controller = widget.controller;
    return RoleGate(
      controller: controller,
      requiredRole: Role.operator,
      featureName: 'Operator view',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          const PageHeader(
            eyebrow: 'Operations workspace',
            title: 'Operator view',
            description:
                'Run the pool lifecycle, inspect the liquidity waterfall, manage collateral and defaults, and look up ledger and outbox records. '
                'Reason codes, policy versions, and error details are always shown from API responses.',
          ),
          const SizedBox(height: 18),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: <Widget>[
              _TabChip(
                label: 'Pools & quotas',
                icon: Icons.account_balance_wallet_outlined,
                selected: _tab == 0,
                onTap: () => setState(() => _tab = 0),
              ),
              _TabChip(
                label: 'Liquidity',
                icon: Icons.waterfall_chart_rounded,
                selected: _tab == 1,
                onTap: () => setState(() => _tab = 1),
              ),
              _TabChip(
                label: 'Collateral & defaults',
                icon: Icons.home_work_outlined,
                selected: _tab == 2,
                onTap: () => setState(() => _tab = 2),
              ),
              _TabChip(
                label: 'Audit & ledger',
                icon: Icons.receipt_long_outlined,
                selected: _tab == 3,
                onTap: () => setState(() => _tab = 3),
              ),
            ],
          ),
          const SizedBox(height: 16),
          switch (_tab) {
            0 => OperatorPoolsTab(controller: controller),
            1 => OperatorLiquidityTab(controller: controller),
            2 => OperatorCollateralTab(controller: controller),
            _ => OperatorAuditTab(controller: controller),
          },
        ],
      ),
    );
  }
}

class _TabChip extends StatelessWidget {
  const _TabChip({
    required this.label,
    required this.icon,
    required this.selected,
    required this.onTap,
  });

  final String label;
  final IconData icon;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return ChoiceChip(
      selected: selected,
      onSelected: (_) => onTap(),
      avatar: Icon(icon, size: 17),
      label: Text(label),
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
    );
  }
}
