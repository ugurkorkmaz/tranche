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
    _quotaIdController = TextEditingController(
      text: widget.controller.selectedQuotaId ?? '',
    );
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
          code: 'QUOTA_ID_REQUIRED',
          message: 'Enter a quota id or pick one created in this session.',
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
    } on ApiException catch (error) {
      if (!mounted) return;
      setState(() {
        _error = error;
        _loading = false;
      });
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
      featureName: 'Member view',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          const PageHeader(
            eyebrow: 'Participant workspace',
            title: 'Member view',
            description:
                'Look up a quota, review its pool and installment schedule, and request an early exit. '
                'Every decision label and reason code is shown exactly as the API returns it.',
          ),
          const SizedBox(height: 20),
          SectionCard(
            title: 'Find a quota',
            subtitle: 'Paste a quota id or choose a quota created during this browser session.',
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                if (controller.recentQuotas.isNotEmpty) ...<Widget>[
                  Wrap(
                    spacing: 8,
                    runSpacing: 8,
                    children: <Widget>[
                      for (final ref in controller.recentQuotas)
                        ActionChip(
                          avatar: const Icon(Icons.history_rounded, size: 16),
                          label: Text(ref.label),
                          onPressed: _loading ? null : () => _loadQuota(ref.id),
                        ),
                    ],
                  ),
                  const SizedBox(height: 14),
                ],
                Row(
                  crossAxisAlignment: CrossAxisAlignment.end,
                  children: <Widget>[
                    Expanded(
                      child: TextField(
                        controller: _quotaIdController,
                        enabled: !_loading,
                        decoration: const InputDecoration(
                          labelText: 'Quota id',
                          hintText: '00000000-0000-0000-0000-000000000000',
                          prefixIcon: Icon(Icons.fingerprint_rounded, size: 18),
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
                      label: Text(_loading ? 'Loading' : 'Load quota'),
                    ),
                  ],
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
              title: 'No quota loaded yet',
              message:
                  'An operator can create a pool and quota in the Operator view. After that, the quota id '
                  'appears here as a recent item and can also be pasted above.',
            ),
          ],
          if (_quota != null) ...<Widget>[
            const SizedBox(height: 16),
            _QuotaCard(quota: _quota!),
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
      title: 'Early exit',
      subtitle: 'The API checks paid-in principal, the collateral gate, and policy rules. This screen does not hard-code those rules.',
      child: exit != null
          ? Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                _ExitDetails(exit: exit),
                const SizedBox(height: 14),
                OutlinedButton.icon(
                  onPressed: () => setState(() => _exit = null),
                  icon: const Icon(Icons.refresh_rounded, size: 17),
                  label: const Text('Start another request'),
                ),
              ],
            )
          : Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Text(
                  'Request an early exit from paid-in principal. The request is a member-level mutation and '
                  'needs an idempotency key; the client adds one for each attempt.',
                  style: Theme.of(context).textTheme.bodySmall,
                ),
                const SizedBox(height: 14),
                FilledButton.icon(
                  onPressed: controller.api == null ? null : _openExitDialog,
                  icon: const Icon(Icons.logout_rounded, size: 18),
                  label: const Text('Request early exit'),
                ),
              ],
            ),
    );
  }
}

class _QuotaCard extends StatelessWidget {
  const _QuotaCard({required this.quota});

  final QuotaInfo quota;

