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

  @override
  void initState() {
    super.initState();
    _loadAccounts();
  }

  @override
  void dispose() {
    _transactionId.dispose();
    _eventId.dispose();
    super.dispose();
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
          code: 'TRANSACTION_ID_REQUIRED',
          message: 'Enter a ledger transaction id.',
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
          code: 'EVENT_ID_REQUIRED',
          message: 'Enter an outbox event id.',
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
              'Public audit surfaces in this release: chart of accounts, ledger transaction lookup, outbox event lookup/replay, and the default action trail in the Collateral tab. '
              'Audit-log listing and policy evaluation trace listing are internal APIs for now.',
        ),
        const SizedBox(height: 16),
        _buildAccountsCard(),
        const SizedBox(height: 16),
        _buildTransactionCard(),
        const SizedBox(height: 16),
        _buildOutboxCard(),
      ],
    );
  }

  Widget _buildAccountsCard() {
    final accounts = _accounts;
    return SectionCard(
      title: 'Chart of accounts',
      subtitle: 'Accounts seeded by migrations, ordered by code from GET /v1/ledger/accounts.',
      trailing: OutlinedButton.icon(
        onPressed: _accountsBusy ? null : _loadAccounts,
        icon: _accountsBusy
            ? const InlineSpinner(size: 15)
            : const Icon(Icons.refresh_rounded, size: 16),
        label: const Text('Reload'),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (_accountsError != null)
            ApiErrorPanel(error: _accountsError!, onRetry: _loadAccounts)
          else if (accounts == null)
            const EmptyState(
              icon: Icons.account_tree_outlined,
              title: 'Loading chart of accounts',
              message: 'The client is reading accounts from the ledger module.',
            )
          else if (accounts.isEmpty)
            const EmptyState(
              icon: Icons.account_tree_outlined,
              title: 'No accounts returned',
              message: 'The ledger returned an empty chart of accounts.',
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
                  DataColumn(label: Text('Code')),
                  DataColumn(label: Text('Name')),
                  DataColumn(label: Text('Type')),
                  DataColumn(label: Text('Normal balance')),
                  DataColumn(label: Text('System')),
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
                        DataCell(Text(account.isSystem ? 'Yes' : 'No')),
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
      title: 'Ledger transaction lookup',
      subtitle: 'Read one posted transaction and its debit and credit entries from GET /v1/ledger/transactions/{transaction_id}.',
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
                    labelText: 'Transaction id',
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
                label: const Text('Load transaction'),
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
              title: 'No ledger transaction loaded',
              message: 'Paste a transaction id from a close-period or ledger response to inspect its balanced entries.',
            )
          else ...<Widget>[
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    transaction.description.isEmpty
                        ? 'Ledger transaction'
                        : transaction.description,
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                CodeBadge(
                  label: 'Currency',
                  value: '${transaction.currency} · scale ${transaction.scale}',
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
                  'Reference',
                  transaction.reference.isEmpty ? '—' : transaction.reference,
                ),
                InfoEntry(
                  'Occurred at',
                  formatTimestamp(transaction.occurredAt),
                ),
                InfoEntry('Created at', formatTimestamp(transaction.createdAt)),
                InfoEntry(
                  'Transaction id',
                  CodeBadge(
                    value: transaction.id,
                    copyable: true,
                    label: 'Transaction',
                    copyLabel: 'Transaction id',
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
                  DataColumn(label: Text('Account')),
                  DataColumn(label: Text('Debit')),
                  DataColumn(label: Text('Credit')),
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
      title: 'Outbox event lookup & replay',
      subtitle: 'Inspect delivery state, attempts, and lease details, or requeue an event as PENDING for at-least-once delivery.',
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
                    labelText: 'Outbox event id',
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
                label: const Text('Load event'),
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
              title: 'No outbox event loaded',
              message: 'Paste an outbox event UUID to inspect its delivery state and replay it when needed.',
            )
          else ...<Widget>[
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    event.eventType.isEmpty ? 'Outbox event' : event.eventType,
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
                  'Aggregate',
                  '${event.aggregateType} · ${event.aggregateId}',
                ),
                InfoEntry('Dedupe key', event.dedupeKey),
                InfoEntry('Attempts', '${event.attempts}'),
                InfoEntry('Available at', formatTimestamp(event.availableAt)),
                InfoEntry(
                  'Claimed by',
                  event.claimedBy.isEmpty ? '—' : event.claimedBy,
                ),
                InfoEntry('Claimed until', formatTimestamp(event.claimedUntil)),
                InfoEntry('Last attempt', formatTimestamp(event.lastAttemptAt)),
                InfoEntry('Published at', formatTimestamp(event.publishedAt)),
                InfoEntry(
                  'Last error',
                  event.lastError.isEmpty ? '—' : event.lastError,
                ),
                InfoEntry(
                  'Event id',
                  CodeBadge(
                    value: event.eventId,
                    copyable: true,
                    label: 'Event',
                    copyLabel: 'Event id',
                  ),
                ),
                InfoEntry('Created at', formatTimestamp(event.createdAt)),
              ],
            ),
            const SizedBox(height: 14),
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    'Payload',
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                OutlinedButton.icon(
                  onPressed: _replayBusy || _eventBusy ? null : _replayEvent,
                  icon: _replayBusy
                      ? const InlineSpinner(size: 15)
                      : const Icon(Icons.replay_rounded, size: 17),
                  label: Text(_replayBusy ? 'Replaying' : 'Replay event'),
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
}
