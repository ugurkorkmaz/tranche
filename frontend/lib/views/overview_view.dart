import 'package:material_ui/material_ui.dart';

import '../core/formatting.dart';
import '../core/jwt.dart';
import '../core/l10n.dart';
import '../core/models.dart';
import '../core/money.dart';
import '../state/app_controller.dart';
import '../theme/app_theme.dart';
import '../widgets/ui.dart';
import 'app_section.dart';

typedef OverviewNavigate = void Function(
  AppSection section, {
  int? operatorTab,
});

class OverviewView extends StatefulWidget {
  const OverviewView({
    super.key,
    required this.controller,
    required this.onNavigate,
  });

  final AppController controller;
  final OverviewNavigate onNavigate;

  @override
  State<OverviewView> createState() => _OverviewViewState();
}

class _OverviewViewState extends State<OverviewView> {
  Object? _error;

  Future<void> _runDemo() async {
    setState(() => _error = null);
    try {
      await widget.controller.createDemoWorkspace();
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() => _error = error);
    }
  }

  Future<void> _switchToOperatorAndRun() async {
    widget.controller.setPreviewRole(Role.operator);
    await _runDemo();
  }

  void _openQuota(String quotaId) {
    widget.controller.selectQuota(quotaId);
    widget.onNavigate(AppSection.member);
  }

  @override
  Widget build(BuildContext context) {
    final controller = widget.controller;
    final summary = controller.demoSummary;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        PageHeader(
          eyebrow: context.s('Tranche', 'Tranche'),
          title: context.s(
            'Taksitle birikim, sırayla teslimat',
            'Save together, receive in turn',
          ),
          description: context.s(
            'Katılımcılar her ay taksit öder; teslimat sırası kura veya sıra ile belirlenir. Tranche taksitleri, teslimatları, katılım payı gelirini ve tüm kayıtları tek yerde tutar.',
            'Members pay a monthly installment and delivery order is set by lottery or sequence. Tranche keeps installments, deliveries, participation fee revenue, and every record in one place.',
          ),
        ),
        const SizedBox(height: 14),
        InlineBanner(
          icon: Icons.info_outline_rounded,
          message: context.s(
            'Ödeme kanalı bağlı değil — tahsilatlar bu demoda manuel olarak kaydedilir.',
            'No payment channel is connected — collections are recorded manually in this demo.',
          ),
        ),
        const SizedBox(height: 18),
        if (_error != null) ...<Widget>[
          ApiErrorPanel(error: _error!, onRetry: _runDemo),
          const SizedBox(height: 16),
        ],
        if (summary == null)
          _buildIntro(context, controller)
        else
          _buildDemoStory(context, controller, summary),
        const SizedBox(height: 16),
        _buildFeeRevenueSection(context, controller),
        const SizedBox(height: 16),
        _buildWorkspaceSection(context, controller),
      ],
    );
  }

  Widget _buildFeeRevenueSection(
    BuildContext context,
    AppController controller,
  ) {
    final items = controller.feeSummary;
    return SectionCard(
      title: context.s('Katılım payı geliri', 'Participation fee revenue'),
      subtitle: context.s(
        'Kayıtlı planlardan beklenen, tahsil edilen ve kalan katılım payı.',
        'Participation fee expected, collected, and outstanding across saved plans.',
      ),
      trailing: OutlinedButton.icon(
        onPressed: controller.listsBusy ? null : controller.refreshLists,
        icon: controller.listsBusy
            ? const InlineSpinner(size: 14)
            : const Icon(Icons.refresh_rounded, size: 16),
        label: Text(context.s('Yenile', 'Refresh')),
      ),
      child: items.isEmpty
          ? Text(
              context.s(
                'Henüz katılım payı verisi yok. Plan oluşturduğunuzda veya demo havuzunu başlattığınızda burada görünür.',
                'No participation fee data yet. Create a plan or start the demo pool to see it here.',
              ),
              style: Theme.of(context).textTheme.bodySmall,
            )
          : Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                for (var i = 0; i < items.length; i++) ...<Widget>[
                  Wrap(
                    spacing: 12,
                    runSpacing: 12,
                    children: <Widget>[
                      _MetricCard(
                        label: context.s(
                          'Beklenen katılım payı',
                          'Expected participation fee',
                        ),
                        value: formatMoney(items[i].expectedFee),
                        caption: context.s(
                          '${items[i].quotaCount} plan üzerinden',
                          'Across ${items[i].quotaCount} plans',
                        ),
                        icon: Icons.receipt_long_outlined,
                      ),
                      _MetricCard(
                        label: context.s(
                          'Tahsil edilen katılım payı',
                          'Collected participation fee',
                        ),
                        value: formatMoney(items[i].collectedFee),
                        caption: context.s(
                          'Gelir hesabına işlenen tutar',
                          'Amount posted to revenue',
                        ),
                        icon: Icons.account_balance_wallet_outlined,
                      ),
                      _MetricCard(
                        label: context.s(
                          'Kalan katılım payı',
                          'Outstanding participation fee',
                        ),
                        value: formatMoney(items[i].outstandingFee),
                        caption: context.s(
                          'Tahsil edilecek bakiye',
                          'Balance left to collect',
                        ),
                        icon: Icons.hourglass_bottom_rounded,
                      ),
                      _MetricCard(
                        label: context.s('Toplam tahsilat', 'Total collected'),
                        value: formatMoney(items[i].totalCollected),
                        caption: context.s(
                          'Taksit ${formatMoney(items[i].collectedInstallments)} + katılım payı ${formatMoney(items[i].collectedFee)}',
                          'Installments ${formatMoney(items[i].collectedInstallments)} + fee ${formatMoney(items[i].collectedFee)}',
                        ),
                        icon: Icons.savings_outlined,
                      ),
                    ],
                  ),
                  if (i != items.length - 1) const SizedBox(height: 12),
                ],
              ],
            ),
    );
  }

  String _poolLabel(AppController controller, String id) {
    for (final pool in controller.pools) {
      if (pool.id == id) return '${pool.code} · ${pool.name}';
    }
    return '—';
  }

  String _quotaLabel(AppController controller, String id) {
    for (final quota in controller.quotas) {
      if (quota.id == id) {
        return '${quota.quotaNo} · ${controller.participantLabel(quota.participantId)}';
      }
    }
    return '—';
  }

  String _bpsPercent(BuildContext context, int bps) {
    final whole = bps ~/ 100;
    final fraction = bps % 100;
    final separator = context.l10n.isTurkish ? ',' : '.';
    String value;
    if (fraction == 0) {
      value = '$whole';
    } else if (fraction % 10 == 0) {
      value = '$whole$separator${fraction ~/ 10}';
    } else {
      value = '$whole$separator${fraction.toString().padLeft(2, '0')}';
    }
    return context.l10n.isTurkish ? '%$value' : '$value%';
  }

  Widget _countChip(IconData icon, String label, int count) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 11, vertical: 8),
      decoration: BoxDecoration(
        color: const Color(0xFFF7F5F0),
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: AppColors.border),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          Icon(icon, size: 16, color: AppColors.brand),
          const SizedBox(width: 6),
          Text(
            '$label: $count',
            style: const TextStyle(fontWeight: FontWeight.w700, fontSize: 12.5),
          ),
        ],
      ),
    );
  }

  Widget _buildWorkspaceSection(
    BuildContext context,
    AppController controller,
  ) {
    final hasAny =
        controller.pools.isNotEmpty ||
        controller.quotas.isNotEmpty ||
        controller.allocations.isNotEmpty ||
        controller.bridgeFacilities.isNotEmpty ||
        controller.collaterals.isNotEmpty ||
        controller.defaults.isNotEmpty;
    final poolHeaders = <String>[
      context.s('Kod', 'Code'),
      context.s('Havuz', 'Pool'),
      context.s('Durum', 'Status'),
      context.s('Teslimat yöntemi', 'Delivery method'),
    ];
    final pools = <List<String>>[
      for (final pool in controller.pools)
        <String>[
          pool.code,
          pool.name,
          enumLabel(pool.status),
          enumLabel(pool.deliveryStrategy),
        ],
    ];
    final quotaHeaders = <String>[
      context.s('Plan', 'Plan'),
      context.s('Katılımcı', 'Member'),
      context.s('Havuz', 'Pool'),
      context.s('Durum', 'Status'),
      context.s('Ödenen / Hedef', 'Paid / Target'),
    ];
    final quotas = <List<String>>[
      for (final quota in controller.quotas)
        <String>[
          quota.quotaNo,
          controller.participantLabel(quota.participantId),
          _poolLabel(controller, quota.poolId),
          enumLabel(quota.state),
          '${formatMoney(quota.paidAmount)} / ${formatMoney(quota.targetAmount)}',
        ],
    ];
    final allocationHeaders = <String>[
      context.s('Katılımcı', 'Member'),
      context.s('Dönem', 'Period'),
      context.s('Tutar', 'Amount'),
      context.s('Durum', 'Status'),
    ];
    final allocations = <List<String>>[
      for (final item in controller.allocations)
        <String>[
          _quotaLabel(controller, item.quotaId),
          '${item.period}. ${context.s('dönem', 'period')}',
          formatMoney(item.amount),
          enumLabel(item.state),
        ],
    ];
    final facilityHeaders = <String>[
      context.s('Sağlayıcı', 'Provider'),
      context.s('Limit', 'Limit'),
      context.s('Faiz', 'Rate'),
      context.s('Durum', 'Status'),
    ];
    final facilities = <List<String>>[
      for (final item in controller.bridgeFacilities)
        <String>[
          item.providerName,
          formatMoney(item.capAmount),
          _bpsPercent(context, item.feeBps),
          enumLabel(item.status),
        ],
    ];
    final collateralHeaders = <String>[
      context.s('Tür', 'Type'),
      context.s('Katılımcı', 'Member'),
      context.s('Değer', 'Value'),
      context.s('Durum', 'Status'),
    ];
    final collaterals = <List<String>>[
      for (final item in controller.collaterals)
        <String>[
          item.collateralType,
          controller.participantLabel(item.participantId),
          formatMoney(item.appraisedValue),
          enumLabel(item.state),
        ],
    ];
    final defaultHeaders = <String>[
      context.s('Plan', 'Plan'),
      context.s('Durum', 'Status'),
      context.s('Geciken tutar', 'Overdue amount'),
      context.s('Açılış', 'Opened'),
    ];
    final defaults = <List<String>>[
      for (final item in controller.defaults)
        <String>[
          _quotaLabel(controller, item.quotaId),
          enumLabel(item.state),
          formatMoney(item.missedAmount),
          formatTimestamp(item.openedAt),
        ],
    ];
    return SectionCard(
      title: context.s('Kayıtlı kayıtlar', 'Saved records'),
      subtitle: context.s(
        'Sunucudaki havuz, katılımcı planı, teslimat, köprü finansmanı, teminat ve temerrüt kayıtları.',
        'Pools, member plans, deliveries, bridge funding, collateral, and default records on the server.',
      ),
      trailing: OutlinedButton.icon(
        onPressed: controller.listsBusy ? null : controller.refreshLists,
        icon: controller.listsBusy
            ? const InlineSpinner(size: 14)
            : const Icon(Icons.refresh_rounded, size: 16),
        label: Text(context.s('Listeyi yenile', 'Refresh list')),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: <Widget>[
              _countChip(
                Icons.account_balance_wallet_outlined,
                context.s('Havuz', 'Pool'),
                controller.pools.length,
              ),
              _countChip(
                Icons.person_outline_rounded,
                context.s('Katılımcı planı', 'Member plan'),
                controller.quotas.length,
              ),
              _countChip(
                Icons.fact_check_outlined,
                context.s('Teslimat', 'Delivery'),
                controller.allocations.length,
              ),
              _countChip(
                Icons.account_balance_outlined,
                context.s('Köprü finansmanı', 'Bridge funding'),
                controller.bridgeFacilities.length,
              ),
              _countChip(
                Icons.home_work_outlined,
                context.s('Teminat', 'Collateral'),
                controller.collaterals.length,
              ),
              _countChip(
                Icons.report_outlined,
                context.s('Temerrüt', 'Default'),
                controller.defaults.length,
              ),
            ],
          ),
          if (controller.listsError != null) ...<Widget>[
            const SizedBox(height: 12),
            InlineBanner(
              tone: BannerTone.warning,
              message: context.s(
                'Kayıtlı listeler yenilenemedi. Bağlantıyı kontrol edip “Listeyi yenile” düğmesini kullanın.',
                'Saved lists could not be refreshed. Check the connection and use “Refresh list”.',
              ),
            ),
          ],
          const SizedBox(height: 14),
          if (!hasAny)
            Text(
              context.s(
                'Henüz kayıtlı kayıt yok. Operatör panelinden havuz ve plan oluşturun veya yukarıdan demo havuzunu başlatın.',
                'No saved records yet. Create a pool and plan from the operator panel or start the demo pool above.',
              ),
              style: Theme.of(context).textTheme.bodySmall,
            )
          else ...<Widget>[
            if (pools.isNotEmpty)
              _WorkspaceTable(
                title: context.s('Havuzlar', 'Pools'),
                headers: poolHeaders,
                rows: pools,
              ),
            if (quotas.isNotEmpty)
              _WorkspaceTable(
                title: context.s('Katılımcı planları', 'Member plans'),
                headers: quotaHeaders,
                rows: quotas,
              ),
            if (allocations.isNotEmpty)
              _WorkspaceTable(
                title: context.s('Teslimatlar', 'Deliveries'),
                headers: allocationHeaders,
                rows: allocations,
              ),
            if (facilities.isNotEmpty)
              _WorkspaceTable(
                title: context.s('Köprü finansmanı', 'Bridge funding'),
                headers: facilityHeaders,
                rows: facilities,
              ),
            if (collaterals.isNotEmpty)
              _WorkspaceTable(
                title: context.s('Teminatlar', 'Collateral'),
                headers: collateralHeaders,
                rows: collaterals,
              ),
            if (defaults.isNotEmpty)
              _WorkspaceTable(
                title: context.s('Temerrütler', 'Defaults'),
                headers: defaultHeaders,
                rows: defaults,
              ),
          ],
        ],
      ),
    );
  }

  Widget _buildIntro(BuildContext context, AppController controller) {
    final canOperate = controller.allows(Role.operator);
    final busy = controller.demoBusy;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        Container(
          width: double.infinity,
          padding: const EdgeInsets.all(26),
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(20),
            gradient: const LinearGradient(
              begin: Alignment.topLeft,
              end: Alignment.bottomRight,
              colors: <Color>[Color(0xFF103F31), Color(0xFF1A624B)],
            ),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 4),
                decoration: BoxDecoration(
                  color: Colors.white.withValues(alpha: 0.12),
                  borderRadius: BorderRadius.circular(999),
                ),
                child: Text(
                  context.s('1 DAKİKADA DENE', 'TRY IT IN 1 MINUTE'),
                  style: const TextStyle(
                    color: Colors.white,
                    fontSize: 10.5,
                    fontWeight: FontWeight.w800,
                    letterSpacing: 1,
                  ),
                ),
              ),
              const SizedBox(height: 12),
              Text(
                context.s(
                  'Ürünü tek tıkla görün',
                  'See the product in one click',
                ),
                style: Theme.of(context).textTheme.headlineMedium
                    ?.copyWith(color: Colors.white, height: 1.12),
              ),
              const SizedBox(height: 8),
              ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 760),
                child: Text(
                  context.s(
                    'Demo havuzu oluşturduğunuzda 4 katılımcılı örnek bir havuz kurulur; kura çekilir, kazananın teslimatı havuz nakdi + rezerv + köprü ile finanse edilir ve dönem kapanışı dengede tamamlanır. Hiçbir teknik bilgi girmeniz gerekmez.',
                    'Starting the demo pool creates a sample pool with 4 members, runs a lottery draw, funds the winner’s delivery from pool cash + reserve + bridge, and closes the period in balance. No technical input is needed.',
                  ),
                  style: Theme.of(context).textTheme.bodyMedium?.copyWith(
                    color: Colors.white.withValues(alpha: 0.86),
                    height: 1.5,
                  ),
                ),
              ),
              const SizedBox(height: 18),
              Wrap(
                spacing: 10,
                runSpacing: 10,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: <Widget>[
                  FilledButton.icon(
                    onPressed: busy || !canOperate ? null : _runDemo,
                    style: FilledButton.styleFrom(
                      backgroundColor: Colors.white,
                      foregroundColor: AppColors.brandDark,
                      disabledBackgroundColor: Colors.white.withValues(
                        alpha: 0.35,
                      ),
                      disabledForegroundColor: Colors.white.withValues(
                        alpha: 0.75,
                      ),
                    ),
                    icon: busy
                        ? const InlineSpinner(size: 16)
                        : const Icon(Icons.auto_awesome_rounded, size: 18),
                    label: Text(
                      busy
                          ? context.s(
                              'Demo hazırlanıyor…',
                              'Preparing the demo…',
                            )
                          : context.s(
                              'Demo havuzunu oluştur',
                              'Create the demo pool',
                            ),
                    ),
                  ),
                  if (!canOperate && controller.authDisabled)
                    OutlinedButton.icon(
                      onPressed: busy ? null : _switchToOperatorAndRun,
                      style: OutlinedButton.styleFrom(
                        foregroundColor: Colors.white,
                        side: BorderSide(
                          color: Colors.white.withValues(alpha: 0.5),
                        ),
                      ),
                      icon: const Icon(Icons.swap_horiz_rounded, size: 18),
                      label: Text(
                        context.s(
                          'Operatör önizlemesine geç ve başlat',
                          'Switch to operator preview and start',
                        ),
                      ),
                    ),
                  if (!canOperate && controller.authJwt)
                    Text(
                      context.s(
                        'Demo oluşturmak için operatör rolü gerekir.',
                        'The operator role is required to create the demo.',
                      ),
                      style: TextStyle(
                        color: Colors.white.withValues(alpha: 0.82),
                      ),
                    ),
                ],
              ),
            ],
          ),
        ),
        const SizedBox(height: 16),
        Wrap(
          spacing: 14,
          runSpacing: 14,
          children: <Widget>[
            _ConceptCard(
              icon: Icons.groups_2_outlined,
              step: '1',
              title: context.s(
                'Her ay düzenli taksit',
                'A steady monthly installment',
              ),
              body: context.s(
                'Aynı hedef için bir araya gelen katılımcılar her ay taksit öder. Örneğin 4 kişi ayda 1.000,00 TRY öder; havuzda 4.000,00 TRY birikir.',
                'Members saving for the same goal pay a monthly installment. For example, 4 people pay 1.000,00 TRY a month and the pool collects 4.000,00 TRY.',
              ),
            ),
            _ConceptCard(
              icon: Icons.casino_outlined,
              step: '2',
              title: context.s(
                'Sıra veya kura ile teslimat',
                'Delivery by order or lottery',
              ),
              body: context.s(
                'Teslimat sırası kura veya sıra ile belirlenir. Teslimatı alan kişi hedef tutarına ulaşır ve taksitlerini ödemeye devam eder.',
                'Delivery order is set by lottery or sequence. The member who receives delivery reaches the target amount and keeps paying installments.',
              ),
            ),
            _ConceptCard(
              icon: Icons.receipt_long_outlined,
              step: '3',
              title: context.s(
                'Katılım payı ve şeffaf kayıt',
                'Participation fee and clear records',
              ),
              body: context.s(
                'Şirketin geliri katılım payıdır. Her tahsilat taksit ve katılım payı olarak ayrı işlenir; havuzdaki para her dönem sonunda birebir dengelenir.',
                'The company earns a participation fee. Every collection is split into installment and participation fee, and the pool balances to the kuruş every period.',
              ),
            ),
          ],
        ),
        const SizedBox(height: 16),
        SectionCard(
          title: context.s(
            'Demo havuzunda neler olacak?',
            'What happens in the demo pool?',
          ),
          subtitle: context.s(
            'Örnek senaryo: 12.000,00 TRY hedef, 12 ay, ayda 1.000,00 TRY taksit.',
            'Sample scenario: 12.000,00 TRY target, 12 months, 1.000,00 TRY monthly installment.',
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              _BulletLine(
                icon: Icons.people_alt_outlined,
                text: context.s(
                  'Ayşe Yılmaz, Mehmet Demir, Zeynep Kaya ve Ali Çelik adına birer plan açılır.',
                  'A plan is opened for Ayşe Yılmaz, Mehmet Demir, Zeynep Kaya, and Ali Çelik.',
                ),
              ),
              _BulletLine(
                icon: Icons.emoji_events_outlined,
                text: context.s(
                  '1. dönemde 5.000,00 TRY rezerv tamponu oluşturulur; 2. dönemde kura çekilir ve kazanan belirlenir.',
                  'A 5.000,00 TRY reserve buffer is set aside in period 1; the lottery is drawn in period 2 to pick the winner.',
                ),
              ),
              _BulletLine(
                icon: Icons.savings_outlined,
                text: context.s(
                  '4 katılımcı 1.000,00 TRY taksit öder; %1,50 faizli bir köprü limiti hazır bekler.',
                  '4 members pay a 1.000,00 TRY installment; a bridge facility at 1,50% interest stands ready.',
                ),
              ),
              _BulletLine(
                icon: Icons.balance_outlined,
                text: context.s(
                  '2. dönem kapanınca 12.000,00 TRY teslimatın havuz nakdi, rezerv ve köprüden nasıl karşılandığı gösterilir.',
                  'When period 2 closes, you see how the 12.000,00 TRY delivery was funded from pool cash, reserve, and bridge.',
                ),
              ),
            ],
          ),
        ),
      ],
    );
  }

  Widget _buildDemoStory(
    BuildContext context,
    AppController controller,
    DemoSummary summary,
  ) {
    final result = summary.closeResult;
    final winner = summary.winnerQuota;
    final cashUsed = result.payouts - result.reserveUsed - result.bridgeDrawn;
    final winnerLabel =
        summary.participantNames[winner.participantId] ??
        controller.participantLabel(winner.participantId);
    final total = result.payouts;
    final balanced = result.conservation?.balanced == true;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        InlineBanner(
          tone: BannerTone.success,
          icon: Icons.check_circle_outline_rounded,
          message: context.s(
            'Demo hazır: ${summary.pool.name} · ${result.period}. dönem tamamlandı · Para dengesi: ${balanced ? 'Dengede' : 'Kontrol gerekli'}',
            'Demo ready: ${summary.pool.name} · period ${result.period} closed · Balance: ${balanced ? 'Balanced' : 'Needs review'}',
          ),
        ),
        const SizedBox(height: 14),
        Wrap(
          spacing: 12,
          runSpacing: 12,
          children: <Widget>[
            _MetricCard(
              label: context.s('Toplanan taksit', 'Collected installments'),
              value: formatMinorUnits(
                summary.cashIn,
                summary.currency.currency,
                summary.currency.scale,
              ),
              caption: context.s(
                '${summary.quotas.length} katılımcı × 1.000,00 TRY',
                '${summary.quotas.length} members × 1.000,00 TRY',
              ),
              icon: Icons.savings_outlined,
            ),
            _MetricCard(
              label: context.s('Teslimat tutarı', 'Delivery amount'),
              value: formatMoney(summary.allocation.amount),
              caption: context.s(
                'Kura kazananına ödendi',
                'Paid to the lottery winner',
              ),
              icon: Icons.handshake_outlined,
            ),
            _MetricCard(
              label: context.s('Teslimatı alan', 'Delivery recipient'),
              value: winnerLabel,
              caption: '${winner.quotaNo} · ${enumLabel(winner.state)}',
              icon: Icons.emoji_events_outlined,
            ),
            _MetricCard(
              label: context.s(
                'Beklenen katılım payı',
                'Expected participation fee',
              ),
              value: formatMoney(
                summary.quotas.first.participationFeeTotal.copyWith(
                  amount: summary.quotas.fold<int>(
                    0,
                    (sum, quota) => sum + quota.participationFeeTotal.amount,
                  ),
                ),
              ),
              caption: context.s(
                '${summary.quotas.length} plan · taksitlerle birlikte tahsil edilir',
                '${summary.quotas.length} plans · collected with installments',
              ),
              icon: Icons.receipt_long_outlined,
            ),
            _MetricCard(
              label: context.s('Rezerv hedefi', 'Reserve target'),
              value: formatMoney(summary.reserve.targetAmount),
              caption: result.reserveUsed > 0
                  ? context.s(
                      'Bu dönem ${formatMinorUnits(result.reserveUsed, result.currency, result.scale)} kullanıldı',
                      '${formatMinorUnits(result.reserveUsed, result.currency, result.scale)} used this period',
                    )
                  : context.s('Bu dönem kullanılmadı', 'Not used this period'),
              icon: Icons.shield_outlined,
            ),
          ],
        ),
        const SizedBox(height: 16),
        SectionCard(
          title: context.s('Bu dönemde ne oldu?', 'What happened this period?'),
          subtitle: context.s(
            'Adım adım ürün hikâyesi',
            'The story step by step',
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              _StoryStep(
                number: '1',
                title: context.s(
                  'Rezerv tamponu oluşturuldu',
                  'Reserve buffer was set aside',
                ),
                body: context.s(
                  '${summary.reserveSetupResult.period}. dönemde havuz nakdinden ${formatMinorUnits(summary.reserveSetupResult.reserveRefilled, summary.reserveSetupResult.currency, summary.reserveSetupResult.scale)} ayrılarak rezerv hedefi dolduruldu.',
                  'In period ${summary.reserveSetupResult.period}, ${formatMinorUnits(summary.reserveSetupResult.reserveRefilled, summary.reserveSetupResult.currency, summary.reserveSetupResult.scale)} of pool cash was moved into the reserve buffer.',
                ),
              ),
              _StoryStep(
                number: '2',
                title: context.s(
                  '${summary.quotas.length} katılımcı taksitlerini ödedi',
                  '${summary.quotas.length} members paid their installments',
                ),
                body: context.s(
                  'Bu dönem havuza ${formatMinorUnits(summary.cashIn, summary.currency.currency, summary.currency.scale)} nakit girdi.',
                  '${formatMinorUnits(summary.cashIn, summary.currency.currency, summary.currency.scale)} flowed into the pool this period.',
                ),
              ),
              _StoryStep(
                number: '3',
                title: context.s('Kura çekildi', 'Lottery was drawn'),
                body: context.s(
                  'Kazanan $winnerLabel (${winner.quotaNo}) oldu.',
                  '$winnerLabel (${winner.quotaNo}) won the draw.',
                ),
              ),
              _StoryStep(
                number: '4',
                title: context.s(
                  'Teslimat planı oluşturuldu',
                  'Delivery plan was created',
                ),
                body: context.s(
                  '${winner.quotaNo} numaralı plan için ${formatMoney(summary.allocation.amount)} tutarında ${result.period}. dönem teslimatı planlandı.',
                  'A period ${result.period} delivery of ${formatMoney(summary.allocation.amount)} was planned for plan ${winner.quotaNo}.',
                ),
              ),
              _StoryStep(
                number: '5',
                title: context.s(
                  'Dönem kapanışı tamamlandı',
                  'Period close completed',
                ),
                body: context.s(
                  'Teslimat havuz nakdi, rezerv ve köprü ile karşılandı. Rezerv hedefi korundu ve para dengesi sıfır farkla doğrulandı.',
                  'The delivery was funded from pool cash, reserve, and bridge. The reserve target was preserved and the balance was verified with zero difference.',
                ),
                isLast: true,
              ),
            ],
          ),
        ),
        const SizedBox(height: 16),
        SectionCard(
          title: context.s(
            'Teslimat nasıl finanse edildi?',
            'How was the delivery funded?',
          ),
          subtitle: context.s(
            '${formatMoney(summary.allocation.amount)} tutarının kaynakları',
            'Sources of the ${formatMoney(summary.allocation.amount)} delivery',
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              _FundingRow(
                color: AppColors.green,
                label: context.s(
                  'Havuz nakdi (bu dönem toplanan taksitler)',
                  'Pool cash (installments collected this period)',
                ),
                amount: cashUsed,
                total: total,
                currency: summary.currency.currency,
                scale: summary.currency.scale,
              ),
              _FundingRow(
                color: AppColors.blue,
                label: context.s('Rezerv', 'Reserve'),
                amount: result.reserveUsed,
                total: total,
                currency: summary.currency.currency,
                scale: summary.currency.scale,
              ),
              _FundingRow(
                color: AppColors.amber,
                label: context.s('Köprü finansmanı', 'Bridge funding'),
                amount: result.bridgeDrawn,
                total: total,
                currency: summary.currency.currency,
                scale: summary.currency.scale,
              ),
              const SizedBox(height: 8),
              InlineBanner(
                icon: Icons.info_outline_rounded,
                message: context.s(
                  'Köprüden kullanılan tutar bir sonraki dönem kapanışında önce havuz nakdinden geri ödenir. Bu yüzden sonraki dönemlerde önce borç kapanır, sonra yeni teslimatlar finanse edilir.',
                  'Bridge funding is repaid from pool cash first at the next period close. So in later periods the debt is settled before new deliveries are funded.',
                ),
              ),
            ],
          ),
        ),
        const SizedBox(height: 16),
        SectionCard(
          title: context.s('Para dengesi', 'Balance check'),
          subtitle: context.s(
            'Her dönem sonunda para girişi ve çıkışı birebir eşit olmalıdır.',
            'Money in and money out must match exactly at every period close.',
          ),
          trailing: StatusChip(
            label: balanced ? 'POOL_STATUS_ACTIVE' : 'DEFAULT_STATE_OPEN',
            display: balanced
                ? context.s('Dengede', 'Balanced')
                : context.s('Fark var', 'Difference'),
          ),
          child: result.conservation == null
              ? Text(
                  context.s(
                    'Denge raporu bulunamadı.',
                    'Balance report was not found.',
                  ),
                )
              : Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    _EquationLine(
                      label: context.s('Girişler', 'Inflows'),
                      equation: context.s(
                        '${formatMinorUnits(summary.cashIn, result.currency, result.scale)} taksit + ${formatMinorUnits(result.reserveUsed, result.currency, result.scale)} rezerv + ${formatMinorUnits(result.bridgeDrawn, result.currency, result.scale)} köprü',
                        '${formatMinorUnits(summary.cashIn, result.currency, result.scale)} installments + ${formatMinorUnits(result.reserveUsed, result.currency, result.scale)} reserve + ${formatMinorUnits(result.bridgeDrawn, result.currency, result.scale)} bridge',
                      ),
                      total: formatMinorUnits(
                        summary.cashIn +
                            result.reserveUsed +
                            result.bridgeDrawn,
                        result.currency,
                        result.scale,
                      ),
                      totalLabel: context.s('Toplam', 'Total'),
                    ),
                    const SizedBox(height: 8),
                    _EquationLine(
                      label: context.s('Çıkışlar', 'Outflows'),
                      equation: context.s(
                        '${formatMinorUnits(result.payouts, result.currency, result.scale)} teslimat + ${formatMinorUnits(result.bridgeRepaid, result.currency, result.scale)} köprü geri ödemesi + ${formatMinorUnits(result.reserveRefilled, result.currency, result.scale)} rezerve aktarım',
                        '${formatMinorUnits(result.payouts, result.currency, result.scale)} delivery + ${formatMinorUnits(result.bridgeRepaid, result.currency, result.scale)} bridge repayment + ${formatMinorUnits(result.reserveRefilled, result.currency, result.scale)} to reserve',
                      ),
                      total: formatMinorUnits(
                        result.payouts +
                            result.bridgeRepaid +
                            result.reserveRefilled,
                        result.currency,
                        result.scale,
                      ),
                      totalLabel: context.s('Toplam', 'Total'),
                    ),
                    const SizedBox(height: 8),
                    Text(
                      context.s(
                        'Fark: ${formatMinorUnits(result.conservation!.difference, result.currency, result.scale)}',
                        'Difference: ${formatMinorUnits(result.conservation!.difference, result.currency, result.scale)}',
                      ),
                      style: TextStyle(
                        fontWeight: FontWeight.w700,
                        color: result.conservation!.balanced
                            ? AppColors.green
                            : AppColors.red,
                      ),
                    ),
                  ],
                ),
        ),
        const SizedBox(height: 16),
        SectionCard(
          title: context.s('Katılımcılar', 'Members'),
          subtitle: context.s(
            'Bir katılımcının planını açıp taksitlerini, ödemelerini ve erken çıkış seçeneklerini görebilirsiniz.',
            'Open a member’s plan to see installments, payments, and early exit options.',
          ),
          child: Column(
            children: <Widget>[
              for (final quota in summary.quotas) ...<Widget>[
                _ParticipantRow(
                  name:
                      summary.participantNames[quota.participantId] ??
                      controller.participantLabel(quota.participantId),
                  quota: quota,
                  isWinner: quota.id == winner.id,
                  onOpen: () => _openQuota(quota.id),
                ),
                if (quota.id != summary.quotas.last.id)
                  const Divider(height: 18),
              ],
            ],
          ),
        ),
        const SizedBox(height: 16),
        SectionCard(
          title: context.s(
            'Nelere bakmak istersiniz?',
            'What would you like to see next?',
          ),
          subtitle: context.s(
            'Demo kayıtları bu oturum boyunca seçilebilir kalır.',
            'Demo records stay available for selection during this session.',
          ),
          child: Wrap(
            spacing: 10,
            runSpacing: 10,
            children: <Widget>[
              FilledButton.icon(
                onPressed: () =>
                    widget.onNavigate(AppSection.operator, operatorTab: 1),
                icon: const Icon(Icons.waterfall_chart_rounded, size: 18),
                label: Text(
                  context.s(
                    'Likidite ve kapanış raporunu aç',
                    'Open liquidity and close report',
                  ),
                ),
              ),
              OutlinedButton.icon(
                onPressed: () =>
                    widget.onNavigate(AppSection.operator, operatorTab: 0),
                icon: const Icon(
                  Icons.account_balance_wallet_outlined,
                  size: 18,
                ),
                label: Text(
                  context.s(
                    'Havuz ve planları yönet',
                    'Manage pools and plans',
                  ),
                ),
              ),
              OutlinedButton.icon(
                onPressed: () => _openQuota(winner.id),
                icon: const Icon(Icons.person_outline_rounded, size: 18),
                label: Text(
                  context.s('Kazananın planını aç', 'Open the winner’s plan'),
                ),
              ),
              TextButton.icon(
                onPressed: controller.demoBusy ? null : _runDemo,
                icon: controller.demoBusy
                    ? const InlineSpinner(size: 15)
                    : const Icon(Icons.refresh_rounded, size: 17),
                label: Text(
                  controller.demoBusy
                      ? context.s('Hazırlanıyor…', 'Preparing…')
                      : context.s(
                          'Yeni demo havuzu oluştur',
                          'Create a new demo pool',
                        ),
                ),
              ),
            ],
          ),
        ),
      ],
    );
  }
}

