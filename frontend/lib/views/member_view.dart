import 'dart:math' as math;

import 'package:material_ui/material_ui.dart';

import '../core/api_client.dart';
import '../core/api_exception.dart';
import '../core/formatting.dart';
import '../core/jwt.dart';
import '../core/l10n.dart';
import '../core/models.dart';
import '../core/money.dart';
import '../state/app_controller.dart';
import '../widgets/role_gate.dart';
import '../widgets/ui.dart';

class MemberView extends StatefulWidget {
  const MemberView({super.key, required this.controller});

  final AppController controller;

  @override
  State<MemberView> createState() => _MemberViewState();
}

class _MemberViewState extends State<MemberView> {
  String _selectedQuotaId = '';
  bool _loading = false;
  Object? _error;
  QuotaInfo? _quota;
  PoolInfo? _pool;
  List<ScheduleInfo> _schedules = const <ScheduleInfo>[];
  QuotaExitInfo? _exit;
  int? _settlingInstallmentNo;
  Object? _exitActionError;

  @override
  void initState() {
    super.initState();
    final controller = widget.controller;
    final initialId =
        controller.selectedQuotaId ??
        (controller.quotas.isNotEmpty ? controller.quotas.first.id : '');
    _selectedQuotaId = initialId;
    if (initialId.trim().isNotEmpty) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) _loadQuota(initialId);
      });
    }
  }

  Future<void> _loadQuota(String quotaId, {bool preserveExit = false}) async {
    final id = quotaId.trim();
    if (id.isEmpty) return;
    final api = widget.controller.api;
    if (api == null) return;
    setState(() {
      _selectedQuotaId = id;
      _loading = true;
      _error = null;
      _exitActionError = null;
      if (!preserveExit) _exit = null;
    });
    try {
      final quota = await api.getQuota(id);
      final pool = await api.getPool(quota.poolId);
      final schedules = await api.listSchedules(id);
      if (!mounted) return;
      setState(() {
        _quota = quota;
        _pool = pool;
        _schedules = schedules;
        _loading = false;
      });
      widget.controller.quotaParticipantIds[quota.id] = quota.participantId;
      widget.controller.selectQuota(quota.id);
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _error = error;
        _loading = false;
      });
    }
  }

  Future<void> _openExitDialog() async {
    final quota = _quota;
    final api = widget.controller.api;
    if (quota == null || api == null) return;
    final result = await showDialog<QuotaExitInfo>(
      context: context,
      barrierDismissible: false,
      builder: (context) => _EarlyExitDialog(api: api, quota: quota),
    );
    if (!mounted || result == null) return;
    setState(() {
      _exit = result;
      _exitActionError = null;
    });
  }

  Future<void> _recordPayment(ScheduleInfo schedule) async {
    final quota = _quota;
    final api = widget.controller.api;
    if (quota == null || api == null) return;
    final result = await showDialog<QuotaPaymentResult>(
      context: context,
      barrierDismissible: false,
      builder: (context) =>
          _PaymentDialog(api: api, quota: quota, schedule: schedule),
    );
    if (!mounted || result == null) return;
    showMessage(
      context,
      context.s(
        'Tahsilat kaydedildi: ${formatMoney(result.payment.totalAmount)} (taksit ${formatMoney(result.payment.amount)} + katılım payı ${formatMoney(result.payment.feeAmount)})',
        'Payment recorded: ${formatMoney(result.payment.totalAmount)} (installment ${formatMoney(result.payment.amount)} + participation fee ${formatMoney(result.payment.feeAmount)})',
      ),
    );
    await _loadQuota(quota.id);
    if (!mounted) return;
    await widget.controller.refreshLists();
  }

  Future<void> _settleExitInstallment(ExitInstallmentInfo installment) async {
    final exit = _exit;
    final quota = _quota;
    final api = widget.controller.api;
    if (exit == null || api == null) return;
    setState(() {
      _settlingInstallmentNo = installment.installmentNo;
      _exitActionError = null;
    });
    try {
      final updated = await api.settleExitInstallment(
        exitId: exit.id,
        installmentNo: installment.installmentNo,
      );
      if (!mounted) return;
      setState(() {
        _exit = updated;
        _settlingInstallmentNo = null;
      });
      showMessage(
        context,
        context.s(
          'Erken çıkış taksidi kaydedildi: ${formatMoney(installment.amount)}',
          'Early exit installment recorded: ${formatMoney(installment.amount)}',
        ),
      );
      if (quota != null) {
        await _loadQuota(quota.id, preserveExit: true);
        if (!mounted) return;
      }
      await widget.controller.refreshLists();
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _settlingInstallmentNo = null;
        _exitActionError = error;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final controller = widget.controller;
    if (_quota == null &&
        !_loading &&
        _selectedQuotaId.isEmpty &&
        controller.quotas.isNotEmpty) {
      final firstId = controller.quotas.first.id;
      _selectedQuotaId = firstId;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && _quota == null) _loadQuota(firstId);
      });
    }
    return RoleGate(
      controller: controller,
      requiredRole: Role.member,
      featureName: context.s('Katılımcı paneli', 'Member panel'),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          PageHeader(
            eyebrow: context.s('Katılımcı alanı', 'Member area'),
            title: context.s('Katılımcı paneli', 'Member panel'),
            description: context.s(
              'Planınızı seçin; hedefinizi, aylık taksitinizi, katılım payınızı, ödemelerinizi ve teslimat durumunuzu görün.',
              'Select your plan to see your target, monthly installment, participation fee, payments, and delivery status.',
            ),
          ),
          const SizedBox(height: 20),
          SectionCard(
            title: context.s('Plan seçin', 'Select a plan'),
            subtitle: context.s(
              'Kayıtlı planlardan birini seçin.',
              'Choose one of your saved plans.',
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
                if (controller.quotas.isEmpty)
                  InlineBanner(
                    icon: Icons.info_outline_rounded,
                    message: context.s(
                      'Henüz kayıtlı plan yok. Operatör panelinden plan oluşturun veya Genel Bakış’tan demo havuzunu başlatın.',
                      'No saved plans yet. Create a plan from the operator panel or start the demo pool from Overview.',
                    ),
                  )
                else
                  SelectField<String>(
                    label: context.s('Kayıtlı plan', 'Saved plan'),
                    value: _quota?.id ?? _selectedQuotaId,
                    options: <SelectOption<String>>[
                      for (final quota in controller.quotas)
                        SelectOption<String>(
                          value: quota.id,
                          label:
                              '${quota.quotaNo} · ${controller.participantLabel(quota.participantId)} · ${enumLabel(quota.state)}',
                        ),
                    ],
                    enabled: !_loading,
                    prefixIcon: const Icon(
                      Icons.person_outline_rounded,
                      size: 18,
                    ),
                    onChanged: (value) {
                      if (value == null) return;
                      _loadQuota(value);
                    },
                  ),
                if (controller.listsError != null) ...<Widget>[
                  const SizedBox(height: 10),
                  InlineBanner(
                    tone: BannerTone.warning,
                    message: context.s(
                      'Plan listesi yenilenemedi. Bağlantıyı kontrol edip listeyi yenileyin.',
                      'Plan list could not be refreshed. Check the connection and refresh the list.',
                    ),
                  ),
                ],
              ],
            ),
          ),
          if (_loading && _quota == null) ...<Widget>[
            const SizedBox(height: 16),
            const Center(child: InlineSpinner(size: 22)),
          ],
          if (_error != null) ...<Widget>[
            const SizedBox(height: 16),
            ApiErrorPanel(
              error: _error!,
              onRetry: () => _loadQuota(_selectedQuotaId),
            ),
          ],
          if (_quota == null && _error == null && !_loading) ...<Widget>[
            const SizedBox(height: 16),
            EmptyState(
              icon: Icons.person_search_rounded,
              title: context.s('Henüz plan seçilmedi', 'No plan selected yet'),
              message: context.s(
                'Genel Bakış ekranından tek tıkla demo havuzu oluşturabilir veya operatör panelinden yeni bir katılımcı planı açabilirsiniz.',
                'Create the demo pool in one click from Overview or open a new member plan from the operator panel.',
              ),
            ),
          ],
          if (_quota != null) ...<Widget>[
            const SizedBox(height: 16),
            _PlanCard(
              controller: controller,
              quota: _quota!,
              schedules: _schedules,
            ),
            if (_pool != null) ...<Widget>[
              const SizedBox(height: 16),
              _PoolCard(pool: _pool!),
            ],
            const SizedBox(height: 16),
            _ScheduleCard(
              controller: controller,
              schedules: _schedules,
              onRecordPayment: _recordPayment,
            ),
            const SizedBox(height: 16),
            _buildExitSection(controller),
          ],
        ],
      ),
    );
  }

  Widget _buildExitSection(AppController controller) {
    final exit = _exit;
    return SectionCard(
      title: context.s('Erken çıkış', 'Early exit'),
      subtitle: context.s(
        'Ödediğiniz anapara üzerinden erken çıkış planı oluşturabilirsiniz. Uygunluk, teminat ve politika kuralları sunucuda kontrol edilir.',
        'You can create an early exit plan from your paid-in principal. Eligibility, collateral, and policy rules are checked on the server.',
      ),
      child: exit != null
          ? Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                _ExitDetails(
                  exit: exit,
                  controller: controller,
                  onSettle: _settleExitInstallment,
                  settlingNo: _settlingInstallmentNo,
                ),
                if (_exitActionError != null) ...<Widget>[
                  const SizedBox(height: 12),
                  ApiErrorPanel(error: _exitActionError!),
                ],
                const SizedBox(height: 14),
                OutlinedButton.icon(
                  onPressed: () => setState(() => _exit = null),
                  icon: const Icon(Icons.refresh_rounded, size: 17),
                  label: Text(
                    context.s('Yeni talep başlat', 'Start a new request'),
                  ),
                ),
              ],
            )
          : Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Text(
                  context.s(
                    'Talebi gönderdiğinizde sunucu ödenen anaparayı, teminat durumunu ve politikayı kontrol eder. Talep kabul edilirse ödeme planı aşağıda görünür.',
                    'When you submit, the server checks your paid-in principal, collateral, and policy. If accepted, the payment plan appears below.',
                  ),
                  style: Theme.of(context).textTheme.bodySmall,
                ),
                const SizedBox(height: 14),
                if ((_quota?.paidAmount.amount ?? 0) <= 0) ...<Widget>[
                  InlineBanner(
                    tone: BannerTone.warning,
                    message: context.s(
                      'Erken çıkış talebi için önce en az bir taksit tahsil edilmelidir. Operatör panelinden “Tahsilat kaydet” ile ödeme kaydedin.',
                      'At least one installment must be collected before an early exit request. Record a payment with “Record payment” from the operator panel.',
                    ),
                  ),
                  const SizedBox(height: 12),
                ],
                FilledButton.icon(
                  onPressed:
                      controller.api == null ||
                          (_quota?.paidAmount.amount ?? 0) <= 0
                      ? null
                      : _openExitDialog,
                  icon: const Icon(Icons.logout_rounded, size: 18),
                  label: Text(
                    context.s(
                      'Erken çıkış talebi oluştur',
                      'Create early exit request',
                    ),
                  ),
                ),
              ],
            ),
    );
  }
}

