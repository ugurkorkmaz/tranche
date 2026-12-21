import 'package:material_ui/material_ui.dart';

import '../core/jwt.dart';
import '../core/l10n.dart';
import '../core/money.dart';
import '../state/app_controller.dart';
import '../theme/app_theme.dart';
import '../widgets/role_gate.dart';
import '../widgets/ui.dart';
import 'operator/operator_audit_tab.dart';
import 'operator/operator_campaigns_tab.dart';

class AdminView extends StatefulWidget {
  const AdminView({super.key, required this.controller, this.initialTab = 0});

  final AppController controller;
  final int initialTab;

  @override
  State<AdminView> createState() => _AdminViewState();
}

class _AdminViewState extends State<AdminView> {
  late int _tab;

  @override
  void initState() {
    super.initState();
    _tab = widget.initialTab.clamp(0, 4);
  }

  @override
  Widget build(BuildContext context) {
    final controller = widget.controller;
    return RoleGate(
      controller: controller,
      requiredRole: Role.admin,
      featureName: context.s('Yönetim paneli', 'Admin panel'),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          PageHeader(
            eyebrow: context.s('Şirket yönetimi', 'Company management'),
            title: context.s('Yönetim paneli', 'Admin panel'),
            description: context.s(
              'Şirket özeti, kampanya ve katılım payı fiyatlandırması, kullanıcı yetkileri, denetim kayıtları ve sistem durumu.',
              'Company summary, campaign and participation fee pricing, user roles, audit records, and system status.',
            ),
          ),
          const SizedBox(height: 18),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: <Widget>[
              _TabChip(
                label: context.s('Şirket Özeti', 'Company Summary'),
                icon: Icons.insights_rounded,
                selected: _tab == 0,
                onTap: () => setState(() => _tab = 0),
              ),
              _TabChip(
                label: context.s(
                  'Kampanyalar ve Fiyatlandırma',
                  'Campaigns & Pricing',
                ),
                icon: Icons.campaign_outlined,
                selected: _tab == 1,
                onTap: () => setState(() => _tab = 1),
              ),
              _TabChip(
                label: context.s('Kullanıcılar ve Yetkiler', 'Users & Roles'),
                icon: Icons.manage_accounts_outlined,
                selected: _tab == 2,
                onTap: () => setState(() => _tab = 2),
              ),
              _TabChip(
                label: context.s('Kayıtlar ve Denetim', 'Records & Audit'),
                icon: Icons.receipt_long_outlined,
                selected: _tab == 3,
                onTap: () => setState(() => _tab = 3),
              ),
              _TabChip(
                label: context.s('Sistem Durumu', 'System Status'),
                icon: Icons.monitor_heart_outlined,
                selected: _tab == 4,
                onTap: () => setState(() => _tab = 4),
              ),
            ],
          ),
          const SizedBox(height: 16),
          switch (_tab) {
            0 => _CompanySummaryTab(controller: controller),
            1 => OperatorCampaignsTab(controller: controller),
            2 => _UsersRolesTab(controller: controller),
            3 => OperatorAuditTab(controller: controller),
            _ => _SystemStatusTab(controller: controller),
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

class _CompanySummaryTab extends StatelessWidget {
  const _CompanySummaryTab({required this.controller});

  final AppController controller;

  @override
  Widget build(BuildContext context) {
    final fees = controller.feeSummary;
    final activeCampaigns = controller.campaigns
        .where((item) => item.status == 'CAMPAIGN_STATUS_ACTIVE')
        .length;
    final activePools = controller.pools
        .where((item) => item.status == 'POOL_STATUS_ACTIVE')
        .length;
    final openDefaults = controller.defaults
        .where((item) => item.state != 'DEFAULT_STATE_RESOLVED')
        .length;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        SectionCard(
          title: context.s('Şirket özeti', 'Company summary'),
          subtitle: context.s(
            'Tahsilatlar, katılım payı geliri ve operasyon büyüklüğü tek bakışta.',
            'Collections, participation fee revenue, and operational size at a glance.',
          ),
          trailing: OutlinedButton.icon(
            onPressed: controller.listsBusy ? null : controller.refreshLists,
            icon: controller.listsBusy
                ? const InlineSpinner(size: 14)
                : const Icon(Icons.refresh_rounded, size: 16),
            label: Text(context.s('Yenile', 'Refresh')),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              if (fees.isEmpty)
                Text(
                  context.s(
                    'Henüz katılım payı verisi yok. Plan oluşturulduğunda veya demo havuzu başlatıldığında gelir burada görünür.',
                    'No participation fee data yet. Revenue appears here after a plan or the demo pool is created.',
                  ),
                  style: Theme.of(context).textTheme.bodySmall,
                )
              else
                for (final item in fees) ...<Widget>[
                  Wrap(
                    spacing: 12,
                    runSpacing: 12,
                    children: <Widget>[
                      _StatCard(
                        label: context.s(
                          'Tahsil edilen katılım payı',
                          'Collected participation fee',
                        ),
                        value: formatMoney(item.collectedFee),
                        caption: context.s(
                          'Gelir hesabına işlenen tutar',
                          'Posted to fee revenue',
                        ),
                        icon: Icons.account_balance_wallet_outlined,
                      ),
                      _StatCard(
                        label: context.s(
                          'Beklenen katılım payı',
                          'Expected participation fee',
                        ),
                        value: formatMoney(item.expectedFee),
                        caption: context.s(
                          '${item.quotaCount} plan üzerinden',
                          'Across ${item.quotaCount} plans',
                        ),
                        icon: Icons.receipt_long_outlined,
                      ),
                      _StatCard(
                        label: context.s(
                          'Kalan katılım payı',
                          'Outstanding participation fee',
                        ),
                        value: formatMoney(item.outstandingFee),
                        caption: context.s(
                          'Tahsil edilecek bakiye',
                          'Balance left to collect',
                        ),
                        icon: Icons.hourglass_bottom_rounded,
                      ),
                      _StatCard(
                        label: context.s('Toplam tahsilat', 'Total collected'),
                        value: formatMoney(item.totalCollected),
                        caption: context.s(
                          'Taksit ${formatMoney(item.collectedInstallments)} + katılım payı ${formatMoney(item.collectedFee)}',
                          'Installments ${formatMoney(item.collectedInstallments)} + fee ${formatMoney(item.collectedFee)}',
                        ),
                        icon: Icons.savings_outlined,
                      ),
                    ],
                  ),
                  const SizedBox(height: 16),
                ],
              Wrap(
                spacing: 12,
                runSpacing: 12,
                children: <Widget>[
                  _StatCard(
                    label: context.s('Aktif kampanya', 'Active campaigns'),
                    value: '$activeCampaigns',
                    caption: context.s(
                      'Toplam ${controller.campaigns.length} kampanya',
                      '${controller.campaigns.length} campaigns in total',
                    ),
                    icon: Icons.campaign_outlined,
                  ),
                  _StatCard(
                    label: context.s('Aktif havuz', 'Active pools'),
                    value: '$activePools',
                    caption: context.s(
                      'Toplam ${controller.pools.length} havuz',
                      '${controller.pools.length} pools in total',
                    ),
                    icon: Icons.account_balance_wallet_outlined,
                  ),
                  _StatCard(
                    label: context.s('Katılımcı planı', 'Member plans'),
                    value: '${controller.quotas.length}',
                    caption: context.s(
                      'Tüm havuzlardaki planlar',
                      'Plans across all pools',
                    ),
                    icon: Icons.people_outline_rounded,
                  ),
                  _StatCard(
                    label: context.s('Teslimat', 'Deliveries'),
                    value: '${controller.allocations.length}',
                    caption: context.s(
                      'Planlanan teslimat sayısı',
                      'Planned deliveries',
                    ),
                    icon: Icons.handshake_outlined,
                  ),
                  _StatCard(
                    label: context.s('Açık temerrüt', 'Open defaults'),
                    value: '$openDefaults',
                    caption: context.s(
                      'Takip gerektiren dosyalar',
                      'Files requiring follow-up',
                    ),
                    icon: Icons.report_outlined,
                  ),
                ],
              ),
            ],
          ),
        ),
      ],
    );
  }
}

