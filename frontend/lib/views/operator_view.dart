import 'package:material_ui/material_ui.dart';

import '../core/formatting.dart';
import '../core/jwt.dart';
import '../core/l10n.dart';
import '../core/models.dart';
import '../state/app_controller.dart';
import '../widgets/role_gate.dart';
import '../widgets/ui.dart';
import 'operator/operator_audit_tab.dart';
import 'operator/operator_campaigns_tab.dart';
import 'operator/operator_collateral_tab.dart';
import 'operator/operator_liquidity_tab.dart';
import 'operator/operator_pools_tab.dart';

class OperatorView extends StatefulWidget {
  const OperatorView({
    super.key,
    required this.controller,
    this.initialTab = 0,
  });

  final AppController controller;
  final int initialTab;

  @override
  State<OperatorView> createState() => _OperatorViewState();
}

class _OperatorViewState extends State<OperatorView> {
  late int _tab;
  Key _poolsKey = UniqueKey();
  CampaignInfo? _campaignForQuota;

  @override
  void initState() {
    super.initState();
    _tab = widget.initialTab.clamp(0, 4);
  }

  void _useCampaign(CampaignInfo campaign) {
    setState(() {
      _campaignForQuota = campaign;
      _poolsKey = UniqueKey();
      _tab = 0;
    });
    showMessage(
      context,
      context.s(
        '${campaign.name} seçildi. Havuz seçip katılımcı planını oluşturun.',
        '${campaign.name} selected. Pick a pool and create the member plan.',
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final controller = widget.controller;
    return RoleGate(
      controller: controller,
      requiredRole: Role.operator,
      featureName: context.s('Operatör paneli', 'Operator panel'),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          PageHeader(
            eyebrow: context.s('Günlük operasyon', 'Daily operations'),
            title: context.s('Operatör paneli', 'Operator panel'),
            description: context.s(
              'Havuzları ve katılımcı planlarını yönetin, manuel tahsilatları kaydedin, teslimatları planlayın; likidite, teminat ve temerrüt adımlarını uygulayın.',
              'Manage pools and member plans, record manual collections, plan deliveries, and run liquidity, collateral, and default steps.',
            ),
          ),
          const SizedBox(height: 18),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: <Widget>[
              _TabChip(
                label: context.s('Havuzlar & Planlar', 'Pools & Plans'),
                icon: Icons.account_balance_wallet_outlined,
                selected: _tab == 0,
                onTap: () => setState(() => _tab = 0),
              ),
              _TabChip(
                label: context.s('Kampanyalar (görüntüle)', 'Campaigns (view)'),
                icon: Icons.campaign_outlined,
                selected: _tab == 4,
                onTap: () => setState(() => _tab = 4),
              ),
              _TabChip(
                label: context.s('Likidite & Kapanış', 'Liquidity & Close'),
                icon: Icons.waterfall_chart_rounded,
                selected: _tab == 1,
                onTap: () => setState(() => _tab = 1),
              ),
              _TabChip(
                label: context.s('Teminat & Temerrüt', 'Collateral & Defaults'),
                icon: Icons.home_work_outlined,
                selected: _tab == 2,
                onTap: () => setState(() => _tab = 2),
              ),
              _TabChip(
                label: context.s('Kayıt & Denetim', 'Records & Audit'),
                icon: Icons.receipt_long_outlined,
                selected: _tab == 3,
                onTap: () => setState(() => _tab = 3),
              ),
            ],
          ),
          const SizedBox(height: 16),
          switch (_tab) {
            0 => OperatorPoolsTab(
              key: _poolsKey,
              controller: controller,
              prefillCampaign: _campaignForQuota,
            ),
            4 => OperatorCampaignsTab(
              controller: controller,
              readOnly: true,
              onUseCampaign: _useCampaign,
            ),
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