class _PlanCard extends StatelessWidget {
  const _PlanCard({
    required this.controller,
    required this.quota,
    required this.schedules,
  });

  final AppController controller;
  final QuotaInfo quota;
  final List<ScheduleInfo> schedules;

  @override
  Widget build(BuildContext context) {
    final participant = controller.participantLabel(quota.participantId);
    final paidCount = schedules.where((item) => item.status == 'PAID').length;
    final remainingCount = math.max(0, quota.installmentCount - paidCount);
    ScheduleInfo? next;
    for (final item in schedules) {
      if (item.status == 'PLANNED' || item.status == 'DUE') {
        next = item;
        break;
      }
    }
    final remainingInstallment = quota.targetAmount.copyWith(
      amount: math.max(0, quota.targetAmount.amount - quota.paidAmount.amount),
    );
    final remainingFee = quota.participationFeeTotal.copyWith(
      amount: math.max(
        0,
        quota.participationFeeTotal.amount - quota.feePaidAmount.amount,
      ),
    );
    final totalCost = quota.targetAmount.copyWith(
      amount: quota.targetAmount.amount + quota.participationFeeTotal.amount,
    );
    final nextPayment = next == null
        ? context.s('Tamamlandı', 'Completed')
        : context.s(
            '${formatDateOnly(next.dueOn)} · ${formatMoney(next.totalAmount)}',
            '${formatDateOnly(next.dueOn)} · ${formatMoney(next.totalAmount)}',
          );
    return SectionCard(
      title: '$participant · ${quota.quotaNo}',
      subtitle: context.s('Plan özeti', 'Plan summary'),
      trailing: StatusChip(label: quota.state),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (quota.paidAmount.amount == 0) ...<Widget>[
            InlineBanner(
              icon: Icons.info_outline_rounded,
              message: context.s(
                'Henüz tahsilat kaydı yok. Operatör “Tahsilat kaydet” ile ödeme kaydettiğinde ödenen tutar burada güncellenir. Ödeme kanalı bağlı değil; tahsilatlar demo olarak manuel kaydedilir.',
                'No payment recorded yet. The paid amount updates here when an operator records a payment with “Record payment”. No payment channel is connected; collections are recorded manually for the demo.',
              ),
            ),
            const SizedBox(height: 12),
          ],
          InfoGrid(
            entries: <InfoEntry>[
              InfoEntry(
                context.s('Hedef tutar', 'Target amount'),
                formatMoney(quota.targetAmount),
              ),
              InfoEntry(
                context.s('Ödenen taksit', 'Paid installments'),
                formatMoney(quota.paidAmount),
              ),
              InfoEntry(
                context.s('Kalan taksit borcu', 'Remaining installment debt'),
                formatMoney(remainingInstallment),
              ),
              InfoEntry(
                context.s('Aylık taksit', 'Monthly installment'),
                formatMoney(quota.installmentAmount),
              ),
              InfoEntry(
                context.s('Toplam katılım payı', 'Total participation fee'),
                formatMoney(quota.participationFeeTotal),
              ),
              InfoEntry(
                context.s(
                  'Tahsil edilen katılım payı',
                  'Collected participation fee',
                ),
                formatMoney(quota.feePaidAmount),
              ),
              InfoEntry(
                context.s(
                  'Kalan katılım payı',
                  'Outstanding participation fee',
                ),
                formatMoney(remainingFee),
              ),
              InfoEntry(
                context.s('Toplam maliyet', 'Total cost'),
                formatMoney(totalCost),
              ),
              InfoEntry(
                context.s('Kalan taksit', 'Remaining installments'),
                context.s(
                  '$remainingCount / ${quota.installmentCount}',
                  '$remainingCount / ${quota.installmentCount}',
                ),
              ),
              InfoEntry(
                context.s('Sıradaki ödeme', 'Next payment'),
                nextPayment,
              ),
              InfoEntry(
                context.s('Teslimat yöntemi', 'Delivery method'),
                enumLabel(quota.deliveryStrategy),
              ),
              InfoEntry(context.s('Katılımcı', 'Member'), participant),
            ],
          ),
        ],
      ),
    );
  }
}