class _UsersRolesTab extends StatefulWidget {
  const _UsersRolesTab({required this.controller});

  final AppController controller;

  @override
  State<_UsersRolesTab> createState() => _UsersRolesTabState();
}

class _UsersRolesTabState extends State<_UsersRolesTab> {
  @override
  Widget build(BuildContext context) {
    final controller = widget.controller;
    final role = controller.effectiveRole;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        SectionCard(
          title: context.s('Oturum açan kullanıcı', 'Signed-in user'),
          subtitle: context.s(
            'Rolünüz GitHub hesabınıza yönetici tarafından atanır.',
            'Your role is assigned to your GitHub account by an administrator.',
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Row(
                children: <Widget>[
                  CircleAvatar(
                    radius: 22,
                    backgroundColor: AppColors.brandSoft,
                    child: Icon(
                      Icons.person_outline_rounded,
                      color: AppColors.brand,
                    ),
                  ),
                  const SizedBox(width: 12),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: <Widget>[
                        Text(
                          controller.authJwt
                              ? controller.displayName
                              : context.s(
                                  'Yerel demo kullanıcısı',
                                  'Local demo user',
                                ),
                          style: Theme.of(context).textTheme.titleMedium,
                        ),
                        const SizedBox(height: 2),
                        Text(
                          controller.authJwt
                              ? context.s(
                                  '${controller.subject ?? '—'} · ${roleDisplayName(context, role)}',
                                  '${controller.subject ?? '—'} · ${roleDisplayName(context, role)}',
                                )
                              : context.s(
                                  'Yetki kapalı; rolleri üst çubuktaki önizleme menüsünden deneyebilirsiniz.',
                                  'Auth is disabled; explore roles from the preview menu in the top bar.',
                                ),
                          style: Theme.of(context).textTheme.bodySmall,
                        ),
                      ],
                    ),
                  ),
                  StatusChip(
                    label: role?.name.toUpperCase() ?? 'MEMBER',
                    display: roleDisplayName(context, role),
                  ),
                ],
              ),
              if (controller.authDisabled) ...<Widget>[
                const SizedBox(height: 16),
                Wrap(
                  spacing: 8,
                  runSpacing: 8,
                  children: <Widget>[
                    for (final item in Role.values)
                      ChoiceChip(
                        selected: item == role,
                        onSelected: (_) {
                          controller.setPreviewRole(item);
                          setState(() {});
                        },
                        label: Text(roleDisplayName(context, item)),
                      ),
                  ],
                ),
              ],
            ],
          ),
        ),
        const SizedBox(height: 16),
        SectionCard(
          title: context.s('Roller ve yetkiler', 'Roles and permissions'),
          subtitle: context.s(
            'Yetki sırası: katılımcı < operatör < yönetici. Yönetici, operatör işlemlerini de yapabilir.',
            'Role order: member < operator < admin. Admins can also perform operator actions.',
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              _RoleRow(
                icon: Icons.person_outline_rounded,
                title: context.s('Katılımcı', 'Member'),
                detail: context.s(
                  'Kendi planını, taksitlerini, ödemelerini ve teslimat durumunu görür; erken çıkış veya devir talebi oluşturabilir.',
                  'Views their plan, installments, payments, and delivery status; can request early exit or transfer.',
                ),
              ),
              const SizedBox(height: 12),
              _RoleRow(
                icon: Icons.tune_rounded,
                title: context.s('Operatör', 'Operator'),
                detail: context.s(
                  'Günlük operasyonu yürütür: havuzlar, planlar, manuel tahsilat, likidite, teminat ve teslimatlar. Kampanya ve fiyatlandırmayı değiştiremez.',
                  'Runs daily operations: pools, plans, manual collections, liquidity, collateral, and deliveries. Cannot change campaigns or pricing.',
                ),
              ),
              const SizedBox(height: 12),
              _RoleRow(
                icon: Icons.admin_panel_settings_outlined,
                title: context.s('Yönetici', 'Admin'),
                detail: context.s(
                  'Şirket özetini, kampanya ve katılım payı fiyatlandırmasını, kullanıcı yetkilerini, denetim kayıtlarını ve sistem durumunu yönetir.',
                  'Manages the company summary, campaign and participation fee pricing, user roles, audit records, and system status.',
                ),
              ),
            ],
          ),
        ),
        const SizedBox(height: 16),
        SectionCard(
          title: context.s('GitHub rol eşlemesi', 'GitHub role mapping'),
          subtitle: context.s(
            'Rol atamaları sunucu ortam değişkenleriyle yapılır; uygulama içinden değiştirilmez.',
            'Role assignments come from server environment variables and are not edited in the app.',
          ),
          child: InfoGrid(
            entries: <InfoEntry>[
              InfoEntry(
                context.s('Yönetici hesapları', 'Admin accounts'),
                'TRANCHE_GITHUB_ADMIN_LOGINS',
              ),
              InfoEntry(
                context.s('Operatör hesapları', 'Operator accounts'),
                'TRANCHE_GITHUB_OPERATOR_LOGINS',
              ),
              InfoEntry(
                context.s('Varsayılan rol', 'Default role'),
                'TRANCHE_GITHUB_DEFAULT_ROLE',
              ),
              InfoEntry(
                context.s('Oturum süresi', 'Session lifetime'),
                context.s('12 saat', '12 hours'),
              ),
            ],
          ),
        ),
      ],
    );
  }
}