class _ConceptCard extends StatelessWidget {
  const _ConceptCard({
    required this.icon,
    required this.step,
    required this.title,
    required this.body,
  });

  final IconData icon;
  final String step;
  final String title;
  final String body;

  @override
  Widget build(BuildContext context) {
    return Container(
      width: 330,
      padding: const EdgeInsets.all(18),
      decoration: BoxDecoration(
        color: Colors.white,
        borderRadius: BorderRadius.circular(16),
        border: Border.all(color: AppColors.border),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            children: <Widget>[
              Container(
                width: 36,
                height: 36,
                decoration: const BoxDecoration(
                  color: AppColors.brandSoft,
                  shape: BoxShape.circle,
                ),
                child: Icon(icon, size: 19, color: AppColors.brand),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: Text(
                  '$step. $title',
                  style: Theme.of(context).textTheme.titleMedium,
                ),
              ),
            ],
          ),
          const SizedBox(height: 10),
          Text(
            body,
            style: Theme.of(context).textTheme.bodySmall
                ?.copyWith(fontSize: 13, height: 1.45),
          ),
        ],
      ),
    );
  }
}

class _BulletLine extends StatelessWidget {
  const _BulletLine({required this.icon, required this.text});

  final IconData icon;
  final String text;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.only(bottom: 10),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Icon(icon, size: 18, color: AppColors.brand),
          const SizedBox(width: 10),
          Expanded(
            child: Text(
              text,
              style: Theme.of(context).textTheme.bodyMedium
                  ?.copyWith(fontSize: 13.5),
            ),
          ),
        ],
      ),
    );
  }
}