class _PoolCard extends StatelessWidget {
  const _PoolCard({required this.pool});

  final PoolInfo pool;

  @override
  Widget build(BuildContext context) {
    return SectionCard(
      title: context.s('Havuz: ${pool.name}', 'Pool: ${pool.name}'),
      subtitle: pool.code,
      trailing: StatusChip(label: pool.status),
      child: InfoGrid(
        entries: <InfoEntry>[
          InfoEntry(
            context.s('Teslimat yöntemi', 'Delivery method'),
            enumLabel(pool.deliveryStrategy),
          ),
          InfoEntry(
            context.s('Başlangıç', 'Start'),
            formatDateOnly(pool.startsOn),
          ),
          InfoEntry(context.s('Bitiş', 'End'), formatDateOnly(pool.endsOn)),
        ],
      ),
    );
  }
}

class _ScheduleCard extends StatelessWidget {
  const _ScheduleCard({
    required this.controller,
    required this.schedules,
    required this.onRecordPayment,
  });

  final AppController controller;
  final List<ScheduleInfo> schedules;
  final ValueChanged<ScheduleInfo> onRecordPayment;

  @override
  Widget build(BuildContext context) {
    final canPay = controller.allows(Role.operator);
    return SectionCard(
      title: context.s(
        'Taksit planı ve ödemeler',
        'Installment plan and payments',
      ),
      subtitle: context.s(
        'Her taksitte taksit tutarı ve katılım payı ayrı görünür. Ödeme kanalı bağlı değil; operatörler tahsilatı manuel kaydeder.',
        'Installment amount and participation fee are shown separately for each period. No payment channel is connected; operators record collections manually.',
      ),
      trailing: StatusChip(
        label: 'PLANNED',
        display: context.s(
          '${schedules.length} taksit',
          '${schedules.length} installments',
        ),
      ),
      child: schedules.isEmpty
          ? EmptyState(
              icon: Icons.event_note_outlined,
              title: context.s('Taksit satırı yok', 'No installments'),
              message: context.s(
                'Bu plan için taksit planı bulunamadı.',
                'No installment schedule was found for this plan.',
              ),
            )
          : SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: ConstrainedBox(
                constraints: BoxConstraints(minWidth: canPay ? 980 : 840),
                child: DataTable(
                  headingRowHeight: 38,
                  dataRowMinHeight: 42,
                  dataRowMaxHeight: 48,
                  columnSpacing: 24,
                  columns: <DataColumn>[
                    DataColumn(label: Text(context.s('Taksit', 'Period'))),
                    DataColumn(label: Text(context.s('Vade', 'Due date'))),
                    DataColumn(
                      label: Text(context.s('Taksit tutarı', 'Installment')),
                    ),
                    DataColumn(
                      label: Text(
                        context.s('Katılım payı', 'Participation fee'),
                      ),
                    ),
                    DataColumn(
                      label: Text(context.s('Toplam ödeme', 'Total payment')),
                    ),
                    DataColumn(label: Text(context.s('Durum', 'Status'))),
                    DataColumn(
                      label: Text(context.s('Ödeme zamanı', 'Paid at')),
                    ),
                    if (canPay)
                      DataColumn(label: Text(context.s('İşlem', 'Action'))),
                  ],
                  rows: <DataRow>[
                    for (final row in schedules)
                      DataRow(
                        cells: <DataCell>[
                          DataCell(Text('#${row.periodNo}')),
                          DataCell(Text(formatDateOnly(row.dueOn))),
                          DataCell(Text(formatMoney(row.amount))),
                          DataCell(Text(formatMoney(row.feeAmount))),
                          DataCell(Text(formatMoney(row.totalAmount))),
                          DataCell(StatusChip(label: row.status)),
                          DataCell(Text(formatTimestamp(row.paidAt))),
                          if (canPay)
                            DataCell(
                              row.status == 'PLANNED' || row.status == 'DUE'
                                  ? TextButton.icon(
                                      onPressed: () => onRecordPayment(row),
                                      icon: const Icon(
                                        Icons.payments_outlined,
                                        size: 16,
                                      ),
                                      label: Text(
                                        context.s(
                                          'Tahsilat kaydet',
                                          'Record payment',
                                        ),
                                      ),
                                    )
                                  : const SizedBox.shrink(),
                            ),
                        ],
                      ),
                  ],
                ),
              ),
            ),
    );
  }
}