  @override
  Widget build(BuildContext context) {
    return SectionCard(
      title: 'Quota ${quota.quotaNo}',
      subtitle:
          'Current quota state and amounts from GET /v1/quotas/{quota_id}.',
      trailing: StatusChip(label: quota.state),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          InfoGrid(
            entries: <InfoEntry>[
              InfoEntry('Target amount', formatMoney(quota.targetAmount)),
              InfoEntry('Paid amount', formatMoney(quota.paidAmount)),
              InfoEntry('Installment', formatMoney(quota.installmentAmount)),
              InfoEntry('Installments', '${quota.installmentCount}'),
              InfoEntry('Target period', '${quota.targetPeriod}'),
              InfoEntry('Strategy', enumLabel(quota.deliveryStrategy)),
              InfoEntry('Policy version', quota.policyVersion),
              InfoEntry(
                'Participant',
                CodeBadge(
                  value: quota.participantId,
                  copyable: true,
                  label: 'Participant',
                  copyLabel: 'Participant id',
                ),
              ),
              InfoEntry(
                'Quota id',
                CodeBadge(
                  value: quota.id,
                  copyable: true,
                  label: 'Quota',
                  copyLabel: 'Quota id',
                ),
              ),
              InfoEntry('Updated', formatTimestamp(quota.updatedAt)),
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
      title: 'Pool ${pool.code}',
      subtitle: pool.name,
      trailing: StatusChip(label: pool.status),
      child: InfoGrid(
        entries: <InfoEntry>[
          InfoEntry('Currency', '${pool.currency} · scale ${pool.scale}'),
          InfoEntry('Strategy', enumLabel(pool.deliveryStrategy)),
          InfoEntry('Policy version', pool.policyVersion),
          InfoEntry('Starts on', pool.startsOn.isEmpty ? '—' : pool.startsOn),
          InfoEntry('Ends on', pool.endsOn.isEmpty ? '—' : pool.endsOn),
          InfoEntry(
            'Pool id',
            CodeBadge(
              value: pool.id,
              copyable: true,
              label: 'Pool',
              copyLabel: 'Pool id',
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
      title: 'Schedule & payments',
      subtitle: 'Installment rows and payment status from GET /v1/quotas/{quota_id}/schedules.',
      trailing: StatusChip(
        label: '${schedules.length} rows',
        display: '${schedules.length} installments',
      ),
      child: schedules.isEmpty
          ? const EmptyState(
              icon: Icons.event_note_outlined,
              title: 'No schedule rows',
              message: 'The API returned an empty schedule for this quota.',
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
                    DataColumn(label: Text('Period')),
                    DataColumn(label: Text('Due date')),
                    DataColumn(label: Text('Amount')),
                    DataColumn(label: Text('Status')),
                    DataColumn(label: Text('Paid at')),
                  ],
                  rows: <DataRow>[
                    for (final row in schedules)
                      DataRow(
                        cells: <DataCell>[
                          DataCell(Text('#${row.periodNo}')),
                          DataCell(Text(row.dueOn.isEmpty ? '—' : row.dueOn)),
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
                'Early-exit plan',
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
            InfoEntry('Settlement mode', enumLabel(exit.settlementMode)),
            InfoEntry('Trigger', enumLabel(exit.installmentTrigger)),
            InfoEntry('Max months', '${exit.maxMonths}'),
            InfoEntry('Principal base', formatMoney(exit.principalBase)),
            InfoEntry('Withheld', formatMoney(exit.withheldAmount)),
            InfoEntry('Settlement amount', formatMoney(exit.settlementAmount)),
            InfoEntry('Paid so far', formatMoney(exit.paidAmount)),
            InfoEntry(
              'Exit id',
              CodeBadge(
                value: exit.id,
                copyable: true,
                label: 'Exit',
                copyLabel: 'Exit id',
              ),
            ),
            InfoEntry('Created', formatTimestamp(exit.createdAt)),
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
                DataColumn(label: Text('Amount')),
                DataColumn(label: Text('Due date')),
                DataColumn(label: Text('Status')),
                DataColumn(label: Text('Paid at')),
              ],
              rows: <DataRow>[
                for (final item in exit.installments)
                  DataRow(
                    cells: <DataCell>[
                      DataCell(Text('${item.installmentNo}')),
                      DataCell(Text(formatMoney(item.amount))),
                      DataCell(Text(item.dueOn.isEmpty ? '—' : item.dueOn)),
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
            'Lump-sum exits do not create installment rows.',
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
        () => _error = const ApiException(
          statusCode: null,
          code: 'INVALID_AMOUNT',
          message:
              'Enter valid non-negative amounts with the quota decimal places.',
        ),
      );
      return;
    }
    final policyVersion = _policyVersionController.text.trim();
    if (policyVersion.isEmpty) {
      setState(
        () => _error = const ApiException(
          statusCode: null,
          code: 'POLICY_VERSION_REQUIRED',
          message: 'Policy version is required.',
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
            code: 'MAX_MONTHS_REQUIRED',
            message:
                'Max months must be a positive whole number for installments.',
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
    } on ApiException catch (error) {
      if (!mounted) return;
      setState(() {
        _error = error;
        _submitting = false;
      });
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
      title: Text('Request early exit · ${quota.quotaNo}'),
      content: SizedBox(
        width: 560,
        child: SingleChildScrollView(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              InlineBanner(
                message:
                    'Paid-in principal is ${formatMoney(quota.paidAmount)}. Withheld + settlement must equal the principal base.',
              ),
              const SizedBox(height: 14),
              DropdownButtonFormField<String>(
                isExpanded: true,
                initialValue: _settlementMode,
                decoration: const InputDecoration(labelText: 'Settlement mode'),
                items: const <DropdownMenuItem<String>>[
                  DropdownMenuItem(value: _lumpSum, child: Text('Lump sum')),
                  DropdownMenuItem(
                    value: _installments,
                    child: Text('Installments'),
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
                        labelText: 'Installment trigger',
                        enabled: isInstallments,
                      ),
                      items: const <DropdownMenuItem<String>>[
                        DropdownMenuItem(
                          value: 'INSTALLMENT_TRIGGER_FIXED_DATE',
                          child: Text('Fixed date'),
                        ),
                        DropdownMenuItem(
                          value: 'INSTALLMENT_TRIGGER_LIQUIDITY_TRIGGERED',
                          child: Text('Liquidity triggered'),
                        ),
                        DropdownMenuItem(
                          value: 'INSTALLMENT_TRIGGER_HYBRID',
                          child: Text('Hybrid'),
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
                    width: 130,
                    child: TextField(
                      controller: _maxMonthsController,
                      enabled: isInstallments && !_submitting,
                      keyboardType: TextInputType.number,
                      decoration: const InputDecoration(
                        labelText: 'Max months',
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
                        labelText: 'Principal base',
                        helperText: 'Quota paid-in principal',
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
                        labelText: 'Withheld amount',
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
                        labelText: 'Settlement amount',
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
                        labelText: 'Policy version',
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
          child: const Text('Cancel'),
        ),
        FilledButton(
          onPressed: _submitting ? null : _submit,
          child: _submitting
              ? const BusyLabel(label: 'Requesting')
              : const Text('Submit request'),
        ),
      ],
    );
  }
}
