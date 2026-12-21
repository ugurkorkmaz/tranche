import 'package:material_ui/material_ui.dart';

import '../../core/api_exception.dart';
import '../../core/formatting.dart';
import '../../core/l10n.dart';
import '../../core/models.dart';
import '../../core/money.dart';
import '../../state/app_controller.dart';
import '../../widgets/ui.dart';

class OperatorAuditTab extends StatefulWidget {
  const OperatorAuditTab({super.key, required this.controller});

  final AppController controller;

  @override
  State<OperatorAuditTab> createState() => _OperatorAuditTabState();
}

class _OperatorAuditTabState extends State<OperatorAuditTab> {
  bool _accountsBusy = false;
  Object? _accountsError;
  List<LedgerAccountInfo>? _accounts;

  final _transactionId = TextEditingController();
  bool _transactionBusy = false;
  Object? _transactionError;
  LedgerTransactionInfo? _transaction;

  final _eventId = TextEditingController();
  bool _eventBusy = false;
  bool _replayBusy = false;
  Object? _eventError;
  OutboxEventInfo? _event;

  final _auditActor = TextEditingController();
  final _auditAction = TextEditingController();
  final _auditEntityType = TextEditingController();
  final _auditEntityId = TextEditingController();
  bool _auditBusy = false;
  Object? _auditError;
  List<AuditLogInfo>? _auditLogs;

  final _tracePolicyKey = TextEditingController();
  final _traceVersion = TextEditingController();
  String _traceReason = 'REASON_CODE_UNSPECIFIED';
  bool _traceBusy = false;
  Object? _traceError;
  List<EvalTraceInfo>? _evalTraces;

  @override
  void initState() {
    super.initState();
    _loadAccounts();
    _loadAuditLogs();
    _loadEvalTraces();
  }

  @override
  void dispose() {
    _transactionId.dispose();
    _eventId.dispose();
    _auditActor.dispose();
    _auditAction.dispose();
    _auditEntityType.dispose();
    _auditEntityId.dispose();
    _tracePolicyKey.dispose();
    _traceVersion.dispose();
    super.dispose();
  }