class _ExitDetails extends StatelessWidget {
  const _ExitDetails({
    required this.exit,
    required this.controller,
    required this.onSettle,
    required this.settlingNo,
  });

  final QuotaExitInfo exit;
  final AppController controller;
  final ValueChanged<ExitInstallmentInfo> onSettle;
  final int? settlingNo;

  @override
  Widget build(BuildContext context) {
    final canSettle = controller.allows(Role.operator);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        Row(
          children: <Widget>[
            Expanded(
              child: Text(
                context.s('Erken çıkış planı', 'Early exit plan'),
                style: Theme.of(context).textTheme.titleMedium,
              ),
            ),
            StatusChip(label: exit.state),
          ],
        ),
        const SizedBox(height: 14),
        InfoGrid(
          entries: <InfoEntry>[
            InfoEntry(
              context.s('Ödeme şekli', 'Payment type'),
              enumLabel(exit.settlementMode),
            ),
            InfoEntry(
              context.s('Tetikleyici', 'Trigger'),
              enumLabel(exit.installmentTrigger),
            ),
            InfoEntry(
              context.s('En fazla taksit', 'Max installments'),
              '${exit.maxMonths}',
            ),
            InfoEntry(
              context.s('Anapara', 'Principal'),
              formatMoney(exit.principalBase),
            ),
            InfoEntry(
              context.s('Kesinti', 'Withheld'),
              formatMoney(exit.withheldAmount),
            ),
            InfoEntry(
              context.s('Ödenecek tutar', 'Payable amount'),
              formatMoney(exit.settlementAmount),
            ),
            InfoEntry(
              context.s('Şimdiye kadar ödenen', 'Paid so far'),
              formatMoney(exit.paidAmount),
            ),
            InfoEntry(
              context.s('Oluşturma', 'Created at'),
              formatTimestamp(exit.createdAt),
            ),
          ],
        ),
        if (exit.installments.isNotEmpty) ...<Widget>[
          const SizedBox(height: 16),
          const Divider(),
          const SizedBox(height: 12),
          SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            child: ConstrainedBox(
              constraints: BoxConstraints(minWidth: canSettle ? 700 : 520),
              child: DataTable(
                headingRowHeight: 38,
                dataRowMinHeight: 42,
                dataRowMaxHeight: 48,
                columnSpacing: 22,
                columns: <DataColumn>[
                  DataColumn(label: Text(context.s('No', 'No'))),
                  DataColumn(label: Text(context.s('Tutar', 'Amount'))),
                  DataColumn(label: Text(context.s('Vade', 'Due date'))),
                  DataColumn(label: Text(context.s('Durum', 'Status'))),
                  DataColumn(label: Text(context.s('Ödeme zamanı', 'Paid at'))),
                  if (canSettle)
                    DataColumn(label: Text(context.s('İşlem', 'Action'))),
                ],
                rows: <DataRow>[
                  for (final item in exit.installments)
                    DataRow(
                      cells: <DataCell>[
                        DataCell(Text('${item.installmentNo}')),
                        DataCell(Text(formatMoney(item.amount))),
                        DataCell(Text(formatDateOnly(item.dueOn))),
                        DataCell(StatusChip(label: item.status)),
                        DataCell(Text(formatTimestamp(item.paidAt))),
                        if (canSettle)
                          DataCell(
                            item.status == 'INSTALLMENT_STATUS_PLANNED' ||
                                    item.status == 'INSTALLMENT_STATUS_DUE' ||
                                    item.status == 'PLANNED' ||
                                    item.status == 'DUE'
                                ? TextButton.icon(
                                    onPressed: settlingNo == null
                                        ? () => onSettle(item)
                                        : null,
                                    icon: settlingNo == item.installmentNo
                                        ? const InlineSpinner(size: 14)
                                        : const Icon(
                                            Icons.payments_outlined,
                                            size: 16,
                                          ),
                                    label: Text(
                                      context.s(
                                        'Taksiti öde',
                                        'Pay installment',
                                      ),
                                    ),
                                  )
                                : const SizedBox.shrink(),
                          ),
                      ],
                    ),
                ],
              ),
            ),
          ),
        ] else ...<Widget>[
          const SizedBox(height: 12),
          Text(
            context.s(
              'Tek seferde ödeme planlarında taksit satırı oluşmaz.',
              'Lump-sum plans do not create installment rows.',
            ),
            style: Theme.of(context).textTheme.bodySmall,
          ),
        ],
      ],
    );
  }
}

