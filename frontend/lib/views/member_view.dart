import 'package:material_ui/material_ui.dart';

import '../core/api_client.dart';
import '../core/api_exception.dart';
import '../core/formatting.dart';
import '../core/jwt.dart';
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
  late final TextEditingController _quotaIdController;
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
    _quotaIdController = TextEditingController(text: initialId);
    if (initialId.trim().isNotEmpty) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) _loadQuota(initialId);
      });
    }
  }

  @override
  void dispose() {
    _quotaIdController.dispose();
    super.dispose();
  }

  Future<void> _loadQuota([
    String? explicitId,
    bool preserveExit = false,
  ]) async {
    final quotaId = (explicitId ?? _quotaIdController.text).trim();
    _quotaIdController.text = quotaId;
    if (quotaId.isEmpty) {
      setState(
        () => _error = const ApiException(
          statusCode: null,
          code: 'REQUEST_VALIDATION_FAILED',
          message: 'Bir kota seçin veya kota kimliğini girin.',
        ),
      );
      return;
    }
    final api = widget.controller.api;
    if (api == null) return;
    setState(() {
      _loading = true;
      _error = null;
      _exitActionError = null;
      if (!preserveExit) _exit = null;
    });
    try {
      final quota = await api.getQuota(quotaId);
      final pool = await api.getPool(quota.poolId);
      final schedules = await api.listSchedules(quotaId);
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
      'Tahsilat kaydedildi: ${formatMoney(result.payment.totalAmount)} '
      '(taksit ${formatMoney(result.payment.amount)} + katılım payı ${formatMoney(result.payment.feeAmount)})',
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
        'Erken çıkış taksidi kaydedildi: ${formatMoney(installment.amount)}',
      );
      if (quota != null) {
        await _loadQuota(quota.id, true);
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
        _quotaIdController.text.trim().isEmpty &&
        controller.quotas.isNotEmpty) {
      final firstId = controller.quotas.first.id;
      _quotaIdController.text = firstId;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && _quota == null) _loadQuota(firstId);
      });
    }
    return RoleGate(
      controller: controller,
      requiredRole: Role.member,
      featureName: 'Katılımcı görünümü',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          const PageHeader(
            eyebrow: 'Katılımcı alanı',
            title: 'Katılımcı görünümü',
            description: 'Kotanızı seçin; havuz bilgisini, taksit planınızı ve ödeme durumunuzu görün. Erken çıkış talebi oluştururken tüm kararlar ve nedenleri API’den gelir.',
          ),
          const SizedBox(height: 20),
          SectionCard(
            title: 'Kota seçin',
            subtitle: 'Sunucudaki kayıtlı kotalardan birini seçin. Farklı bir kota için gelişmiş bölümden kimliğini girebilirsiniz.',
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
                if (controller.quotas.isEmpty)
                  const InlineBanner(
                    icon: Icons.info_outline_rounded,
                    message: 'Henüz kayıtlı kota yok. Operatör görünümünden kota oluşturun veya Genel Bakış’tan demo havuzunu başlatın.',
                  )
                else
                  SelectField<String>(
                    label: 'Kayıtlı kota',
                    value: _quota?.id ?? _quotaIdController.text.trim(),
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
                      _quotaIdController.text = value;
                      _loadQuota(value);
                    },
                  ),
                if (controller.listsError != null) ...<Widget>[
                  const SizedBox(height: 10),
                  InlineBanner(
                    tone: BannerTone.warning,
                    message: 'Kota listesi yenilenemedi. Gelişmiş bölümden kimlikle yükleyebilirsiniz.',
                  ),
                ],
                const SizedBox(height: 12),
                Theme(
                  data: Theme.of(context)
                      .copyWith(dividerColor: Colors.transparent),
                  child: ExpansionTile(
                    tilePadding: EdgeInsets.zero,
                    childrenPadding: const EdgeInsets.only(top: 8),
                    initiallyExpanded: controller.quotas.isEmpty,
                    title: const Text(
                      'Gelişmiş: kota kimliği ile yükle',
                      style: TextStyle(
                        fontSize: 13,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                    children: <Widget>[
                      Row(
                        crossAxisAlignment: CrossAxisAlignment.end,
                        children: <Widget>[
                          Expanded(
                            child: TextField(
                              controller: _quotaIdController,
                              enabled: !_loading,
                              decoration: const InputDecoration(
                                labelText: 'Kota kimliği (UUID)',
                                hintText:
                                    '00000000-0000-0000-0000-000000000000',
                                prefixIcon: Icon(
                                  Icons.fingerprint_rounded,
                                  size: 18,
                                ),
                              ),
                              onSubmitted: (_) => _loadQuota(),
                            ),
                          ),
                          const SizedBox(width: 10),
                          FilledButton.icon(
                            onPressed: _loading ? null : () => _loadQuota(),
                            icon: _loading
                                ? const InlineSpinner(size: 16)
                                : const Icon(Icons.search_rounded, size: 18),
                            label: Text(
                              _loading ? 'Yükleniyor' : 'Kotayı yükle',
                            ),
                          ),
                        ],
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
          if (_error != null) ...<Widget>[
            const SizedBox(height: 16),
            ApiErrorPanel(error: _error!, onRetry: () => _loadQuota()),
          ],
          if (_quota == null && _error == null && !_loading) ...<Widget>[
            const SizedBox(height: 16),
            const EmptyState(
              icon: Icons.person_search_rounded,
              title: 'Henüz kota seçilmedi',
              message: 'Genel Bakış ekranından tek tıkla demo havuzu oluşturabilir veya Operatör görünümünden yeni bir katılımcı kotası açabilirsiniz. Oluşturduğunuz kotalar burada seçilebilir hale gelir.',
            ),
          ],
          if (_quota != null) ...<Widget>[
            const SizedBox(height: 16),
            _QuotaCard(controller: controller, quota: _quota!),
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
      title: 'Erken çıkış',
      subtitle: 'Erken çıkışta ödenen anapara üzerinden bir ödeme planı hazırlanır. Uygunluk, teminat ve politika kurallarını API kontrol eder; bu ekran kural taklit etmez.',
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
                  label: const Text('Yeni talep başlat'),
                ),
              ],
            )
          : Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Text(
                  'Talebi gönderdiğinizde sunucu ödenen anaparayı, teminat durumunu ve politikayı kontrol eder. Talep kabul edilirse ödeme planı ve karar nedeni aşağıda görünür.',
                  style: Theme.of(context).textTheme.bodySmall,
                ),
                const SizedBox(height: 14),
                if ((_quota?.paidAmount.amount ?? 0) <= 0) ...<Widget>[
                  const InlineBanner(
                    tone: BannerTone.warning,
                    message: 'Erken çıkış talebi için önce en az bir taksit tahsil edilmelidir. Operatör görünümünde taksit planından “Tahsilat kaydet” ile ödeme kaydedin.',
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
                  label: const Text('Erken çıkış talebi oluştur'),
                ),
              ],
            ),
    );
  }
}

class _QuotaCard extends StatelessWidget {
  const _QuotaCard({required this.controller, required this.quota});

  final AppController controller;
  final QuotaInfo quota;

  @override
  Widget build(BuildContext context) {
    final participant = controller.participantLabel(quota.participantId);
    return SectionCard(
      title: '$participant · ${quota.quotaNo}',
      subtitle: 'Kota bilgileri',
      trailing: StatusChip(label: quota.state),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (quota.paidAmount.amount == 0) ...<Widget>[
            const InlineBanner(
              icon: Icons.info_outline_rounded,
              message: 'Henüz tahsilat kaydı yok. Operatör görünümünde taksit planından “Tahsilat kaydet” ile ödeme kaydedildiğinde ödenen tutar burada güncellenir.',
            ),
            const SizedBox(height: 12),
          ],
          InfoGrid(
            entries: <InfoEntry>[
              InfoEntry('Hedef tutar', formatMoney(quota.targetAmount)),
              InfoEntry('Ödenen tutar', formatMoney(quota.paidAmount)),
              InfoEntry('Aylık taksit', formatMoney(quota.installmentAmount)),
              InfoEntry(
                'Toplam katılım payı',
                formatMoney(quota.participationFeeTotal),
              ),
              InfoEntry(
                'Tahsil edilen katılım payı',
                formatMoney(quota.feePaidAmount),
              ),
              InfoEntry(
                'Kalan katılım payı',
                formatMoney(
                  quota.participationFeeTotal.copyWith(
                    amount:
                        quota.participationFeeTotal.amount -
                        quota.feePaidAmount.amount,
                  ),
                ),
              ),
              InfoEntry(
                'Toplam maliyet',
                formatMoney(
                  quota.targetAmount.copyWith(
                    amount:
                        quota.targetAmount.amount +
                        quota.participationFeeTotal.amount,
                  ),
                ),
              ),
              InfoEntry('Taksit sayısı', '${quota.installmentCount}'),
              InfoEntry('Hedef dönem', '${quota.targetPeriod}'),
              InfoEntry('Teslimat yöntemi', enumLabel(quota.deliveryStrategy)),
              InfoEntry('Politika sürümü', quota.policyVersion),
              InfoEntry('Katılımcı', participant),
              InfoEntry(
                'Kota kimliği',
                CodeBadge(
                  value: quota.id,
                  copyable: true,
                  label: 'Kota',
                  copyLabel: 'Kota kimliği',
                ),
              ),
              InfoEntry('Son güncelleme', formatTimestamp(quota.updatedAt)),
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
      title: 'Havuz: ${pool.name}',
      subtitle: pool.code,
      trailing: StatusChip(label: pool.status),
      child: InfoGrid(
        entries: <InfoEntry>[
          InfoEntry('Para birimi', '${pool.currency} · ${pool.scale} basamak'),
          InfoEntry('Teslimat yöntemi', enumLabel(pool.deliveryStrategy)),
          InfoEntry('Politika sürümü', pool.policyVersion),
          InfoEntry('Başlangıç', formatDateOnly(pool.startsOn)),
          InfoEntry('Bitiş', formatDateOnly(pool.endsOn)),
          InfoEntry(
            'Havuz kimliği',
            CodeBadge(
              value: pool.id,
              copyable: true,
              label: 'Havuz',
              copyLabel: 'Havuz kimliği',
            ),
          ),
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
      title: 'Taksit planı ve ödemeler',
      subtitle: 'Taksitlerin vadesi, tutarı ve ödeme durumu. Operatörler PLANNED veya DUE taksitler için tahsilat kaydedebilir.',
      trailing: StatusChip(
        label: 'PLANNED',
        display: '${schedules.length} taksit',
      ),
      child: schedules.isEmpty
          ? const EmptyState(
              icon: Icons.event_note_outlined,
              title: 'Taksit satırı yok',
              message: 'API bu kota için boş bir taksit planı döndürdü.',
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
                    const DataColumn(label: Text('Taksit')),
                    const DataColumn(label: Text('Vade')),
                    const DataColumn(label: Text('Taksit tutarı')),
                    const DataColumn(label: Text('Katılım payı')),
                    const DataColumn(label: Text('Toplam ödeme')),
                    const DataColumn(label: Text('Durum')),
                    const DataColumn(label: Text('Ödeme zamanı')),
                    if (canPay) const DataColumn(label: Text('İşlem')),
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
                                      label: const Text('Tahsilat kaydet'),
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
                'Erken çıkış planı',
                style: Theme.of(context).textTheme.titleMedium,
              ),
            ),
            StatusChip(label: exit.state),
          ],
        ),
        const SizedBox(height: 10),
        ReasonRow(
          reasonCode: exit.reasonCode,
          policyVersion: exit.policyVersion,
        ),
        const SizedBox(height: 14),
        InfoGrid(
          entries: <InfoEntry>[
            InfoEntry('Ödeme şekli', enumLabel(exit.settlementMode)),
            InfoEntry('Tetikleyici', enumLabel(exit.installmentTrigger)),
            InfoEntry('En fazla taksit', '${exit.maxMonths}'),
            InfoEntry('Anapara', formatMoney(exit.principalBase)),
            InfoEntry('Kesinti', formatMoney(exit.withheldAmount)),
            InfoEntry('Ödenecek tutar', formatMoney(exit.settlementAmount)),
            InfoEntry('Şimdiye kadar ödenen', formatMoney(exit.paidAmount)),
            InfoEntry(
              'Çıkış kimliği',
              CodeBadge(
                value: exit.id,
                copyable: true,
                label: 'Çıkış',
                copyLabel: 'Çıkış kimliği',
              ),
            ),
            InfoEntry('Oluşturma', formatTimestamp(exit.createdAt)),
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
                  const DataColumn(label: Text('No')),
                  const DataColumn(label: Text('Tutar')),
                  const DataColumn(label: Text('Vade')),
                  const DataColumn(label: Text('Durum')),
                  const DataColumn(label: Text('Ödeme zamanı')),
                  if (canSettle) const DataColumn(label: Text('İşlem')),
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
                                    label: const Text('Taksiti öde'),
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
            'Tek seferde ödeme planlarında taksit satırı oluşmaz.',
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
  late final TextEditingController _policyVersionController;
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
    _policyVersionController = TextEditingController(text: quota.policyVersion);
  }

  @override
  void dispose() {
    _maxMonthsController.dispose();
    _principalController.dispose();
    _withheldController.dispose();
    _settlementController.dispose();
    _policyVersionController.dispose();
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
          message:
              'Geçerli tutarlar girin. Örnek: 5000,00 veya 5000.00 (en fazla $_scale ondalık basamak).',
        ),
      );
      return;
    }
    final policyVersion = _policyVersionController.text.trim();
    if (policyVersion.isEmpty) {
      setState(
        () => _error = const ApiException(
          statusCode: null,
          code: 'REQUEST_VALIDATION_FAILED',
          message: 'Politika sürümü gerekli.',
        ),
      );
      return;
    }
    final isInstallments = _settlementMode == _installments;
    var maxMonths = 0;
    if (isInstallments) {
      maxMonths = int.tryParse(_maxMonthsController.text.trim()) ?? 0;
      if (maxMonths <= 0) {
        setState(
          () => _error = const ApiException(
            statusCode: null,
            code: 'REQUEST_VALIDATION_FAILED',
            message:
                'Taksitli plan için en fazla taksit sayısı pozitif olmalıdır.',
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
      title: Text('Erken çıkış talebi · ${quota.quotaNo}'),
      content: SizedBox(
        width: 560,
        child: SingleChildScrollView(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              InlineBanner(
                message:
                    'Ödenen anapara: ${formatMoney(quota.paidAmount)}. Kesinti + ödenecek tutar, anaparaya eşit olmalıdır.',
              ),
              const SizedBox(height: 14),
              DropdownButtonFormField<String>(
                isExpanded: true,
                initialValue: _settlementMode,
                decoration: const InputDecoration(labelText: 'Ödeme şekli'),
                items: const <DropdownMenuItem<String>>[
                  DropdownMenuItem(value: _lumpSum, child: Text('Tek seferde')),
                  DropdownMenuItem(
                    value: _installments,
                    child: Text('Taksitle'),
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
                        labelText: 'Taksit tetikleyicisi',
                        enabled: isInstallments,
                      ),
                      items: const <DropdownMenuItem<String>>[
                        DropdownMenuItem(
                          value: 'INSTALLMENT_TRIGGER_FIXED_DATE',
                          child: Text('Takvim tarihi'),
                        ),
                        DropdownMenuItem(
                          value: 'INSTALLMENT_TRIGGER_LIQUIDITY_TRIGGERED',
                          child: Text('Likiditeye bağlı'),
                        ),
                        DropdownMenuItem(
                          value: 'INSTALLMENT_TRIGGER_HYBRID',
                          child: Text('Karma'),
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
                      decoration: const InputDecoration(
                        labelText: 'En fazla taksit',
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
                        labelText: 'Anapara',
                        helperText: 'Ödenen tutar (örn. 5000,00)',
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
                        labelText: 'Kesinti',
                        suffixText: _currency,
                      ),
                      onChanged: (_) => _recalculateSettlement(),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 12),
              Row(
                children: <Widget>[
                  Expanded(
                    child: TextField(
                      controller: _settlementController,
                      enabled: !_submitting,
                      keyboardType: const TextInputType.numberWithOptions(
                        decimal: true,
                      ),
                      decoration: InputDecoration(
                        labelText: 'Ödenecek tutar',
                        suffixText: _currency,
                      ),
                    ),
                  ),
                  const SizedBox(width: 12),
                  Expanded(
                    child: TextField(
                      controller: _policyVersionController,
                      enabled: !_submitting,
                      decoration: const InputDecoration(
                        labelText: 'Politika sürümü',
                      ),
                    ),
                  ),
                ],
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
          child: const Text('Vazgeç'),
        ),
        FilledButton(
          onPressed: _submitting ? null : _submit,
          child: _submitting
              ? const BusyLabel(label: 'Gönderiliyor')
              : const Text('Talebi gönder'),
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
  final _policyVersionController = TextEditingController();
  bool _submitting = false;
  Object? _error;

  @override
  void initState() {
    super.initState();
    _policyVersionController.text = widget.quota.policyVersion;
  }

  @override
  void dispose() {
    _referenceController.dispose();
    _policyVersionController.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    final policyVersion = _policyVersionController.text.trim();
    if (policyVersion.isEmpty) {
      setState(
        () => _error = const ApiException(
          statusCode: null,
          code: 'REQUEST_VALIDATION_FAILED',
          message: 'Politika sürümü gerekli.',
        ),
      );
      return;
    }
    setState(() {
      _submitting = true;
      _error = null;
    });
    try {
      final result = await widget.api.recordQuotaPayment(
        quotaId: widget.quota.id,
        periodNo: widget.schedule.periodNo,
        policyVersion: policyVersion,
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
      title: Text('Tahsilat kaydet · ${quota.quotaNo}'),
      content: SizedBox(
        width: 480,
        child: SingleChildScrollView(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              InlineBanner(
                message:
                    '${schedule.periodNo}. taksit · taksit ${formatMoney(schedule.amount)} + katılım payı ${formatMoney(schedule.feeAmount)} = ${formatMoney(schedule.totalAmount)} · vade ${formatDateOnly(schedule.dueOn)}. '
                    'Kayıt taksiti ödendi yapar, katılım payını gelir olarak ayırır ve muhasebe kaydı oluşturur. Ödeme kanalı bağlı değil; bu manuel bir demo tahsilatıdır.',
              ),
              const SizedBox(height: 14),
              TextField(
                controller: _referenceController,
                enabled: !_submitting,
                decoration: const InputDecoration(
                  labelText: 'Banka makbuz / referans (isteğe bağlı)',
                  hintText: 'Örn. BANK-2026-001',
                ),
              ),
              const SizedBox(height: 12),
              TextField(
                controller: _policyVersionController,
                enabled: !_submitting,
                decoration: const InputDecoration(labelText: 'Politika sürümü'),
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
          child: const Text('Vazgeç'),
        ),
        FilledButton(
          onPressed: _submitting ? null : _submit,
          child: _submitting
              ? const BusyLabel(label: 'Kaydediliyor')
              : const Text('Tahsilatı kaydet'),
        ),
      ],
    );
  }
}