  Future<void> _loadAuditLogs() async {
    final api = widget.controller.api;
    if (api == null) return;
    setState(() {
      _auditBusy = true;
      _auditError = null;
    });
    try {
      final logs = await api.listAuditLogs(
        actorRef: _auditActor.text.trim(),
        action: _auditAction.text.trim(),
        entityType: _auditEntityType.text.trim(),
        entityId: _auditEntityId.text.trim(),
      );
      if (!mounted) return;
      setState(() {
        _auditBusy = false;
        _auditLogs = logs;
      });
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _auditBusy = false;
        _auditError = error;
      });
    }
  }

  Future<void> _resetAuditFilters() async {
    _auditActor.clear();
    _auditAction.clear();
    _auditEntityType.clear();
    _auditEntityId.clear();
    await _loadAuditLogs();
  }

  Future<void> _loadEvalTraces() async {
    final api = widget.controller.api;
    if (api == null) return;
    final versionText = _traceVersion.text.trim();
    var version = 0;
    if (versionText.isNotEmpty) {
      final parsed = int.tryParse(versionText);
      if (parsed == null || parsed <= 0) {
        setState(
          () => _traceError = ApiException(
            statusCode: null,
            code: 'REQUEST_VALIDATION_FAILED',
            message: context.s(
              'Politika sürümü pozitif bir tam sayı olmalıdır.',
              'Policy version must be a positive integer.',
            ),
          ),
        );
        return;
      }
      version = parsed;
    }
    setState(() {
      _traceBusy = true;
      _traceError = null;
    });
    try {
      final traces = await api.listEvalTraces(
        policyKey: _tracePolicyKey.text.trim(),
        policyVersion: version,
        reasonCode: _traceReason == 'REASON_CODE_UNSPECIFIED'
            ? ''
            : _traceReason,
      );
      if (!mounted) return;
      setState(() {
        _traceBusy = false;
        _evalTraces = traces;
      });
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _traceBusy = false;
        _traceError = error;
      });
    }
  }

  Future<void> _resetTraceFilters() async {
    _tracePolicyKey.clear();
    _traceVersion.clear();
    setState(() => _traceReason = 'REASON_CODE_UNSPECIFIED');
    await _loadEvalTraces();
  }

  Future<void> _loadAccounts() async {
    final api = widget.controller.api;
    if (api == null) return;
    setState(() {
      _accountsBusy = true;
      _accountsError = null;
    });
    try {
      final accounts = await api.listAccounts();
      if (!mounted) return;
      setState(() {
        _accountsBusy = false;
        _accounts = accounts;
      });
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _accountsBusy = false;
        _accountsError = error;
      });
    }
  }

  Future<void> _loadTransaction() async {
    final api = widget.controller.api;
    if (api == null) return;
    final id = _transactionId.text.trim();
    if (id.isEmpty) {
      setState(
        () => _transactionError = ApiException(
          statusCode: null,
          code: 'REQUEST_VALIDATION_FAILED',
          message: context.s(
            'Bir muhasebe işlem kimliği girin.',
            'Enter a ledger transaction id.',
          ),
        ),
      );
      return;
    }
    setState(() {
      _transactionBusy = true;
      _transactionError = null;
    });
    try {
      final transaction = await api.getTransaction(id);
      if (!mounted) return;
      setState(() {
        _transactionBusy = false;
        _transaction = transaction;
      });
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _transactionBusy = false;
        _transactionError = error;
      });
    }
  }

  Future<void> _loadEvent() async {
    final api = widget.controller.api;
    if (api == null) return;
    final id = _eventId.text.trim();
    if (id.isEmpty) {
      setState(
        () => _eventError = ApiException(
          statusCode: null,
          code: 'REQUEST_VALIDATION_FAILED',
          message: context.s('Bir olay kimliği girin.', 'Enter an event id.'),
        ),
      );
      return;
    }
    setState(() {
      _eventBusy = true;
      _eventError = null;
    });
    try {
      final event = await api.getOutboxEvent(id);
      if (!mounted) return;
      setState(() {
        _eventBusy = false;
        _event = event;
      });
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _eventBusy = false;
        _eventError = error;
      });
    }
  }

  Future<void> _replayEvent() async {
    final api = widget.controller.api;
    final event = _event;
    if (api == null || event == null) return;
    setState(() {
      _replayBusy = true;
      _eventError = null;
    });
    try {
      final updated = await api.replayOutboxEvent(event.eventId);
      if (!mounted) return;
      setState(() {
        _replayBusy = false;
        _event = updated;
      });
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _replayBusy = false;
        _eventError = error;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        InlineBanner(
          icon: Icons.info_outline_rounded,
          message: context.s(
            'Denetim günlüğü ve politika değerlendirme izleri salt okunur listelerden gelir. '
                'Hesap planı, muhasebe işlemi, olay kuyruğu ve Teminat sekmesindeki temerrüt adım geçmişi diğer denetim yüzeyleridir.',
            'Audit log and policy evaluation traces come from read-only lists. '
                'Chart of accounts, ledger transactions, outbox events, and default step history in the Collateral tab are the other audit surfaces.',
          ),
        ),
        const SizedBox(height: 16),
        _buildAuditLogsCard(),
        const SizedBox(height: 16),
        _buildEvalTracesCard(),
        const SizedBox(height: 16),
        _buildAccountsCard(),
        const SizedBox(height: 16),
        _buildTransactionCard(),
        const SizedBox(height: 16),
        _buildOutboxCard(),
      ],
    );
  }

  Widget _buildAuditLogsCard() {
    final logs = _auditLogs;
    return SectionCard(
      title: context.s('Denetim günlüğü', 'Audit log'),
      subtitle: context.s(
        'Komut işlemleriyle aynı transaction içinde yazılan değiştirilemez denetim kayıtları; en yeniden eskiye sıralanır.',
        'Immutable audit records written in the same transaction as commands, newest first.',
      ),
      trailing: OutlinedButton.icon(
        onPressed: _auditBusy ? null : _loadAuditLogs,
        icon: _auditBusy
            ? const InlineSpinner(size: 15)
            : const Icon(Icons.refresh_rounded, size: 16),
        label: Text(context.s('Yenile', 'Refresh')),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Wrap(
            spacing: 12,
            runSpacing: 12,
            crossAxisAlignment: WrapCrossAlignment.end,
            children: <Widget>[
              _field(
                170,
                TextField(
                  controller: _auditActor,
                  enabled: !_auditBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Aktör', 'Actor'),
                  ),
                ),
              ),
              _field(
                180,
                TextField(
                  controller: _auditAction,
                  enabled: !_auditBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Eylem', 'Action'),
                  ),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _auditEntityType,
                  enabled: !_auditBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Varlık türü', 'Entity type'),
                  ),
                ),
              ),
              _field(
                250,
                TextField(
                  controller: _auditEntityId,
                  enabled: !_auditBusy,
                  decoration: InputDecoration(
                    labelText: context.s(
                      'Varlık kimliği (UUID)',
                      'Entity id (UUID)',
                    ),
                    prefixIcon: Icon(Icons.fingerprint_rounded, size: 18),
                  ),
                ),
              ),
              FilledButton.icon(
                onPressed: _auditBusy ? null : _loadAuditLogs,
                icon: const Icon(Icons.search_rounded, size: 17),
                label: Text(context.s('Filtrele', 'Filter')),
              ),
              TextButton(
                onPressed: _auditBusy ? null : _resetAuditFilters,
                child: Text(context.s('Temizle', 'Clear')),
              ),
            ],
          ),
          if (_auditError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _auditError!, onRetry: _loadAuditLogs),
          ],
          const SizedBox(height: 14),
          if (logs == null && _auditError == null)
            EmptyState(
              icon: Icons.history_rounded,
              title: context.s(
                'Denetim günlüğü yükleniyor',
                'Loading audit log',
              ),
              message: context.s(
                'Sunucudaki denetim kayıtları okunuyor.',
                'Reading audit records from the server.',
              ),
            )
          else if (logs != null && logs.isEmpty)
            EmptyState(
              icon: Icons.history_rounded,
              title: context.s('Denetim kaydı yok', 'No audit records'),
              message: context.s(
                'Bu filtrelere uyan denetim kaydı bulunamadı.',
                'No audit record matches these filters.',
              ),
            )
          else if (logs != null) ...<Widget>[
            Text(
              context.s(
                'Kayıtlar (${logs.length})',
                'Records (${logs.length})',
              ),
              style: Theme.of(context).textTheme.titleSmall,
            ),
            const SizedBox(height: 8),
            SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: DataTable(
                headingRowHeight: 38,
                dataRowMinHeight: 44,
                dataRowMaxHeight: 60,
                columnSpacing: 20,
                columns: <DataColumn>[
                  DataColumn(label: Text(context.s('Zaman', 'Time'))),
                  DataColumn(label: Text(context.s('Aktör', 'Actor'))),
                  DataColumn(label: Text(context.s('Eylem', 'Action'))),
                  DataColumn(
                    label: Text(context.s('Varlık türü', 'Entity type')),
                  ),
                  DataColumn(
                    label: Text(context.s('Varlık kimliği', 'Entity id')),
                  ),
                  DataColumn(label: Text(context.s('Karar', 'Decision'))),
                  DataColumn(label: Text(context.s('Politika', 'Policy'))),
                  DataColumn(label: Text(context.s('Meta veri', 'Metadata'))),
                ],
                rows: <DataRow>[
                  for (final log in logs)
                    DataRow(
                      cells: <DataCell>[
                        DataCell(Text(formatTimestamp(log.createdAt))),
                        DataCell(Text(log.actorRef)),
                        DataCell(
                          Text(
                            log.action,
                            style: const TextStyle(
                              fontFamily: 'monospace',
                              fontSize: 11.5,
                            ),
                          ),
                        ),
                        DataCell(Text(log.entityType)),
                        DataCell(
                          Text(
                            log.entityId.isEmpty ? '—' : log.entityId,
                            style: const TextStyle(
                              fontFamily: 'monospace',
                              fontSize: 11,
                            ),
                          ),
                        ),
                        DataCell(
                          Text(
                            log.reasonCode.isEmpty
                                ? '—'
                                : formatReason(log.reasonCode),
                            style: const TextStyle(fontSize: 11.5),
                          ),
                        ),
                        DataCell(
                          Text(
                            log.policyVersion.isEmpty ? '—' : log.policyVersion,
                          ),
                        ),
                        DataCell(
                          ConstrainedBox(
                            constraints: const BoxConstraints(maxWidth: 240),
                            child: Text(
                              prettyJson(log.metadata).isEmpty
                                  ? '{}'
                                  : prettyJson(log.metadata),
                              overflow: TextOverflow.ellipsis,
                              style: const TextStyle(
                                fontFamily: 'monospace',
                                fontSize: 11,
                              ),
                            ),
                          ),
                        ),
                      ],
                    ),
                ],
              ),
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildEvalTracesCard() {
    final traces = _evalTraces;
    return SectionCard(
      title: context.s(
        'Politika değerlendirme izleri',
        'Policy evaluation traces',
      ),
      subtitle: context.s(
        'Her politika değerlendirmesinin kararı, girdi özeti, süresi ve imzalı anlık görüntü bağlantısı; en yeniden eskiye sıralanır.',
        'Decision, input digest, duration, and signed snapshot link for each policy evaluation, newest first.',
      ),
      trailing: OutlinedButton.icon(
        onPressed: _traceBusy ? null : _loadEvalTraces,
        icon: _traceBusy
            ? const InlineSpinner(size: 15)
            : const Icon(Icons.refresh_rounded, size: 16),
        label: Text(context.s('Yenile', 'Refresh')),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Wrap(
            spacing: 12,
            runSpacing: 12,
            crossAxisAlignment: WrapCrossAlignment.end,
            children: <Widget>[
              _field(
                220,
                TextField(
                  controller: _tracePolicyKey,
                  enabled: !_traceBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Politika anahtarı', 'Policy key'),
                  ),
                ),
              ),
              _field(
                130,
                TextField(
                  controller: _traceVersion,
                  enabled: !_traceBusy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s('Sürüm', 'Version'),
                  ),
                ),
              ),
              _field(
                240,
                SelectField<String>(
                  label: 'Karar',
                  value: _traceReason,
                  enabled: !_traceBusy,
                  options: <SelectOption<String>>[
                    SelectOption(
                      value: 'REASON_CODE_UNSPECIFIED',
                      label: context.s('Tüm kararlar', 'All decisions'),
                    ),
                    SelectOption(
                      value: 'REASON_CODE_POLICY_APPROVED',
                      label: context.s('Onaylandı', 'Approved'),
                    ),
                    SelectOption(
                      value: 'REASON_CODE_POLICY_REJECTED',
                      label: 'Reddedildi (POLICY_REJECTED)',
                    ),
                  ],
                  onChanged: (value) {
                    if (value == null) return;
                    setState(() => _traceReason = value);
                  },
                ),
              ),
              FilledButton.icon(
                onPressed: _traceBusy ? null : _loadEvalTraces,
                icon: const Icon(Icons.search_rounded, size: 17),
                label: Text(context.s('Filtrele', 'Filter')),
              ),
              TextButton(
                onPressed: _traceBusy ? null : _resetTraceFilters,
                child: Text(context.s('Temizle', 'Clear')),
              ),
            ],
          ),
          if (_traceError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _traceError!, onRetry: _loadEvalTraces),
          ],
          const SizedBox(height: 14),
          if (traces == null && _traceError == null)
            EmptyState(
              icon: Icons.psychology_alt_outlined,
              title: context.s(
                'Değerlendirme izleri yükleniyor',
                'Loading evaluation traces',
              ),
              message: context.s(
                'Politika değerlendirme kayıtları okunuyor.',
                'Reading policy evaluation records.',
              ),
            )
          else if (traces != null && traces.isEmpty)
            EmptyState(
              icon: Icons.psychology_alt_outlined,
              title: context.s('Değerlendirme izi yok', 'No evaluation traces'),
              message: context.s(
                'Bu filtrelere uyan politika değerlendirme izi bulunamadı.',
                'No policy evaluation trace matches these filters.',
              ),
            )
          else if (traces != null) ...<Widget>[
            Text(
              context.s(
                'İzler (${traces.length})',
                'Traces (${traces.length})',
              ),
              style: Theme.of(context).textTheme.titleSmall,
            ),
            const SizedBox(height: 8),
            SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: DataTable(
                headingRowHeight: 38,
                dataRowMinHeight: 44,
                dataRowMaxHeight: 60,
                columnSpacing: 20,
                columns: <DataColumn>[
                  DataColumn(label: Text(context.s('Zaman', 'Time'))),
                  DataColumn(
                    label: Text(context.s('Politika sürümü', 'Policy version')),
                  ),
                  DataColumn(label: Text(context.s('Karar', 'Decision'))),
                  DataColumn(label: Text(context.s('Sonuç', 'Result'))),
                  DataColumn(
                    label: Text(context.s('Süre (µs)', 'Duration (µs)')),
                  ),
                  DataColumn(label: Text(context.s('İz kimliği', 'Trace id'))),
                  DataColumn(
                    label: Text(context.s('Girdi özeti', 'Input digest')),
                  ),
                  DataColumn(
                    label: Text(context.s('Anlık görüntü', 'Snapshot')),
                  ),
                ],
                rows: <DataRow>[
                  for (final trace in traces)
                    DataRow(
                      cells: <DataCell>[
                        DataCell(Text(formatTimestamp(trace.createdAt))),
                        DataCell(
                          Text(
                            trace.policyLabel,
                            style: const TextStyle(
                              fontFamily: 'monospace',
                              fontSize: 11.5,
                            ),
                          ),
                        ),
                        DataCell(Text(reasonLabel(trace.reasonCode))),
                        DataCell(
                          Text(
                            prettyJson(trace.result).isEmpty
                                ? '—'
                                : prettyJson(trace.result),
                            style: const TextStyle(
                              fontFamily: 'monospace',
                              fontSize: 11,
                            ),
                          ),
                        ),
                        DataCell(Text('${trace.durationUs}')),
                        DataCell(
                          CodeBadge(
                            value: trace.id,
                            copyable: true,
                            label: 'İz',
                            copyLabel: 'İz kimliği',
                          ),
                        ),
                        DataCell(
                          ConstrainedBox(
                            constraints: const BoxConstraints(maxWidth: 220),
                            child: Text(
                              prettyJson(trace.inputSummary).isEmpty
                                  ? '{}'
                                  : prettyJson(trace.inputSummary),
                              overflow: TextOverflow.ellipsis,
                              style: const TextStyle(
                                fontFamily: 'monospace',
                                fontSize: 11,
                              ),
                            ),
                          ),
                        ),
                        DataCell(
                          Text(
                            trace.snapshotId.isEmpty ? '—' : trace.snapshotId,
                            style: const TextStyle(
                              fontFamily: 'monospace',
                              fontSize: 11,
                            ),
                          ),
                        ),
                      ],
                    ),
                ],
              ),
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildAccountsCard() {
    final accounts = _accounts;
    return SectionCard(
      title: context.s('Hesap planı', 'Chart of accounts'),
      subtitle:
          'Muhasebe modülündeki hazır hesaplar; kod sırasına göre listelenir.',
      trailing: OutlinedButton.icon(
        onPressed: _accountsBusy ? null : _loadAccounts,
        icon: _accountsBusy
            ? const InlineSpinner(size: 15)
            : const Icon(Icons.refresh_rounded, size: 16),
        label: Text(context.s('Yenile', 'Refresh')),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (_accountsError != null)
            ApiErrorPanel(error: _accountsError!, onRetry: _loadAccounts)
          else if (accounts == null)
            EmptyState(
              icon: Icons.account_tree_outlined,
              title: context.s(
                'Hesap planı yükleniyor',
                'Loading chart of accounts',
              ),
              message: context.s(
                'Muhasebe modülünden hesaplar okunuyor.',
                'Reading accounts from the ledger module.',
              ),
            )
          else if (accounts.isEmpty)
            EmptyState(
              icon: Icons.account_tree_outlined,
              title: context.s('Hesap dönmedi', 'No accounts returned'),
              message: context.s(
                'Muhasebe modülü boş bir hesap planı döndürdü.',
                'The ledger module returned an empty chart of accounts.',
              ),
            )
          else
            SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: DataTable(
                headingRowHeight: 38,
                dataRowMinHeight: 40,
                dataRowMaxHeight: 46,
                columnSpacing: 24,
                columns: <DataColumn>[
                  DataColumn(label: Text(context.s('Kod', 'Code'))),
                  DataColumn(label: Text(context.s('Ad', 'Name'))),
                  DataColumn(label: Text(context.s('Tür', 'Type'))),
                  DataColumn(
                    label: Text(context.s('Normal taraf', 'Normal side')),
                  ),
                  DataColumn(label: Text(context.s('Sistem', 'System'))),
                ],
                rows: <DataRow>[
                  for (final account in accounts)
                    DataRow(
                      cells: <DataCell>[
                        DataCell(
                          Text(
                            account.code,
                            style: const TextStyle(
                              fontFamily: 'monospace',
                              fontSize: 12,
                            ),
                          ),
                        ),
                        DataCell(Text(account.name)),
                        DataCell(Text(enumLabel(account.accountType))),
                        DataCell(Text(enumLabel(account.normalBalance))),
                        DataCell(
                          Text(
                            account.isSystem
                                ? context.s('Evet', 'Yes')
                                : context.s('Hayır', 'No'),
                          ),
                        ),
                      ],
                    ),
                ],
              ),
            ),
        ],
      ),
    );
  }

  Widget _buildTransactionCard() {
    final transaction = _transaction;
    return SectionCard(
      title: context.s(
        'Muhasebe işlemi sorgulama',
        'Ledger transaction lookup',
      ),
      subtitle: context.s(
        'Kaydedilmiş bir işlemi ve borç/alacak satırlarını işlem kimliğiyle görüntüleyin.',
        'View a recorded transaction and its debit/credit lines by transaction id.',
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            crossAxisAlignment: CrossAxisAlignment.end,
            children: <Widget>[
              Expanded(
                child: TextField(
                  controller: _transactionId,
                  enabled: !_transactionBusy,
                  decoration: InputDecoration(
                    labelText: context.s(
                      'İşlem kimliği (gelişmiş)',
                      'Transaction id (advanced)',
                    ),
                    prefixIcon: Icon(Icons.fingerprint_rounded, size: 18),
                  ),
                  onSubmitted: (_) => _loadTransaction(),
                ),
              ),
              const SizedBox(width: 10),
              FilledButton.icon(
                onPressed: _transactionBusy ? null : _loadTransaction,
                icon: _transactionBusy
                    ? const InlineSpinner(size: 16)
                    : const Icon(Icons.search_rounded, size: 18),
                label: Text(context.s('İşlemi yükle', 'Load transaction')),
              ),
            ],
          ),
          if (_transactionError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _transactionError!, onRetry: _loadTransaction),
          ],
          const SizedBox(height: 14),
          if (transaction == null)
            EmptyState(
              icon: Icons.receipt_long_outlined,
              title: context.s(
                'Henüz muhasebe işlemi yüklenmedi',
                'No ledger transaction loaded yet',
              ),
              message: context.s(
                'Dönem kapanışı veya muhasebe yanıtındaki bir işlem kimliğini girerek dengeli kayıtlarını inceleyebilirsiniz.',
                'Enter a transaction id from a period close or ledger response to inspect its balanced entries.',
              ),
            )
          else ...<Widget>[
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    transaction.description.isEmpty
                        ? context.s('Muhasebe işlemi', 'Ledger transaction')
                        : transaction.description,
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                CodeBadge(
                  label: 'Para birimi',
                  value:
                      '${transaction.currency} · ${transaction.scale} basamak',
                  mono: false,
                ),
              ],
            ),
            const SizedBox(height: 10),
            ReasonRow(
              reasonCode: transaction.reasonCode,
              policyVersion: transaction.policyVersion,
            ),
            const SizedBox(height: 12),
            InfoGrid(
              entries: <InfoEntry>[
                InfoEntry(
                  'Referans',
                  transaction.reference.isEmpty ? '—' : transaction.reference,
                ),
                InfoEntry(
                  context.s('İşlem zamanı', 'Transaction time'),
                  formatTimestamp(transaction.occurredAt),
                ),
                InfoEntry(
                  context.s('Kayıt zamanı', 'Created at'),
                  formatTimestamp(transaction.createdAt),
                ),
                InfoEntry(
                  context.s('İşlem kimliği', 'Transaction id'),
                  CodeBadge(
                    value: transaction.id,
                    copyable: true,
                    label: context.s('İşlem', 'Action'),
                    copyLabel: 'İşlem kimliği',
                  ),
                ),
              ],
            ),
            const SizedBox(height: 14),
            SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: DataTable(
                headingRowHeight: 38,
                dataRowMinHeight: 40,
                dataRowMaxHeight: 46,
                columnSpacing: 24,
                columns: <DataColumn>[
                  DataColumn(label: Text(context.s('#', '#'))),
                  DataColumn(label: Text(context.s('Hesap', 'Account'))),
                  DataColumn(label: Text(context.s('Borç', 'Debit'))),
                  DataColumn(label: Text(context.s('Alacak', 'Credit'))),
                ],
                rows: <DataRow>[
                  for (final entry in transaction.entries)
                    DataRow(
                      cells: <DataCell>[
                        DataCell(Text('${entry.entryNo}')),
                        DataCell(
                          Text(
                            entry.accountCode,
                            style: const TextStyle(
                              fontFamily: 'monospace',
                              fontSize: 12,
                            ),
                          ),
                        ),
                        DataCell(
                          Text(
                            entry.debit == 0
                                ? '—'
                                : formatMinorUnits(
                                    entry.debit,
                                    transaction.currency,
                                    transaction.scale,
                                  ),
                          ),
                        ),
                        DataCell(
                          Text(
                            entry.credit == 0
                                ? '—'
                                : formatMinorUnits(
                                    entry.credit,
                                    transaction.currency,
                                    transaction.scale,
                                  ),
                          ),
                        ),
                      ],
                    ),
                ],
              ),
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildOutboxCard() {
    final event = _event;
    return SectionCard(
      title: context.s(
        'Olay kuyruğu kaydı ve yeniden kuyruklama',
        'Outbox event and replay',
      ),
      subtitle: context.s(
        'Teslimat durumunu, deneme sayısını ve sahiplenme bilgisini inceleyin; gerekirse olayı yeniden kuyruğa alın.',
        'Inspect delivery status, attempt count, and ownership; replay the event if needed.',
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            crossAxisAlignment: CrossAxisAlignment.end,
            children: <Widget>[
              Expanded(
                child: TextField(
                  controller: _eventId,
                  enabled: !_eventBusy && !_replayBusy,
                  decoration: InputDecoration(
                    labelText: context.s(
                      'Olay kimliği (UUID)',
                      'Event id (UUID)',
                    ),
                    prefixIcon: Icon(Icons.fingerprint_rounded, size: 18),
                  ),
                  onSubmitted: (_) => _loadEvent(),
                ),
              ),
              const SizedBox(width: 10),
              FilledButton.icon(
                onPressed: _eventBusy || _replayBusy ? null : _loadEvent,
                icon: _eventBusy
                    ? const InlineSpinner(size: 16)
                    : const Icon(Icons.search_rounded, size: 18),
                label: Text(context.s('Olayı yükle', 'Load event')),
              ),
            ],
          ),
          if (_eventError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _eventError!, onRetry: _loadEvent),
          ],
          const SizedBox(height: 14),
          if (event == null)
            EmptyState(
              icon: Icons.mark_email_unread_outlined,
              title: context.s(
                'Henüz olay yüklenmedi',
                'No outbox event loaded yet',
              ),
              message: context.s(
                'Bir olay UUID’si girerek teslimat durumunu görebilir ve gerekirse yeniden kuyruğa alabilirsiniz.',
                'Enter an event UUID to see delivery status and replay it if needed.',
              ),
            )
          else ...<Widget>[
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    event.eventType.isEmpty
                        ? context.s('Olay kuyruğu kaydı', 'Outbox event')
                        : event.eventType,
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                StatusChip(label: event.status),
              ],
            ),
            const SizedBox(height: 12),
            InfoGrid(
              entries: <InfoEntry>[
                InfoEntry(
                  context.s('İlgili kayıt', 'Related record'),
                  '${event.aggregateType} · ${event.aggregateId}',
                ),
                InfoEntry(
                  context.s('Tekilleştirme anahtarı', 'Idempotency key'),
                  event.dedupeKey,
                ),
                InfoEntry(
                  context.s('Deneme sayısı', 'Attempt count'),
                  '${event.attempts}',
                ),
                InfoEntry(
                  context.s('Uygunluk zamanı', 'Available at'),
                  formatTimestamp(event.availableAt),
                ),
                InfoEntry(
                  context.s('Sahiplenen', 'Claimed by'),
                  event.claimedBy.isEmpty ? '—' : event.claimedBy,
                ),
                InfoEntry(
                  context.s('Sahiplik bitişi', 'Claim expires'),
                  formatTimestamp(event.claimedUntil),
                ),
                InfoEntry(
                  context.s('Son deneme', 'Last attempt'),
                  formatTimestamp(event.lastAttemptAt),
                ),
                InfoEntry(
                  context.s('Yayınlanma', 'Published at'),
                  formatTimestamp(event.publishedAt),
                ),
                InfoEntry(
                  'Son hata',
                  event.lastError.isEmpty ? '—' : event.lastError,
                ),
                InfoEntry(
                  context.s('Olay kimliği', 'Event id'),
                  CodeBadge(
                    value: event.eventId,
                    copyable: true,
                    label: 'Olay',
                    copyLabel: 'Olay kimliği',
                  ),
                ),
                InfoEntry(
                  context.s('Kayıt zamanı', 'Created at'),
                  formatTimestamp(event.createdAt),
                ),
              ],
            ),
            const SizedBox(height: 14),
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    context.s('Olay içeriği (JSON)', 'Event payload (JSON)'),
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                OutlinedButton.icon(
                  onPressed: _replayBusy || _eventBusy ? null : _replayEvent,
                  icon: _replayBusy
                      ? const InlineSpinner(size: 15)
                      : const Icon(Icons.replay_rounded, size: 17),
                  label: Text(
                    _replayBusy
                        ? context.s('Kuyruğa alınıyor', 'Queuing')
                        : context.s('Yeniden kuyruğa al', 'Replay event'),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 8),
            Container(
              width: double.infinity,
              padding: const EdgeInsets.all(12),
              decoration: BoxDecoration(
                color: const Color(0xFFF7F5F0),
                borderRadius: BorderRadius.circular(10),
                border: Border.all(color: const Color(0xFFE2DED4)),
              ),
              child: SelectableText(
                prettyJson(event.payload).isEmpty
                    ? '{}'
                    : prettyJson(event.payload),
                style: const TextStyle(
                  fontFamily: 'monospace',
                  fontSize: 12,
                  height: 1.4,
                ),
              ),
            ),
          ],
        ],
      ),
    );
  }

  Widget _field(double width, Widget child) =>
      SizedBox(width: width, child: child);
}