class _EarlyExitDialog extends StatefulWidget {
  const _EarlyExitDialog({required this.api, required this.quota});

  final ApiClient api;
  final QuotaInfo quota;

  @override
  State<_EarlyExitDialog> createState() => _EarlyExitDialogState();
}

class _EarlyExitDialogState extends State<_EarlyExitDialog> {
  static const _lumpSum = 'SETTLEMENT_MODE_LUMP_SUM';
  static const _installments = 'SETTLEMENT_MODE_INSTALLMENTS';

  late String _settlementMode;
  late String _trigger;
  late final TextEditingController _maxMonthsController;
  late final TextEditingController _principalController;
  late final TextEditingController _withheldController;
  late final TextEditingController _settlementController;
  bool _submitting = false;
  Object? _error;

  @override
  void initState() {
    super.initState();
    final quota = widget.quota;
    final scale = quota.paidAmount.scale;
    _settlementMode = _installments;
    _trigger = 'INSTALLMENT_TRIGGER_FIXED_DATE';
    _maxMonthsController = TextEditingController(text: '1');
    _principalController = TextEditingController(
      text: majorInputFromMoney(quota.paidAmount),
    );
    _withheldController = TextEditingController(
      text: majorInputFromMoney(
        Money(currency: quota.paidAmount.currency, amount: 0, scale: scale),
      ),
    );
    _settlementController = TextEditingController(
      text: majorInputFromMoney(quota.paidAmount),
    );
  }

