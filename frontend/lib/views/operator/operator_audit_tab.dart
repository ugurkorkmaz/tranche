import 'package:material_ui/material_ui.dart';

import '../../core/api_exception.dart';
import '../../core/formatting.dart';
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
          () => _traceError = const ApiException(
            statusCode: null,
            code: 'REQUEST_VALIDATION_FAILED',
            message: 'Politika sürümü pozitif bir tam sayı olmalıdır.',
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
        () => _transactionError = const ApiException(
          statusCode: null,
          code: 'REQUEST_VALIDATION_FAILED',
          message: 'Bir muhasebe işlem kimliği girin.',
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
        () => _eventError = const ApiException(
          statusCode: null,
          code: 'REQUEST_VALIDATION_FAILED',
          message: 'Bir olay kimliği girin.',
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
        const InlineBanner(
          icon: Icons.info_outline_rounded,
          message:
              'Denetim günlüğü ve politika değerlendirme izleri salt okunur listelerden gelir. '
              'Hesap planı, muhasebe işlemi, olay kuyruğu ve Teminat sekmesindeki temerrüt adım geçmişi diğer denetim yüzeyleridir.',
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
      title: 'Denetim günlüğü',
      subtitle: 'Komut işlemleriyle aynı transaction içinde yazılan değiştirilemez denetim kayıtları; en yeniden eskiye sıralanır.',
      trailing: OutlinedButton.icon(
        onPressed: _auditBusy ? null : _loadAuditLogs,
        icon: _auditBusy
            ? const InlineSpinner(size: 15)
            : const Icon(Icons.refresh_rounded, size: 16),
        label: const Text('Yenile'),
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
                  decoration: const InputDecoration(labelText: 'Aktör'),
                ),
              ),
              _field(
                180,
                TextField(
                  controller: _auditAction,
                  enabled: !_auditBusy,
                  decoration: const InputDecoration(labelText: 'Eylem'),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _auditEntityType,
                  enabled: !_auditBusy,
                  decoration: const InputDecoration(labelText: 'Varlık türü'),
                ),
              ),
              _field(
                250,
                TextField(
                  controller: _auditEntityId,
                  enabled: !_auditBusy,
                  decoration: const InputDecoration(
                    labelText: 'Varlık kimliği (UUID)',
                    prefixIcon: Icon(Icons.fingerprint_rounded, size: 18),
                  ),
                ),
              ),
              FilledButton.icon(
                onPressed: _auditBusy ? null : _loadAuditLogs,
                icon: const Icon(Icons.search_rounded, size: 17),
                label: const Text('Filtrele'),
              ),
              TextButton(
                onPressed: _auditBusy ? null : _resetAuditFilters,
                child: const Text('Temizle'),
              ),
            ],
          ),
          if (_auditError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _auditError!, onRetry: _loadAuditLogs),
          ],
          const SizedBox(height: 14),
          if (logs == null && _auditError == null)
            const EmptyState(
              icon: Icons.history_rounded,
              title: 'Denetim günlüğü yükleniyor',
              message: 'Sunucudaki denetim kayıtları okunuyor.',
            )
          else if (logs != null && logs.isEmpty)
            const EmptyState(
              icon: Icons.history_rounded,
              title: 'Denetim kaydı yok',
              message: 'Bu filtrelere uyan denetim kaydı bulunamadı.',
            )
          else if (logs != null) ...<Widget>[
            Text(
              'Kayıtlar (${logs.length})',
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
                columns: const <DataColumn>[
                  DataColumn(label: Text('Zaman')),
                  DataColumn(label: Text('Aktör')),
                  DataColumn(label: Text('Eylem')),
                  DataColumn(label: Text('Varlık türü')),
                  DataColumn(label: Text('Varlık kimliği')),
                  DataColumn(label: Text('Karar')),
                  DataColumn(label: Text('Politika')),
                  DataColumn(label: Text('Meta veri')),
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
      title: 'Politika değerlendirme izleri',
      subtitle: 'Her politika değerlendirmesinin kararı, girdi özeti, süresi ve imzalı anlık görüntü bağlantısı; en yeniden eskiye sıralanır.',
      trailing: OutlinedButton.icon(
        onPressed: _traceBusy ? null : _loadEvalTraces,
        icon: _traceBusy
            ? const InlineSpinner(size: 15)
            : const Icon(Icons.refresh_rounded, size: 16),
        label: const Text('Yenile'),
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
                  decoration: const InputDecoration(
                    labelText: 'Politika anahtarı',
                  ),
                ),
              ),
              _field(
                130,
                TextField(
                  controller: _traceVersion,
                  enabled: !_traceBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Sürüm'),
                ),
              ),
              _field(
                240,
                SelectField<String>(
                  label: 'Karar',
                  value: _traceReason,
                  enabled: !_traceBusy,
                  options: const <SelectOption<String>>[
                    SelectOption(
                      value: 'REASON_CODE_UNSPECIFIED',
                      label: 'Tüm kararlar',
                    ),
                    SelectOption(
                      value: 'REASON_CODE_POLICY_APPROVED',
                      label: 'Onaylandı (POLICY_APPROVED)',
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
                label: const Text('Filtrele'),
              ),
              TextButton(
                onPressed: _traceBusy ? null : _resetTraceFilters,
                child: const Text('Temizle'),
              ),
            ],
          ),
          if (_traceError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _traceError!, onRetry: _loadEvalTraces),
          ],
          const SizedBox(height: 14),
          if (traces == null && _traceError == null)
            const EmptyState(
              icon: Icons.psychology_alt_outlined,
              title: 'Değerlendirme izleri yükleniyor',
              message: 'Politika değerlendirme kayıtları okunuyor.',
            )
          else if (traces != null && traces.isEmpty)
            const EmptyState(
              icon: Icons.psychology_alt_outlined,
              title: 'Değerlendirme izi yok',
              message:
                  'Bu filtrelere uyan politika değerlendirme izi bulunamadı.',
            )
          else if (traces != null) ...<Widget>[
            Text(
              'İzler (${traces.length})',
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
                columns: const <DataColumn>[
                  DataColumn(label: Text('Zaman')),
                  DataColumn(label: Text('Politika sürümü')),
                  DataColumn(label: Text('Karar')),
                  DataColumn(label: Text('Sonuç')),
                  DataColumn(label: Text('Süre (µs)')),
                  DataColumn(label: Text('İz kimliği')),
                  DataColumn(label: Text('Girdi özeti')),
                  DataColumn(label: Text('Anlık görüntü')),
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
      title: 'Hesap planı',
      subtitle:
          'Muhasebe modülündeki hazır hesaplar; kod sırasına göre listelenir.',
      trailing: OutlinedButton.icon(
        onPressed: _accountsBusy ? null : _loadAccounts,
        icon: _accountsBusy
            ? const InlineSpinner(size: 15)
            : const Icon(Icons.refresh_rounded, size: 16),
        label: const Text('Yenile'),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (_accountsError != null)
            ApiErrorPanel(error: _accountsError!, onRetry: _loadAccounts)
          else if (accounts == null)
            const EmptyState(
              icon: Icons.account_tree_outlined,
              title: 'Hesap planı yükleniyor',
              message: 'Muhasebe modülünden hesaplar okunuyor.',
            )
          else if (accounts.isEmpty)
            const EmptyState(
              icon: Icons.account_tree_outlined,
              title: 'Hesap dönmedi',
              message: 'Muhasebe modülü boş bir hesap planı döndürdü.',
            )
          else
            SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: DataTable(
                headingRowHeight: 38,
                dataRowMinHeight: 40,
                dataRowMaxHeight: 46,
                columnSpacing: 24,
                columns: const <DataColumn>[
                  DataColumn(label: Text('Kod')),
                  DataColumn(label: Text('Ad')),
                  DataColumn(label: Text('Tür')),
                  DataColumn(label: Text('Normal taraf')),
                  DataColumn(label: Text('Sistem')),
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
                        DataCell(Text(account.isSystem ? 'Evet' : 'Hayır')),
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
      title: 'Muhasebe işlemi sorgulama',
      subtitle: 'Kaydedilmiş bir işlemi ve borç/alacak satırlarını işlem kimliğiyle görüntüleyin.',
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
                  decoration: const InputDecoration(
                    labelText: 'İşlem kimliği (gelişmiş)',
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
                label: const Text('İşlemi yükle'),
              ),
            ],
          ),
          if (_transactionError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _transactionError!, onRetry: _loadTransaction),
          ],
          const SizedBox(height: 14),
          if (transaction == null)
            const EmptyState(
              icon: Icons.receipt_long_outlined,
              title: 'Henüz muhasebe işlemi yüklenmedi',
              message: 'Dönem kapanışı veya muhasebe yanıtındaki bir işlem kimliğini girerek dengeli kayıtlarını inceleyebilirsiniz.',
            )
          else ...<Widget>[
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    transaction.description.isEmpty
                        ? 'Muhasebe işlemi'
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
                  'İşlem zamanı',
                  formatTimestamp(transaction.occurredAt),
                ),
                InfoEntry(
                  'Kayıt zamanı',
                  formatTimestamp(transaction.createdAt),
                ),
                InfoEntry(
                  'İşlem kimliği',
                  CodeBadge(
                    value: transaction.id,
                    copyable: true,
                    label: 'İşlem',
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
                columns: const <DataColumn>[
                  DataColumn(label: Text('#')),
                  DataColumn(label: Text('Hesap')),
                  DataColumn(label: Text('Borç')),
                  DataColumn(label: Text('Alacak')),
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
      title: 'Olay kuyruğu kaydı ve yeniden kuyruklama',
      subtitle: 'Teslimat durumunu, deneme sayısını ve sahiplenme bilgisini inceleyin; gerekirse olayı yeniden kuyruğa alın.',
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
                  decoration: const InputDecoration(
                    labelText: 'Olay kimliği (UUID)',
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
                label: const Text('Olayı yükle'),
              ),
            ],
          ),
          if (_eventError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _eventError!, onRetry: _loadEvent),
          ],
          const SizedBox(height: 14),
          if (event == null)
            const EmptyState(
              icon: Icons.mark_email_unread_outlined,
              title: 'Henüz olay yüklenmedi',
              message: 'Bir olay UUID’si girerek teslimat durumunu görebilir ve gerekirse yeniden kuyruğa alabilirsiniz.',
            )
          else ...<Widget>[
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    event.eventType.isEmpty
                        ? 'Olay kuyruğu kaydı'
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
                  'İlgili kayıt',
                  '${event.aggregateType} · ${event.aggregateId}',
                ),
                InfoEntry('Tekilleştirme anahtarı', event.dedupeKey),
                InfoEntry('Deneme sayısı', '${event.attempts}'),
                InfoEntry(
                  'Uygunluk zamanı',
                  formatTimestamp(event.availableAt),
                ),
                InfoEntry(
                  'Sahiplenen',
                  event.claimedBy.isEmpty ? '—' : event.claimedBy,
                ),
                InfoEntry(
                  'Sahiplik bitişi',
                  formatTimestamp(event.claimedUntil),
                ),
                InfoEntry('Son deneme', formatTimestamp(event.lastAttemptAt)),
                InfoEntry('Yayınlanma', formatTimestamp(event.publishedAt)),
                InfoEntry(
                  'Son hata',
                  event.lastError.isEmpty ? '—' : event.lastError,
                ),
                InfoEntry(
                  'Olay kimliği',
                  CodeBadge(
                    value: event.eventId,
                    copyable: true,
                    label: 'Olay',
                    copyLabel: 'Olay kimliği',
                  ),
                ),
                InfoEntry('Kayıt zamanı', formatTimestamp(event.createdAt)),
              ],
            ),
            const SizedBox(height: 14),
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    'Olay içeriği (JSON)',
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                OutlinedButton.icon(
                  onPressed: _replayBusy || _eventBusy ? null : _replayEvent,
                  icon: _replayBusy
                      ? const InlineSpinner(size: 15)
                      : const Icon(Icons.replay_rounded, size: 17),
                  label: Text(
                    _replayBusy ? 'Kuyruğa alınıyor' : 'Yeniden kuyruğa al',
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