class _MetricCard extends StatelessWidget {
  const _MetricCard({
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
                ?.copyWith(fontSize: 19),
          ),
          const SizedBox(height: 3),
          Text(caption, style: Theme.of(context).textTheme.bodySmall),
        ],
      ),
    );
  }
}

class _StoryStep extends StatelessWidget {
  const _StoryStep({
    required this.number,
    required this.title,
    required this.body,
    this.isLast = false,
  });

  final String number;
  final String title;
  final String body;
  final bool isLast;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: EdgeInsets.only(bottom: isLast ? 0 : 14),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Container(
            width: 28,
            height: 28,
            decoration: const BoxDecoration(
              color: AppColors.brand,
              shape: BoxShape.circle,
            ),
            alignment: Alignment.center,
            child: Text(
              number,
              style: const TextStyle(
                color: Colors.white,
                fontWeight: FontWeight.w700,
                fontSize: 13,
              ),
            ),
          ),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Text(title, style: Theme.of(context).textTheme.titleMedium),
                const SizedBox(height: 2),
                Text(
                  body,
                  style: Theme.of(context).textTheme.bodySmall
                      ?.copyWith(fontSize: 13, height: 1.4),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

class _FundingRow extends StatelessWidget {
  const _FundingRow({
    required this.color,
    required this.label,
    required this.amount,
    required this.total,
    required this.currency,
    required this.scale,
  });

  final Color color;
  final String label;
  final int amount;
  final int total;
  final String currency;
  final int scale;

  @override
  Widget build(BuildContext context) {
    final safeTotal = total <= 0 ? 1 : total;
    final safeAmount = amount <= 0 ? 0 : amount;
    final percent = ((amount * 100 + safeTotal ~/ 2) ~/ safeTotal).clamp(
      0,
      100,
    );
    final percentText = context.l10n.isTurkish ? '%$percent' : '$percent%';
    return Padding(
      padding: const EdgeInsets.only(bottom: 14),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            children: <Widget>[
              Container(
                width: 10,
                height: 10,
                decoration: BoxDecoration(color: color, shape: BoxShape.circle),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  label,
                  style: const TextStyle(
                    fontWeight: FontWeight.w600,
                    fontSize: 13.5,
                  ),
                ),
              ),
              Text(
                '${formatMinorUnits(amount, currency, scale)} · $percentText',
                style: const TextStyle(
                  fontWeight: FontWeight.w700,
                  fontSize: 13,
                ),
              ),
            ],
          ),
          const SizedBox(height: 7),
          ClipRRect(
            borderRadius: BorderRadius.circular(999),
            child: SizedBox(
              height: 10,
              child: Row(
                children: <Widget>[
                  if (safeAmount > 0)
                    Expanded(
                      flex: safeAmount,
                      child: ColoredBox(color: color),
                    ),
                  if (safeAmount < safeTotal)
                    Expanded(
                      flex: safeTotal - safeAmount,
                      child: const ColoredBox(color: Color(0xFFEDEBE4)),
                    ),
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _EquationLine extends StatelessWidget {
  const _EquationLine({
    required this.label,
    required this.equation,
    required this.total,
    required this.totalLabel,
  });

  final String label;
  final String equation;
  final String total;
  final String totalLabel;

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        Text(
          label.toUpperCase(),
          style: const TextStyle(
            fontSize: 10.5,
            fontWeight: FontWeight.w700,
            letterSpacing: 0.8,
            color: AppColors.muted,
          ),
        ),
        const SizedBox(height: 3),
        Text(equation, style: const TextStyle(fontSize: 13)),
        const SizedBox(height: 3),
        Text(
          '$totalLabel: $total',
          style: const TextStyle(fontWeight: FontWeight.w700, fontSize: 13.5),
        ),
      ],
    );
  }
}

class _ParticipantRow extends StatelessWidget {
  const _ParticipantRow({
    required this.name,
    required this.quota,
    required this.isWinner,
    required this.onOpen,
  });

  final String name;
  final QuotaInfo quota;
  final bool isWinner;
  final VoidCallback onOpen;

  @override
  Widget build(BuildContext context) {
    return Row(
      children: <Widget>[
        CircleAvatar(
          radius: 18,
          backgroundColor: isWinner ? AppColors.amberSoft : AppColors.brandSoft,
          child: Icon(
            isWinner
                ? Icons.emoji_events_outlined
                : Icons.person_outline_rounded,
            size: 18,
            color: isWinner ? AppColors.amber : AppColors.brand,
          ),
        ),
        const SizedBox(width: 12),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Wrap(
                spacing: 8,
                runSpacing: 4,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: <Widget>[
                  Text(name, style: Theme.of(context).textTheme.titleMedium),
                  StatusChip(label: quota.state),
                  if (isWinner)
                    Container(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 8,
                        vertical: 3,
                      ),
                      decoration: BoxDecoration(
                        color: AppColors.amberSoft,
                        borderRadius: BorderRadius.circular(999),
                      ),
                      child: Text(
                        context.s('Kura kazananı', 'Lottery winner'),
                        style: const TextStyle(
                          color: AppColors.amber,
                          fontSize: 11,
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                    ),
                ],
              ),
              const SizedBox(height: 3),
              Text(
                context.s(
                  '${quota.quotaNo} · Hedef ${formatMoney(quota.targetAmount)} · Aylık taksit ${formatMoney(quota.installmentAmount)}',
                  '${quota.quotaNo} · Target ${formatMoney(quota.targetAmount)} · Monthly installment ${formatMoney(quota.installmentAmount)}',
                ),
                style: Theme.of(context).textTheme.bodySmall,
              ),
            ],
          ),
        ),
        const SizedBox(width: 10),
        OutlinedButton.icon(
          onPressed: onOpen,
          icon: const Icon(Icons.arrow_forward_rounded, size: 16),
          label: Text(context.s('Planı aç', 'Open plan')),
        ),
      ],
    );
  }
}

class _WorkspaceTable extends StatelessWidget {
  const _WorkspaceTable({
    required this.title,
    required this.headers,
    required this.rows,
  });

  final String title;
  final List<String> headers;
  final List<List<String>> rows;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.only(bottom: 14),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Text(
            '$title (${rows.length})',
            style: Theme.of(context).textTheme.titleSmall,
          ),
          const SizedBox(height: 6),
          SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            child: DataTable(
              headingRowHeight: 36,
              dataRowMinHeight: 38,
              dataRowMaxHeight: 48,
              columnSpacing: 20,
              columns: <DataColumn>[
                for (final header in headers) DataColumn(label: Text(header)),
              ],
              rows: <DataRow>[
                for (final row in rows)
                  DataRow(
                    cells: <DataCell>[
                      for (final cell in row) DataCell(Text(cell)),
                    ],
                  ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}
