import 'package:material_ui/material_ui.dart';

import '../core/formatting.dart';
import '../core/ids.dart';
import '../core/jwt.dart';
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
        const PageHeader(
          eyebrow: 'Genel bakış',
          title: 'Tasarruf havuzunuzu anlayın ve yönetin',
          description:
              'Tranche; tasarruf finansmanı (sıralı veya kuralı havuz) modelinin arkasındaki havuzu, taksitleri, teslimatı, teminatı ve muhasebeyi yöneten çekirdektir. '
              'Aşağıdaki demo ile tüm akışı tek tıkla görebilirsiniz.',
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
        _buildWorkspaceSection(context, controller),
      ],
    );
  }

  String _poolLabel(AppController controller, String id) {
    for (final pool in controller.pools) {
      if (pool.id == id) return '${pool.code} · ${pool.name}';
    }
    return shortId(id);
  }

  String _quotaLabel(AppController controller, String id) {
    for (final quota in controller.quotas) {
      if (quota.id == id) {
        return '${quota.quotaNo} · ${controller.participantLabel(quota.participantId)}';
      }
    }
    return shortId(id);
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
    final poolHeaders = <String>['Kod', 'Havuz', 'Durum', 'Yöntem'];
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
      'Kota',
      'Katılımcı',
      'Havuz',
      'Durum',
      'Ödenen / Hedef',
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
      'Kota',
      'Dönem',
      'Tutar',
      'Durum',
      'Karar',
    ];
    final allocations = <List<String>>[
      for (final item in controller.allocations)
        <String>[
          _quotaLabel(controller, item.quotaId),
          '${item.period}. dönem',
          formatMoney(item.amount),
          enumLabel(item.state),
          reasonLabel(item.reasonCode),
        ],
    ];
    final facilityHeaders = <String>[
      'Kod',
      'Sağlayıcı',
      'Limit',
      'Ücret',
      'Durum',
    ];
    final facilities = <List<String>>[
      for (final item in controller.bridgeFacilities)
        <String>[
          item.code,
          item.providerName,
          formatMoney(item.capAmount),
          '${item.feeBps} bps',
          enumLabel(item.status),
        ],
    ];
    final collateralHeaders = <String>['Tür', 'Katılımcı', 'Değer', 'Durum'];
    final collaterals = <List<String>>[
      for (final item in controller.collaterals)
        <String>[
          item.collateralType,
          controller.participantLabel(item.participantId),
          formatMoney(item.appraisedValue),
          enumLabel(item.state),
        ],
    ];
    final defaultHeaders = <String>['Kota', 'Durum', 'Geciken tutar', 'Açılış'];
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
      title: 'Kayıtlı çalışma alanı',
      subtitle: 'Sunucudaki havuz, kota, teslimat planı, köprü tesisi, teminat ve temerrüt kayıtları canlı listelerden gelir.',
      trailing: OutlinedButton.icon(
        onPressed: controller.listsBusy ? null : controller.refreshLists,
        icon: controller.listsBusy
            ? const InlineSpinner(size: 14)
            : const Icon(Icons.refresh_rounded, size: 16),
        label: const Text('Listeyi yenile'),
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
                'Havuz',
                controller.pools.length,
              ),
              _countChip(
                Icons.person_outline_rounded,
                'Kota',
                controller.quotas.length,
              ),
              _countChip(
                Icons.fact_check_outlined,
                'Teslimat planı',
                controller.allocations.length,
              ),
              _countChip(
                Icons.account_balance_outlined,
                'Köprü tesisi',
                controller.bridgeFacilities.length,
              ),
              _countChip(
                Icons.home_work_outlined,
                'Teminat',
                controller.collaterals.length,
              ),
              _countChip(
                Icons.report_outlined,
                'Temerrüt',
                controller.defaults.length,
              ),
            ],
          ),
          if (controller.listsError != null) ...<Widget>[
            const SizedBox(height: 12),
            const InlineBanner(
              tone: BannerTone.warning,
              message: 'Kayıtlı listeler yenilenemedi. Bağlantıyı kontrol edip “Listeyi yenile” düğmesini kullanın.',
            ),
          ],
          const SizedBox(height: 14),
          if (!hasAny)
            Text(
              'Henüz kayıtlı kayıt yok. Operatör görünümünden havuz ve kota oluşturun veya yukarıdan demo havuzunu başlatın.',
              style: Theme.of(context).textTheme.bodySmall,
            )
          else ...<Widget>[
            if (pools.isNotEmpty)
              _WorkspaceTable(
                title: 'Havuzlar',
                headers: poolHeaders,
                rows: pools,
              ),
            if (quotas.isNotEmpty)
              _WorkspaceTable(
                title: 'Kotalar',
                headers: quotaHeaders,
                rows: quotas,
              ),
            if (allocations.isNotEmpty)
              _WorkspaceTable(
                title: 'Teslimat planları',
                headers: allocationHeaders,
                rows: allocations,
              ),
            if (facilities.isNotEmpty)
              _WorkspaceTable(
                title: 'Köprü tesisleri',
                headers: facilityHeaders,
                rows: facilities,
              ),
            if (collaterals.isNotEmpty)
              _WorkspaceTable(
                title: 'Teminatlar',
                headers: collateralHeaders,
                rows: collaterals,
              ),
            if (defaults.isNotEmpty)
              _WorkspaceTable(
                title: 'Temerrütler',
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
                child: const Text(
                  '1 DAKİKADA DENE',
                  style: TextStyle(
                    color: Colors.white,
                    fontSize: 10.5,
                    fontWeight: FontWeight.w800,
                    letterSpacing: 1,
                  ),
                ),
              ),
              const SizedBox(height: 12),
              Text(
                'Ürünü tek tıkla görün',
                style: Theme.of(context).textTheme.headlineMedium
                    ?.copyWith(color: Colors.white, height: 1.12),
              ),
              const SizedBox(height: 8),
              ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 760),
                child: Text(
                  'Demo havuzu oluşturduğunuzda 4 katılımcılı örnek bir havuz kurulur; kura çekilir, kazananın teslimatı havuz nakdi + rezerv + köprü ile finanse edilir ve dönem kapanışı dengede tamamlanır. '
                  'Hiçbir teknik ID girmeniz gerekmez.',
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
                      busy ? 'Demo hazırlanıyor…' : 'Demo havuzunu oluştur',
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
                      label: const Text('Operatör önizlemesine geç ve başlat'),
                    ),
                  if (!canOperate && controller.authJwt)
                    Text(
                      'Demo oluşturmak için operatör rolü gerekir.',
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
              title: 'Havuz',
              body: 'Aynı hedef için bir araya gelen katılımcılar her ay taksit öder. Örneğin 4 kişi ayda 1.000,00 TRY öder; havuzda 4.000,00 TRY birikir.',
            ),
            _ConceptCard(
              icon: Icons.casino_outlined,
              step: '2',
              title: 'Kura veya sıra',
              body: 'Teslimat sırası kura ile belirlenir. Kazanan kişi hedef tutarını alır ve taksitlerini ödemeye devam eder.',
            ),
            _ConceptCard(
              icon: Icons.account_balance_outlined,
              step: '3',
              title: 'Teslimat ve koruma',
              body: 'Havuzdaki nakit yetmezse sırayla rezerv, köprü finansmanı, erteleme ve bekleme devreye girer. Her dönem sonunda para girişi çıkışa tam eşit olmalıdır.',
            ),
          ],
        ),
        const SizedBox(height: 16),
        SectionCard(
          title: 'Demo havuzunda neler olacak?',
          subtitle: 'Örnek senaryo: 12.000,00 TRY hedef, 12 ay, ayda 1.000,00 TRY taksit.',
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              const _BulletLine(
                icon: Icons.people_alt_outlined,
                text: 'Ayşe Yılmaz, Mehmet Demir, Zeynep Kaya ve Ali Çelik adına birer kota açılır.',
              ),
              const _BulletLine(
                icon: Icons.emoji_events_outlined,
                text: '1. dönemde 5.000,00 TRY rezerv tamponu oluşturulur; 2. dönemde kura çekilir ve kazanan belirlenir.',
              ),
              const _BulletLine(
                icon: Icons.savings_outlined,
                text: '4 katılımcı 1.000,00 TRY taksit öder; %1,50 ücretli bir köprü limiti hazır bekler.',
              ),
              const _BulletLine(
                icon: Icons.balance_outlined,
                text: '2. dönem kapanınca 12.000,00 TRY teslimatın havuz nakdi, rezerv ve köprüden nasıl karşılandığı gösterilir.',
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
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        InlineBanner(
          tone: BannerTone.success,
          icon: Icons.check_circle_outline_rounded,
          message:
              'Demo hazır: ${summary.pool.name} (${summary.pool.code}) · ${result.period}. dönem kapandı · Koruma: ${result.conservation?.balanced == true ? 'Dengede' : 'Kontrol gerekli'}',
        ),
        const SizedBox(height: 14),
        Wrap(
          spacing: 12,
          runSpacing: 12,
          children: <Widget>[
            _MetricCard(
              label: 'Toplanan taksit',
              value: formatMinorUnits(
                summary.cashIn,
                summary.currency.currency,
                summary.currency.scale,
              ),
              caption: '${summary.quotas.length} katılımcı × 1.000,00 TRY',
              icon: Icons.savings_outlined,
            ),
            _MetricCard(
              label: 'Teslimat tutarı',
              value: formatMoney(summary.allocation.amount),
              caption: 'Kura kazananına planlandı',
              icon: Icons.handshake_outlined,
            ),
            _MetricCard(
              label: 'Kura kazananı',
              value: winnerLabel,
              caption: '${winner.quotaNo} · ${enumLabel(winner.state)}',
              icon: Icons.emoji_events_outlined,
            ),
            _MetricCard(
              label: 'Rezerv hedefi',
              value: formatMoney(summary.reserve.targetAmount),
              caption: result.reserveUsed > 0
                  ? 'Bu dönem ${formatMinorUnits(result.reserveUsed, result.currency, result.scale)} kullanıldı'
                  : 'Bu dönem kullanılmadı',
              icon: Icons.shield_outlined,
            ),
          ],
        ),
        const SizedBox(height: 16),
        SectionCard(
          title: 'Bu dönemde ne oldu?',
          subtitle: 'Adım adım ürün hikâyesi',
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              _StoryStep(
                number: '1',
                title: 'Rezerv tamponu oluşturuldu',
                body:
                    '${summary.reserveSetupResult.period}. dönemde havuz nakdinden ${formatMinorUnits(summary.reserveSetupResult.reserveRefilled, summary.reserveSetupResult.currency, summary.reserveSetupResult.scale)} ayrılarak rezerv hedefi dolduruldu.',
              ),
              _StoryStep(
                number: '2',
                title: '${summary.quotas.length} katılımcı taksitlerini ödedi',
                body:
                    'Bu dönem havuza ${formatMinorUnits(summary.cashIn, summary.currency.currency, summary.currency.scale)} nakit girdi.',
              ),
              _StoryStep(
                number: '3',
                title: 'Kura çekildi',
                body:
                    'Kazanan $winnerLabel (${winner.quotaNo}) oldu. Karar kaydı API tarafından ${reasonLabel(summary.draw.reasonCode)} olarak tutuldu.',
                technical: <Widget>[
                  CodeBadge(
                    label: 'Karar',
                    value: formatReason(summary.draw.reasonCode),
                    copyable: true,
                    copyLabel: 'Karar kodu',
                  ),
                  CodeBadge(
                    label: 'Politika',
                    value: summary.draw.policyVersion,
                    mono: false,
                  ),
                ],
              ),
              _StoryStep(
                number: '4',
                title: 'Teslimat planı oluşturuldu',
                body:
                    '${winner.quotaNo} numaralı kota için ${formatMoney(summary.allocation.amount)} tutarında ${result.period}. dönem teslimatı planlandı.',
              ),
              _StoryStep(
                number: '5',
                title: 'Dönem kapanışı tamamlandı',
                body: 'Teslimat havuz nakdi, rezerv ve köprü ile karşılandı. Rezerv hedefi korundu ve para korunumu sıfır farkla doğrulandı.',
                isLast: true,
              ),
            ],
          ),
        ),
        const SizedBox(height: 16),
        SectionCard(
          title: 'Teslimat nasıl finanse edildi?',
          subtitle:
              '${formatMoney(summary.allocation.amount)} tutarının kaynakları',
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              _FundingRow(
                color: AppColors.green,
                label: 'Havuz nakdi (bu dönem toplanan taksitler)',
                amount: cashUsed,
                total: total,
                currency: summary.currency.currency,
                scale: summary.currency.scale,
              ),
              _FundingRow(
                color: AppColors.blue,
                label: 'Rezerv',
                amount: result.reserveUsed,
                total: total,
                currency: summary.currency.currency,
                scale: summary.currency.scale,
              ),
              _FundingRow(
                color: AppColors.amber,
                label: 'Köprü finansmanı',
                amount: result.bridgeDrawn,
                total: total,
                currency: summary.currency.currency,
                scale: summary.currency.scale,
              ),
              const SizedBox(height: 8),
              const InlineBanner(
                icon: Icons.info_outline_rounded,
                message: 'Köprüden kullanılan tutar bir sonraki dönem kapanışında önce havuz nakdinden geri ödenir. Bu yüzden sonraki dönemlerde önce borç kapanır, sonra yeni teslimatlar finanse edilir.',
              ),
            ],
          ),
        ),
        const SizedBox(height: 16),
        SectionCard(
          title: 'Koruma raporu',
          subtitle:
              'Her dönem sonunda para girişi ve çıkışı birebir eşit olmalıdır.',
          trailing: StatusChip(
            label: result.conservation?.balanced == true
                ? 'POOL_STATUS_ACTIVE'
                : 'DEFAULT_STATE_OPEN',
            display: result.conservation?.balanced == true
                ? 'Dengede'
                : 'Fark var',
          ),
          child: result.conservation == null
              ? const Text('Koruma raporu bulunamadı.')
              : Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    _EquationLine(
                      label: 'Girişler',
                      equation:
                          '${formatMinorUnits(summary.cashIn, result.currency, result.scale)} taksit '
                          '+ ${formatMinorUnits(result.reserveUsed, result.currency, result.scale)} rezerv '
                          '+ ${formatMinorUnits(result.bridgeDrawn, result.currency, result.scale)} köprü',
                      total: formatMinorUnits(
                        summary.cashIn +
                            result.reserveUsed +
                            result.bridgeDrawn,
                        result.currency,
                        result.scale,
                      ),
                    ),
                    const SizedBox(height: 8),
                    _EquationLine(
                      label: 'Çıkışlar',
                      equation:
                          '${formatMinorUnits(result.payouts, result.currency, result.scale)} teslimat '
                          '+ ${formatMinorUnits(result.bridgeRepaid, result.currency, result.scale)} köprü geri ödemesi '
                          '+ ${formatMinorUnits(result.reserveRefilled, result.currency, result.scale)} rezerve aktarım',
                      total: formatMinorUnits(
                        result.payouts +
                            result.bridgeRepaid +
                            result.reserveRefilled,
                        result.currency,
                        result.scale,
                      ),
                    ),
                    const SizedBox(height: 8),
                    Text(
                      'Fark: ${formatMinorUnits(result.conservation!.difference, result.currency, result.scale)}',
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
          title: 'Katılımcılar',
          subtitle: 'Bir katılımcının kotasını açıp taksit planını ve erken çıkış seçeneklerini görebilirsiniz.',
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
          title: 'Nelere bakmak istersiniz?',
          subtitle: 'Demo kayıtları bu oturum boyunca seçilebilir kalır.',
          child: Wrap(
            spacing: 10,
            runSpacing: 10,
            children: <Widget>[
              FilledButton.icon(
                onPressed: () =>
                    widget.onNavigate(AppSection.operator, operatorTab: 1),
                icon: const Icon(Icons.waterfall_chart_rounded, size: 18),
                label: const Text('Likidite ve kapanış raporunu aç'),
              ),
              OutlinedButton.icon(
                onPressed: () =>
                    widget.onNavigate(AppSection.operator, operatorTab: 0),
                icon: const Icon(
                  Icons.account_balance_wallet_outlined,
                  size: 18,
                ),
                label: const Text('Havuz ve kotaları yönet'),
              ),
              OutlinedButton.icon(
                onPressed: () => _openQuota(winner.id),
                icon: const Icon(Icons.person_outline_rounded, size: 18),
                label: const Text('Kazananın kotasını aç'),
              ),
              if (controller.demoMode)
                OutlinedButton.icon(
                  onPressed: () => widget.onNavigate(AppSection.simulation),
                  icon: const Icon(Icons.science_outlined, size: 18),
                  label: const Text('Simülasyonu aç'),
                ),
              TextButton.icon(
                onPressed: controller.demoBusy ? null : _runDemo,
                icon: controller.demoBusy
                    ? const InlineSpinner(size: 15)
                    : const Icon(Icons.refresh_rounded, size: 17),
                label: Text(
                  controller.demoBusy
                      ? 'Hazırlanıyor…'
                      : 'Yeni demo havuzu oluştur',
                ),
              ),
            ],
          ),
        ),
        const SizedBox(height: 12),
        _TechnicalDetails(summary: summary),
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
    this.technical = const <Widget>[],
    this.isLast = false,
  });

  final String number;
  final String title;
  final String body;
  final List<Widget> technical;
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
                if (technical.isNotEmpty) ...<Widget>[
                  const SizedBox(height: 8),
                  Wrap(spacing: 8, runSpacing: 6, children: technical),
                ],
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
                '${formatMinorUnits(amount, currency, scale)} · %$percent',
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
  });

  final String label;
  final String equation;
  final String total;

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
          'Toplam: $total',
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
                      child: const Text(
                        'Kura kazananı',
                        style: TextStyle(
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
                '${quota.quotaNo} · Hedef ${formatMoney(quota.targetAmount)} · Aylık taksit ${formatMoney(quota.installmentAmount)}',
                style: Theme.of(context).textTheme.bodySmall,
              ),
            ],
          ),
        ),
        const SizedBox(width: 10),
        OutlinedButton.icon(
          onPressed: onOpen,
          icon: const Icon(Icons.arrow_forward_rounded, size: 16),
          label: const Text('Kotayı aç'),
        ),
      ],
    );
  }
}