  @override
  void dispose() {
    _maxMonthsController.dispose();
    _principalController.dispose();
    _withheldController.dispose();
    _settlementController.dispose();
    super.dispose();
  }

  int get _scale => widget.quota.paidAmount.scale;
  String get _currency => widget.quota.paidAmount.currency;

  void _recalculateSettlement() {
    try {
      final principal = parseMajorToMinor(_principalController.text, _scale);
      final withheld = parseMajorToMinor(_withheldController.text, _scale);
      if (withheld > principal) return;
      _settlementController.text = majorInputFromMoney(
        Money(currency: _currency, amount: principal - withheld, scale: _scale),
      );
    } on FormatException {
      // Keep the current settlement text while the fields are incomplete.
    }
  }

  Future<void> _submit() async {
    final principal = _tryParse(_principalController.text);
    final withheld = _tryParse(_withheldController.text);
    final settlement = _tryParse(_settlementController.text);
    if (principal == null || withheld == null || settlement == null) {
      setState(
        () => _error = ApiException(
          statusCode: null,
          code: 'REQUEST_VALIDATION_FAILED',
          message: context.s(
            'Geçerli tutarlar girin. Örnek: 5000,00 veya 5000.00 (en fazla $_scale ondalık basamak).',
            'Enter valid amounts, for example 5000.00 (at most $_scale decimal places).',
          ),
        ),
      );
      return;
    }
    final policyVersion = widget.quota.policyVersion;
    final isInstallments = _settlementMode == _installments;
    var maxMonths = 0;
    if (isInstallments) {
      maxMonths = int.tryParse(_maxMonthsController.text.trim()) ?? 0;
      if (maxMonths <= 0) {
        setState(
          () => _error = ApiException(
            statusCode: null,
            code: 'REQUEST_VALIDATION_FAILED',
            message: context.s(
              'Taksitli plan için en fazla taksit sayısı pozitif olmalıdır.',
              'Maximum installment count must be positive for an installment plan.',
            ),
          ),
        );
        return;
      }
    }
    setState(() {
      _submitting = true;
      _error = null;
    });
    try {
      final exit = await widget.api.requestExit(
        quotaId: widget.quota.id,
        settlementMode: _settlementMode,
        installmentTrigger: isInstallments ? _trigger : '',
        maxMonths: maxMonths,
        principalBase: Money(
          currency: _currency,
          amount: principal,
          scale: _scale,
        ),
        withheldAmount: Money(
          currency: _currency,
          amount: withheld,
          scale: _scale,
        ),
        settlementAmount: Money(
          currency: _currency,
          amount: settlement,
          scale: _scale,
        ),
        policyVersion: policyVersion,
      );
      if (!mounted) return;
      Navigator.of(context).pop(exit);
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _error = error;
        _submitting = false;
      });
    }
  }

  int? _tryParse(String value) {
    try {
      return parseMajorToMinor(value, _scale);
    } on FormatException {
      return null;
    }
  }

  @override
  Widget build(BuildContext context) {
    final isInstallments = _settlementMode == _installments;
    final quota = widget.quota;
    return AlertDialog(
      title: Text(
        context.s(
          'Erken çıkış talebi · ${quota.quotaNo}',
          'Early exit request · ${quota.quotaNo}',
        ),
      ),
      content: SizedBox(
        width: 560,
        child: SingleChildScrollView(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              InlineBanner(
                message: context.s(
                  'Ödenen anapara: ${formatMoney(quota.paidAmount)}. Kesinti + ödenecek tutar, anaparaya eşit olmalıdır.',
                  'Paid-in principal: ${formatMoney(quota.paidAmount)}. Withheld amount + payable amount must equal the principal.',
                ),
              ),
              const SizedBox(height: 14),
              DropdownButtonFormField<String>(
                isExpanded: true,
                initialValue: _settlementMode,
                decoration: InputDecoration(
                  labelText: context.s('Ödeme şekli', 'Payment type'),
                ),
                items: <DropdownMenuItem<String>>[
                  DropdownMenuItem(
                    value: _lumpSum,
                    child: Text(context.s('Tek seferde', 'Lump sum')),
                  ),
                  DropdownMenuItem(
                    value: _installments,
                    child: Text(context.s('Taksitle', 'Installments')),
                  ),
                ],
                onChanged: _submitting
                    ? null
                    : (value) {
                        if (value != null) {
                          setState(() => _settlementMode = value);
                        }
                      },
              ),
              const SizedBox(height: 12),
              Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Expanded(
                    child: DropdownButtonFormField<String>(
                      isExpanded: true,
                      initialValue: _trigger,
                      decoration: InputDecoration(
                        labelText: context.s(
                          'Taksit tetikleyicisi',
                          'Installment trigger',
                        ),
                        enabled: isInstallments,
                      ),
                      items: <DropdownMenuItem<String>>[
                        DropdownMenuItem(
                          value: 'INSTALLMENT_TRIGGER_FIXED_DATE',
                          child: Text(context.s('Takvim tarihi', 'Fixed date')),
                        ),
                        DropdownMenuItem(
                          value: 'INSTALLMENT_TRIGGER_LIQUIDITY_TRIGGERED',
                          child: Text(
                            context.s(
                              'Likiditeye bağlı',
                              'Liquidity triggered',
                            ),
                          ),
                        ),
                        DropdownMenuItem(
                          value: 'INSTALLMENT_TRIGGER_HYBRID',
                          child: Text(context.s('Karma', 'Hybrid')),
                        ),
                      ],
                      onChanged: !isInstallments || _submitting
                          ? null
                          : (value) {
                              if (value != null) {
                                setState(() => _trigger = value);
                              }
                            },
                    ),
                  ),
                  const SizedBox(width: 12),
                  SizedBox(
                    width: 150,
                    child: TextField(
                      controller: _maxMonthsController,
                      enabled: isInstallments && !_submitting,
                      keyboardType: TextInputType.number,
                      decoration: InputDecoration(
                        labelText: context.s(
                          'En fazla taksit',
                          'Max installments',
                        ),
                      ),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 12),
              Row(
                children: <Widget>[
                  Expanded(
                    child: TextField(
                      controller: _principalController,
                      enabled: !_submitting,
                      keyboardType: const TextInputType.numberWithOptions(
                        decimal: true,
                      ),
                      decoration: InputDecoration(
                        labelText: context.s('Anapara', 'Principal'),
                        helperText: context.s(
                          'Ödenen tutar (örn. 5000,00)',
                          'Paid amount (e.g. 5000.00)',
                        ),
                        suffixText: _currency,
                      ),
                      onChanged: (_) => _recalculateSettlement(),
                    ),
                  ),
                  const SizedBox(width: 12),
                  Expanded(
                    child: TextField(
                      controller: _withheldController,
                      enabled: !_submitting,
                      keyboardType: const TextInputType.numberWithOptions(
                        decimal: true,
                      ),
                      decoration: InputDecoration(
                        labelText: context.s('Kesinti', 'Withheld'),
                        suffixText: _currency,
                      ),
                      onChanged: (_) => _recalculateSettlement(),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 12),
              TextField(
                controller: _settlementController,
                enabled: !_submitting,
                keyboardType: const TextInputType.numberWithOptions(
                  decimal: true,
                ),
                decoration: InputDecoration(
                  labelText: context.s('Ödenecek tutar', 'Payable amount'),
                  suffixText: _currency,
                ),
              ),
              if (_error != null) ...<Widget>[
                const SizedBox(height: 14),
                ApiErrorPanel(error: _error!),
              ],
            ],
          ),
        ),
      ),
      actions: <Widget>[
        TextButton(
          onPressed: _submitting ? null : () => Navigator.of(context).pop(),
          child: Text(context.s('Vazgeç', 'Cancel')),
        ),
        FilledButton(
          onPressed: _submitting ? null : _submit,
          child: _submitting
              ? BusyLabel(label: context.s('Gönderiliyor', 'Submitting'))
              : Text(context.s('Talebi gönder', 'Submit request')),
        ),
      ],
    );
  }
}

class _PaymentDialog extends StatefulWidget {
  const _PaymentDialog({
    required this.api,
    required this.quota,
    required this.schedule,
  });

  final ApiClient api;
  final QuotaInfo quota;
  final ScheduleInfo schedule;

  @override
  State<_PaymentDialog> createState() => _PaymentDialogState();
}

class _PaymentDialogState extends State<_PaymentDialog> {
  final _referenceController = TextEditingController();
  bool _submitting = false;
  Object? _error;

  @override
  void dispose() {
    _referenceController.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    setState(() {
      _submitting = true;
      _error = null;
    });
    try {
      final result = await widget.api.recordQuotaPayment(
        quotaId: widget.quota.id,
        periodNo: widget.schedule.periodNo,
        reference: _referenceController.text.trim(),
      );
      if (!mounted) return;
      Navigator.of(context).pop(result);
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _error = error;
        _submitting = false;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final quota = widget.quota;
    final schedule = widget.schedule;
    return AlertDialog(
      title: Text(
        context.s(
          'Tahsilat kaydet · ${quota.quotaNo}',
          'Record payment · ${quota.quotaNo}',
        ),
      ),
      content: SizedBox(
        width: 480,
        child: SingleChildScrollView(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              InlineBanner(
                message: context.s(
                  '${schedule.periodNo}. taksit · taksit ${formatMoney(schedule.amount)} + katılım payı ${formatMoney(schedule.feeAmount)} = ${formatMoney(schedule.totalAmount)} · vade ${formatDateOnly(schedule.dueOn)}. Kayıt taksiti ödendi yapar, katılım payını gelir olarak ayırır ve muhasebe kaydı oluşturur. Ödeme kanalı bağlı değil; bu manuel bir demo tahsilatıdır.',
                  'Period ${schedule.periodNo} · installment ${formatMoney(schedule.amount)} + participation fee ${formatMoney(schedule.feeAmount)} = ${formatMoney(schedule.totalAmount)} · due ${formatDateOnly(schedule.dueOn)}. Recording marks the installment paid, posts the participation fee to revenue, and creates a ledger entry. No payment channel is connected; this is a manual demo collection.',
                ),
              ),
              const SizedBox(height: 14),
              TextField(
                controller: _referenceController,
                enabled: !_submitting,
                decoration: InputDecoration(
                  labelText: context.s(
                    'Banka makbuz / referans (isteğe bağlı)',
                    'Bank receipt / reference (optional)',
                  ),
                  hintText: context.s(
                    'Örn. BANK-2026-001',
                    'e.g. BANK-2026-001',
                  ),
                ),
              ),
              if (_error != null) ...<Widget>[
                const SizedBox(height: 14),
                ApiErrorPanel(error: _error!),
              ],
            ],
          ),
        ),
      ),
      actions: <Widget>[
        TextButton(
          onPressed: _submitting ? null : () => Navigator.of(context).pop(),
          child: Text(context.s('Vazgeç', 'Cancel')),
        ),
        FilledButton(
          onPressed: _submitting ? null : _submit,
          child: _submitting
              ? BusyLabel(label: context.s('Kaydediliyor', 'Saving'))
              : Text(context.s('Tahsilatı kaydet', 'Record payment')),
        ),
      ],
    );
  }
}