class _RoleRow extends StatelessWidget {
  const _RoleRow({
    required this.icon,
    required this.title,
    required this.detail,
  });

  final IconData icon;
  final String title;
  final String detail;

  @override
  Widget build(BuildContext context) {
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        Container(
          width: 34,
          height: 34,
          decoration: const BoxDecoration(
            color: AppColors.brandSoft,
            shape: BoxShape.circle,
          ),
          child: Icon(icon, size: 18, color: AppColors.brand),
        ),
        const SizedBox(width: 12),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Text(title, style: Theme.of(context).textTheme.titleSmall),
              const SizedBox(height: 2),
              Text(detail, style: Theme.of(context).textTheme.bodySmall),
            ],
          ),
        ),
      ],
    );
  }
}

class _SystemStatusTab extends StatelessWidget {
  const _SystemStatusTab({required this.controller});

  final AppController controller;

  @override
  Widget build(BuildContext context) {
    final config = controller.config;
    final authLabel = config?.authJwt == true
        ? (config?.githubOAuthEnabled == true
              ? context.s('GitHub ile giriş', 'GitHub sign-in')
              : context.s('Erişim anahtarı ile giriş', 'Access token sign-in'))
        : context.s('Yerel demo (yetki kapalı)', 'Local demo (auth off)');
    return SectionCard(
      title: context.s('Sistem durumu', 'System status'),
      subtitle: context.s(
        'Bağlantı, kimlik doğrulama ve demo ayarlarının özeti.',
        'Summary of connection, authentication, and demo settings.',
      ),
      trailing: OutlinedButton.icon(
        onPressed: controller.listsBusy ? null : controller.refreshLists,
        icon: controller.listsBusy
            ? const InlineSpinner(size: 14)
            : const Icon(Icons.refresh_rounded, size: 16),
        label: Text(context.s('Yenile', 'Refresh')),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Wrap(
            spacing: 12,
            runSpacing: 12,
            children: <Widget>[
              _StatCard(
                label: context.s('Sunucu', 'Server'),
                value: context.s('Bağlı', 'Connected'),
                caption: context.s('API yanıt veriyor', 'API is responding'),
                icon: Icons.cloud_done_outlined,
              ),
              _StatCard(
                label: context.s('Kimlik doğrulama', 'Authentication'),
                value: authLabel,
                caption: config?.githubOAuthEnabled == true
                    ? context.s('GitHub OAuth etkin', 'GitHub OAuth enabled')
                    : context.s('GitHub OAuth kapalı', 'GitHub OAuth disabled'),
                icon: Icons.shield_outlined,
              ),
              _StatCard(
                label: context.s('Demo modu', 'Demo mode'),
                value: controller.demoMode
                    ? context.s('Açık', 'On')
                    : context.s('Kapalı', 'Off'),
                caption: context.s(
                  'Demo araçları sunucuda bu ayara bağlıdır',
                  'Demo tooling is gated by this server setting',
                ),
                icon: Icons.science_outlined,
              ),
              _StatCard(
                label: context.s('Dil', 'Language'),
                value: controller.languageCode == 'en' ? 'English' : 'Türkçe',
                caption: context.s(
                  'Dil üst çubuktan değiştirilebilir',
                  'Change language from the top bar',
                ),
                icon: Icons.translate_rounded,
              ),
              _StatCard(
                label: context.s('Kayıtlı havuz', 'Saved pools'),
                value: '${controller.pools.length}',
                caption: context.s(
                  '${controller.quotas.length} katılımcı planı',
                  '${controller.quotas.length} member plans',
                ),
                icon: Icons.account_balance_wallet_outlined,
              ),
              _StatCard(
                label: context.s('Kampanya', 'Campaigns'),
                value: '${controller.campaigns.length}',
                caption: context.s(
                  '${controller.campaigns.where((item) => item.status == 'CAMPAIGN_STATUS_ACTIVE').length} aktif kampanya',
                  '${controller.campaigns.where((item) => item.status == 'CAMPAIGN_STATUS_ACTIVE').length} active campaigns',
                ),
                icon: Icons.campaign_outlined,
              ),
            ],
          ),
          const SizedBox(height: 16),
          InlineBanner(
            icon: Icons.payments_outlined,
            message: context.s(
              'Ödeme kanalı bağlı değil. Tahsilatlar operatör tarafından manuel kaydedilir; muhasebe kayıtları ve katılım payı geliri anında işlenir.',
              'No payment channel is connected. Collections are recorded manually by operators; ledger entries and participation fee revenue post immediately.',
            ),
          ),
        ],
      ),
    );
  }
}

class _StatCard extends StatelessWidget {
  const _StatCard({
    required this.label,
    required this.value,
    required this.caption,
    required this.icon,
  });

  final String label;
  final String value;
  final String caption;
  final IconData icon;

  @override
  Widget build(BuildContext context) {
    return Container(
      width: 250,
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: Colors.white,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: AppColors.border),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            children: <Widget>[
              Icon(icon, size: 17, color: AppColors.brand),
              const SizedBox(width: 6),
              Expanded(
                child: Text(
                  label.toUpperCase(),
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(
                    fontSize: 10.5,
                    fontWeight: FontWeight.w700,
                    letterSpacing: 0.7,
                    color: AppColors.muted,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 8),
          Text(
            value,
            style: Theme.of(context).textTheme.titleLarge
                ?.copyWith(fontSize: 18),
          ),
          const SizedBox(height: 3),
          Text(caption, style: Theme.of(context).textTheme.bodySmall),
        ],
      ),
    );
  }
}