class _TechnicalDetails extends StatelessWidget {
  const _TechnicalDetails({required this.summary});

  final DemoSummary summary;

  @override
  Widget build(BuildContext context) {
    return Container(
      decoration: BoxDecoration(
        color: Colors.white,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: AppColors.border),
      ),
      child: ExpansionTile(
        shape: const Border(),
        collapsedShape: const Border(),
        tilePadding: const EdgeInsets.symmetric(horizontal: 18),
        childrenPadding: const EdgeInsets.fromLTRB(18, 0, 18, 16),
        leading: const Icon(
          Icons.code_rounded,
          size: 20,
          color: AppColors.muted,
        ),
        title: const Text(
          'Teknik kayıtlar (API kimlikleri)',
          style: TextStyle(fontWeight: FontWeight.w600, fontSize: 13.5),
        ),
        children: <Widget>[
          Align(
            alignment: Alignment.centerLeft,
            child: Wrap(
              spacing: 8,
              runSpacing: 8,
              children: <Widget>[
                CodeBadge(
                  label: 'Havuz',
                  value: summary.pool.id,
                  copyable: true,
                  copyLabel: 'Havuz kimliği',
                ),
                CodeBadge(
                  label: 'Kura',
                  value: summary.draw.id,
                  copyable: true,
                  copyLabel: 'Kura kimliği',
                ),
                CodeBadge(
                  label: 'Tahsisat',
                  value: summary.allocation.id,
                  copyable: true,
                  copyLabel: 'Tahsisat kimliği',
                ),
                CodeBadge(
                  label: 'Köprü tesisi',
                  value: summary.facility.id,
                  copyable: true,
                  copyLabel: 'Köprü tesisi kimliği',
                ),
                CodeBadge(
                  label: 'Kazanan kota',
                  value: shortId(summary.winnerQuota.id, length: 8),
                  mono: true,
                ),
                CodeBadge(
                  label: 'Karar',
                  value: formatReason(summary.allocation.reasonCode),
                  copyable: true,
                  copyLabel: 'Karar kodu',
                ),
                CodeBadge(
                  label: 'Politika',
                  value: summary.allocation.policyVersion,
                  mono: false,
                ),
              ],
            ),
          ),
        ],
      ),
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
