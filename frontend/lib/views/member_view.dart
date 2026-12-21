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

  @override
  void initState() {
    super.initState();
    final initialId = widget.controller.selectedQuotaId ?? '';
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

  Future<void> _loadQuota([String? explicitId]) async {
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
      _exit = null;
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
      widget.controller.rememberQuota(quota);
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
    setState(() => _exit = result);
  }

  @override
  Widget build(BuildContext context) {
    final controller = widget.controller;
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
            subtitle: 'Bu oturumda oluşturduğunuz kotalardan birini seçin. Farklı bir kota için gelişmiş bölümden kimliğini girebilirsiniz.',
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                if (controller.recentQuotas.isNotEmpty) ...<Widget>[
                  Wrap(
                    spacing: 8,
                    runSpacing: 8,
                    children: <Widget>[
                      for (final ref in controller.recentQuotas)
                        ChoiceChip(
                          avatar: Icon(
                            ref.id == _quota?.id
                                ? Icons.check_circle_rounded
                                : Icons.person_outline_rounded,
                            size: 16,
                          ),
                          label: Text(ref.label),
                          selected: ref.id == _quota?.id,
                          onSelected: _loading
                              ? null
                              : (_) {
                                  _quotaIdController.text = ref.id;
                                  _loadQuota(ref.id);
                                },
                        ),
                    ],
                  ),
                  const SizedBox(height: 12),
                ],
                Theme(
                  data: Theme.of(context)
                      .copyWith(dividerColor: Colors.transparent),
                  child: ExpansionTile(
                    tilePadding: EdgeInsets.zero,
                    childrenPadding: const EdgeInsets.only(top: 8),
                    initiallyExpanded: controller.recentQuotas.isEmpty,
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
            _ScheduleCard(schedules: _schedules),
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
                _ExitDetails(exit: exit),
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
                FilledButton.icon(
                  onPressed: controller.api == null ? null : _openExitDialog,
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
              message: 'Bu sürümde ödeme kaydı API’ye açık değil. Bu yüzden ödenen tutar 0,00 TRY görünür ve erken çıkış talebi sunucudan doğrulama hatası alır.',
            ),
            const SizedBox(height: 12),
          ],
          InfoGrid(
            entries: <InfoEntry>[
              InfoEntry('Hedef tutar', formatMoney(quota.targetAmount)),
              InfoEntry('Ödenen tutar', formatMoney(quota.paidAmount)),
              InfoEntry('Aylık taksit', formatMoney(quota.installmentAmount)),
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
  const _ScheduleCard({required this.schedules});

  final List<ScheduleInfo> schedules;

  @override
  Widget build(BuildContext context) {
    return SectionCard(
      title: 'Taksit planı ve ödemeler',
      subtitle: 'Taksitlerin vadesi, tutarı ve ödeme durumu',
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
                constraints: const BoxConstraints(minWidth: 620),
                child: DataTable(
                  headingRowHeight: 38,
                  dataRowMinHeight: 42,
                  dataRowMaxHeight: 48,
                  columnSpacing: 24,
                  columns: const <DataColumn>[
                    DataColumn(label: Text('Taksit')),
                    DataColumn(label: Text('Vade')),
                    DataColumn(label: Text('Tutar')),
                    DataColumn(label: Text('Durum')),
                    DataColumn(label: Text('Ödeme zamanı')),
                  ],
                  rows: <DataRow>[
                    for (final row in schedules)
                      DataRow(
                        cells: <DataCell>[
                          DataCell(Text('#${row.periodNo}')),
                          DataCell(Text(formatDateOnly(row.dueOn))),
                          DataCell(Text(formatMoney(row.amount))),
                          DataCell(StatusChip(label: row.status)),
                          DataCell(Text(formatTimestamp(row.paidAt))),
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
  const _ExitDetails({required this.exit});

  final QuotaExitInfo exit;

  @override
  Widget build(BuildContext context) {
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
            child: DataTable(
              headingRowHeight: 38,
              dataRowMinHeight: 42,
              dataRowMaxHeight: 48,
              columnSpacing: 22,
              columns: const <DataColumn>[
                DataColumn(label: Text('No')),
                DataColumn(label: Text('Tutar')),
                DataColumn(label: Text('Vade')),
                DataColumn(label: Text('Durum')),
                DataColumn(label: Text('Ödeme zamanı')),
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
                    ],
                  ),
              ],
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
