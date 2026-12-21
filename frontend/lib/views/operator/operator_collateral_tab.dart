import 'package:material_ui/material_ui.dart';

import '../../core/api_exception.dart';
import '../../core/formatting.dart';
import '../../core/models.dart';
import '../../core/money.dart';
import '../../state/app_controller.dart';
import '../../widgets/ui.dart';

class OperatorCollateralTab extends StatefulWidget {
  const OperatorCollateralTab({super.key, required this.controller});

  final AppController controller;

  @override
  State<OperatorCollateralTab> createState() => _OperatorCollateralTabState();
}

class _OperatorCollateralTabState extends State<OperatorCollateralTab> {
  final _collQuotaId = TextEditingController();
  final _collParticipantId = TextEditingController(
    text: '11111111-1111-1111-1111-111111111111',
  );
  final _collType = TextEditingController(text: 'PROPERTY');
  final _collDescription = TextEditingController();
  final _collValue = TextEditingController(text: '5000.00');
  final _collCurrency = TextEditingController(text: 'TRY');
  final _collScale = TextEditingController(text: '2');
  final _collPolicy = TextEditingController(text: 'v1');
  bool _collBusy = false;
  Object? _collError;
  late final TextEditingController _collLookup;
  bool _collLoadBusy = false;
  Object? _collLoadError;

  CollateralInfo? _collateral;
  List<CollateralValuationInfo> _valuations = const <CollateralValuationInfo>[];
  List<LienInfo> _liens = const <LienInfo>[];
  Object? _collateralActionError;
  bool _releaseBusy = false;

  final _valuationValue = TextEditingController(text: '5500.00');
  final _valuationSource = TextEditingController(text: 'operator appraisal');
  final _valuationAt = TextEditingController();
  bool _valuationBusy = false;
  Object? _valuationError;

  final _lienPoolId = TextEditingController();
  final _lienPriority = TextEditingController(text: '1');
  final _lienAmount = TextEditingController(text: '1000.00');
  bool _lienBusy = false;
  Object? _lienError;
  String? _releasingLienId;

  final _defaultQuotaId = TextEditingController();
  final _defaultCollateralId = TextEditingController();
  final _defaultMissed = TextEditingController(text: '500.00');
  final _defaultCurrency = TextEditingController(text: 'TRY');
  final _defaultScale = TextEditingController(text: '2');
  final _defaultPolicy = TextEditingController(text: 'v1');
  String _defaultReason = 'REASON_CODE_COLLATERAL_DEFAULT';
  bool _defaultBusy = false;
  Object? _defaultError;
  late final TextEditingController _defaultLookup;
  bool _defaultLoadBusy = false;
  Object? _defaultLoadError;
  CollateralDefaultInfo? _defaultRecord;

  String _actionType = 'DEFAULT_ACTION_TYPE_NOTICE';
  final _actionActor = TextEditingController(text: 'operator-ui');
  final _actionNote = TextEditingController();
  final _actionPolicy = TextEditingController(text: 'v1');
  bool _actionBusy = false;
  Object? _actionError;

  @override
  void initState() {
    super.initState();
    final selectedQuota = widget.controller.selectedQuotaId ?? '';
    final selectedPool = widget.controller.selectedPoolId ?? '';
    _collQuotaId.text = selectedQuota;
    _collLookup = TextEditingController();
    _lienPoolId.text = selectedPool;
    _defaultQuotaId.text = selectedQuota;
    _defaultLookup = TextEditingController();
  }

  @override
  void dispose() {
    for (final controller in <TextEditingController>[
      _collQuotaId,
      _collParticipantId,
      _collType,
      _collDescription,
      _collValue,
      _collCurrency,
      _collScale,
      _collPolicy,
      _collLookup,
      _valuationValue,
      _valuationSource,
      _valuationAt,
      _lienPoolId,
      _lienPriority,
      _lienAmount,
      _defaultQuotaId,
      _defaultCollateralId,
      _defaultMissed,
      _defaultCurrency,
      _defaultScale,
      _defaultPolicy,
      _defaultLookup,
      _actionActor,
      _actionNote,
      _actionPolicy,
    ]) {
      controller.dispose();
    }
    super.dispose();
  }

  ApiException _localError(String code, String message) {
    return ApiException(statusCode: null, code: code, message: message);
  }

  Future<void> _createCollateral() async {
    final api = widget.controller.api;
    if (api == null) return;
    final scale = int.tryParse(_collScale.text.trim());
    if (scale == null || scale < 0 || scale > 9) {
      setState(
        () => _collError = _localError(
          'INVALID_SCALE',
          'Scale must be a whole number from 0 to 9.',
        ),
      );
      return;
    }
    int value;
    try {
      value = parseMajorToMinor(_collValue.text, scale);
    } on FormatException catch (error) {
      setState(() => _collError = _localError('INVALID_AMOUNT', error.message));
      return;
    }
    setState(() {
      _collBusy = true;
      _collError = null;
    });
    try {
      final collateral = await api.createCollateral(
        quotaId: _collQuotaId.text.trim(),
        participantId: _collParticipantId.text.trim(),
        collateralType: _collType.text.trim(),
        description: _collDescription.text.trim(),
        appraisedValue: Money(
          currency: _collCurrency.text.trim().toUpperCase(),
          amount: value,
          scale: scale,
        ),
        policyVersion: _collPolicy.text.trim(),
      );
      if (!mounted) return;
      widget.controller.rememberCollateral(collateral);
      await _loadCollateral(collateral.id);
      if (!mounted) return;
      setState(() => _collBusy = false);
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _collBusy = false;
        _collError = error;
      });
    }
  }

  Future<void> _loadCollateral([String? explicitId]) async {
    final api = widget.controller.api;
    if (api == null) return;
    final id = (explicitId ?? _collLookup.text).trim();
    if (id.isEmpty) {
      setState(
        () => _collLoadError = _localError(
          'COLLATERAL_ID_REQUIRED',
          'Enter a collateral id.',
        ),
      );
      return;
    }
    setState(() {
      _collLoadBusy = true;
      _collLoadError = null;
      _collateralActionError = null;
    });
    try {
      final detail = await api.getCollateral(id);
      final liens = await api.listLiens(id);
      if (!mounted) return;
      setState(() {
        _collLoadBusy = false;
        _collateral = detail.collateral;
        _valuations = detail.valuations;
        _liens = liens;
        _collLookup.text = detail.collateral.id;
        _defaultCollateralId.text = detail.collateral.id;
        _valuationValue.text = majorInputFromMoney(
          detail.collateral.appraisedValue,
        );
        _collCurrency.text = detail.collateral.appraisedValue.currency;
        _collScale.text = '${detail.collateral.appraisedValue.scale}';
        _collPolicy.text = detail.collateral.policyVersion;
        if (_defaultQuotaId.text.trim().isEmpty) {
          _defaultQuotaId.text = detail.collateral.quotaId;
        }
        if (_defaultCurrency.text.trim().isEmpty ||
            _defaultCurrency.text == 'TRY') {
          _defaultCurrency.text = detail.collateral.appraisedValue.currency;
          _defaultScale.text = '${detail.collateral.appraisedValue.scale}';
        }
      });
      widget.controller.rememberCollateral(detail.collateral);
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _collLoadBusy = false;
        _collLoadError = error;
      });
    }
  }

  Future<void> _refreshCollateral() async {
    final collateral = _collateral;
    final api = widget.controller.api;
    if (collateral == null || api == null) return;
    final detail = await api.getCollateral(collateral.id);
    final liens = await api.listLiens(collateral.id);
    if (!mounted) return;
    setState(() {
      _collateral = detail.collateral;
      _valuations = detail.valuations;
      _liens = liens;
    });
    widget.controller.rememberCollateral(detail.collateral);
  }

  Future<void> _recordValuation() async {
    final collateral = _collateral;
    final api = widget.controller.api;
    if (collateral == null || api == null) return;
    final scale = collateral.appraisedValue.scale;
    int value;
    try {
      value = parseMajorToMinor(_valuationValue.text, scale);
    } on FormatException catch (error) {
      setState(
        () => _valuationError = _localError('INVALID_AMOUNT', error.message),
      );
      return;
    }
    DateTime? valuedAt;
    final rawDate = _valuationAt.text.trim();
    if (rawDate.isNotEmpty) {
      valuedAt = DateTime.tryParse(rawDate);
      if (valuedAt == null) {
        setState(
          () => _valuationError = _localError(
            'INVALID_DATE',
            'Valued at must be an ISO-8601 date-time or empty for now.',
          ),
        );
        return;
      }
    }
    setState(() {
      _valuationBusy = true;
      _valuationError = null;
    });
    try {
      await api.recordValuation(
        collateralId: collateral.id,
        appraisedValue: Money(
          currency: collateral.appraisedValue.currency,
          amount: value,
          scale: scale,
        ),
        source: _valuationSource.text.trim(),
        valuedAt: valuedAt,
      );
      if (!mounted) return;
      await _refreshCollateral();
      if (!mounted) return;
      setState(() => _valuationBusy = false);
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _valuationBusy = false;
        _valuationError = error;
      });
    }
  }

  Future<void> _createLien() async {
    final collateral = _collateral;
    final api = widget.controller.api;
    if (collateral == null || api == null) return;
    final priority = int.tryParse(_lienPriority.text.trim());
    if (priority == null || priority <= 0) {
      setState(
        () => _lienError = _localError(
          'INVALID_PRIORITY',
          'Priority must be a positive whole number.',
        ),
      );
      return;
    }
    final scale = collateral.appraisedValue.scale;
    int amount;
    try {
      amount = parseMajorToMinor(_lienAmount.text, scale);
    } on FormatException catch (error) {
      setState(() => _lienError = _localError('INVALID_AMOUNT', error.message));
      return;
    }
    setState(() {
      _lienBusy = true;
      _lienError = null;
    });
    try {
      final lien = await api.createLien(
        collateralId: collateral.id,
        poolId: _lienPoolId.text.trim(),
        priority: priority,
        amount: Money(
          currency: collateral.appraisedValue.currency,
          amount: amount,
          scale: scale,
        ),
      );
      if (!mounted) return;
      setState(() {
        _lienBusy = false;
        _liens = <LienInfo>[..._liens, lien];
        _lienPriority.text = '${priority + 1}';
      });
      if (_lienPoolId.text.trim().isNotEmpty) {
        widget.controller.selectPool(_lienPoolId.text.trim());
      }
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _lienBusy = false;
        _lienError = error;
      });
    }
  }

  Future<void> _releaseLien(LienInfo lien) async {
    final api = widget.controller.api;
    final collateral = _collateral;
    if (api == null || collateral == null) return;
    setState(() {
      _releasingLienId = lien.id;
      _lienError = null;
    });
    try {
      final updated = await api.releaseLien(lien.id);
      if (!mounted) return;
      setState(() {
        _releasingLienId = null;
        _liens = _liens
            .map((item) => item.id == updated.id ? updated : item)
            .toList(growable: false);
      });
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _releasingLienId = null;
        _lienError = error;
      });
    }
  }

  Future<void> _releaseCollateral() async {
    final collateral = _collateral;
    final api = widget.controller.api;
    if (collateral == null || api == null) return;
    setState(() {
      _releaseBusy = true;
      _collateralActionError = null;
    });
    try {
      final updated = await api.releaseCollateral(collateral.id);
      if (!mounted) return;
      setState(() {
        _releaseBusy = false;
        _collateral = updated;
      });
      widget.controller.rememberCollateral(updated);
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _releaseBusy = false;
        _collateralActionError = error;
      });
    }
  }

  Future<void> _openDefault() async {
    final api = widget.controller.api;
    if (api == null) return;
    final scale = int.tryParse(_defaultScale.text.trim());
    if (scale == null || scale < 0 || scale > 9) {
      setState(
        () => _defaultError = _localError(
          'INVALID_SCALE',
          'Scale must be a whole number from 0 to 9.',
        ),
      );
      return;
    }
    int missed;
    try {
      missed = parseMajorToMinor(_defaultMissed.text, scale);
    } on FormatException catch (error) {
      setState(
        () => _defaultError = _localError('INVALID_AMOUNT', error.message),
      );
      return;
    }
    setState(() {
      _defaultBusy = true;
      _defaultError = null;
    });
    try {
      final record = await api.openDefault(
        quotaId: _defaultQuotaId.text.trim(),
        collateralId: _defaultCollateralId.text.trim(),
        missedAmount: Money(
          currency: _defaultCurrency.text.trim().toUpperCase(),
          amount: missed,
          scale: scale,
        ),
        policyVersion: _defaultPolicy.text.trim(),
        reasonCode: _defaultReason,
      );
      if (!mounted) return;
      setState(() {
        _defaultBusy = false;
        _defaultRecord = record;
        _defaultLookup.text = record.id;
      });
      widget.controller.rememberDefault(record);
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _defaultBusy = false;
        _defaultError = error;
      });
    }
  }

  Future<void> _loadDefault() async {
    final api = widget.controller.api;
    if (api == null) return;
    final id = _defaultLookup.text.trim();
    if (id.isEmpty) {
      setState(
        () => _defaultLoadError = _localError(
          'DEFAULT_ID_REQUIRED',
          'Enter a default id.',
        ),
      );
      return;
    }
    setState(() {
      _defaultLoadBusy = true;
      _defaultLoadError = null;
      _actionError = null;
    });
    try {
      final record = await api.getDefault(id);
      if (!mounted) return;
      setState(() {
        _defaultLoadBusy = false;
        _defaultRecord = record;
        _defaultLookup.text = record.id;
        if (record.collateralId.isNotEmpty) {
          _defaultCollateralId.text = record.collateralId;
        }
        _defaultQuotaId.text = record.quotaId;
      });
      widget.controller.rememberDefault(record);
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _defaultLoadBusy = false;
        _defaultLoadError = error;
      });
    }
  }

  Future<void> _recordDefaultAction() async {
    final record = _defaultRecord;
    final api = widget.controller.api;
    if (record == null || api == null) return;
    setState(() {
      _actionBusy = true;
      _actionError = null;
    });
    try {
      await api.recordDefaultAction(
        defaultId: record.id,
        actionType: _actionType,
        actorRef: _actionActor.text.trim(),
        policyVersion: _actionPolicy.text.trim(),
        note: _actionNote.text.trim(),
      );
      if (!mounted) return;
      final updated = await api.getDefault(record.id);
      if (!mounted) return;
      setState(() {
        _actionBusy = false;
        _defaultRecord = updated;
        _actionNote.clear();
      });
      widget.controller.rememberDefault(updated);
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _actionBusy = false;
        _actionError = error;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        _buildCollateralCard(),
        if (_collateral != null) ...<Widget>[
          const SizedBox(height: 16),
          _buildLienCard(),
        ],
        const SizedBox(height: 16),
        _buildDefaultsCard(),
      ],
    );
  }

  Widget _buildCollateralCard() {
    final collateral = _collateral;
    return SectionCard(
      title: 'Collateral',
      subtitle: 'Register collateral for a quota, load it by id, record immutable valuations, and release it when no active liens remain.',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Wrap(
            spacing: 12,
            runSpacing: 12,
            children: <Widget>[
              _field(
                320,
                TextField(
                  controller: _collQuotaId,
                  enabled: !_collBusy,
                  decoration: const InputDecoration(labelText: 'Quota id'),
                ),
              ),
              _field(
                320,
                TextField(
                  controller: _collParticipantId,
                  enabled: !_collBusy,
                  decoration: const InputDecoration(
                    labelText: 'Participant id',
                  ),
                ),
              ),
              _field(
                160,
                TextField(
                  controller: _collType,
                  enabled: !_collBusy,
                  decoration: const InputDecoration(
                    labelText: 'Collateral type',
                    hintText: 'PROPERTY',
                  ),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _collValue,
                  enabled: !_collBusy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: const InputDecoration(
                    labelText: 'Appraised value',
                  ),
                ),
              ),
              _field(
                105,
                TextField(
                  controller: _collCurrency,
                  enabled: !_collBusy,
                  decoration: const InputDecoration(labelText: 'Currency'),
                ),
              ),
              _field(
                95,
                TextField(
                  controller: _collScale,
                  enabled: !_collBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Scale'),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _collPolicy,
                  enabled: !_collBusy,
                  decoration: const InputDecoration(
                    labelText: 'Policy version',
                  ),
                ),
              ),
              _field(
                260,
                TextField(
                  controller: _collDescription,
                  enabled: !_collBusy,
                  decoration: const InputDecoration(
                    labelText: 'Description (optional)',
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 14),
          FilledButton.icon(
            onPressed: _collBusy ? null : _createCollateral,
            icon: _collBusy
                ? const InlineSpinner(size: 16)
                : const Icon(Icons.add_home_work_outlined, size: 18),
            label: Text(_collBusy ? 'Creating' : 'Create collateral'),
          ),
          if (_collError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _collError!),
          ],
          const SizedBox(height: 18),
          const Divider(),
          const SizedBox(height: 14),
          Row(
            crossAxisAlignment: CrossAxisAlignment.end,
            children: <Widget>[
              Expanded(
                child: TextField(
                  controller: _collLookup,
                  enabled: !_collLoadBusy,
                  decoration: const InputDecoration(
                    labelText: 'Collateral id lookup',
                    prefixIcon: Icon(Icons.fingerprint_rounded, size: 18),
                  ),
                  onSubmitted: (_) => _loadCollateral(),
                ),
              ),
              const SizedBox(width: 10),
              OutlinedButton.icon(
                onPressed: _collLoadBusy ? null : () => _loadCollateral(),
                icon: const Icon(Icons.search_rounded, size: 17),
                label: const Text('Load collateral'),
              ),
            ],
          ),
          if (_collLoadError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(
              error: _collLoadError!,
              onRetry: () => _loadCollateral(),
            ),
          ],
          const SizedBox(height: 14),
          if (collateral == null)
            const EmptyState(
              icon: Icons.home_work_outlined,
              title: 'No collateral loaded',
              message: 'Create a collateral record or load one by id to manage valuations, liens, and release.',
            )
          else ...<Widget>[
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    '${collateral.collateralType} · ${collateral.id}',
                    style: Theme.of(context).textTheme.titleMedium,
                    overflow: TextOverflow.ellipsis,
                  ),
                ),
                StatusChip(label: collateral.state),
              ],
            ),
            const SizedBox(height: 12),
            InfoGrid(
              entries: <InfoEntry>[
                InfoEntry(
                  'Appraised value',
                  formatMoney(collateral.appraisedValue),
                ),
                InfoEntry(
                  'Quota id',
                  CodeBadge(
                    value: collateral.quotaId,
                    copyable: true,
                    label: 'Quota',
                    copyLabel: 'Quota id',
                  ),
                ),
                InfoEntry(
                  'Participant id',
                  CodeBadge(
                    value: collateral.participantId,
                    copyable: true,
                    label: 'Participant',
                    copyLabel: 'Participant id',
                  ),
                ),
                InfoEntry('Policy version', collateral.policyVersion),
                InfoEntry(
                  'Description',
                  collateral.description.isEmpty ? '—' : collateral.description,
                ),
                InfoEntry('Updated', formatTimestamp(collateral.updatedAt)),
              ],
            ),
            const SizedBox(height: 12),
            OutlinedButton.icon(
              onPressed: _releaseBusy ? null : _releaseCollateral,
              icon: _releaseBusy
                  ? const InlineSpinner(size: 16)
                  : const Icon(Icons.lock_open_rounded, size: 17),
              label: const Text('Release collateral'),
            ),
            if (_collateralActionError != null) ...<Widget>[
              const SizedBox(height: 12),
              ApiErrorPanel(error: _collateralActionError!),
            ],
            const SizedBox(height: 16),
            const Divider(),
            const SizedBox(height: 14),
            Text(
              'Valuations (${_valuations.length})',
              style: Theme.of(context).textTheme.titleMedium,
            ),
            const SizedBox(height: 8),
            if (_valuations.isEmpty)
              Text(
                'No valuation rows returned yet.',
                style: Theme.of(context).textTheme.bodySmall,
              )
            else
              SingleChildScrollView(
                scrollDirection: Axis.horizontal,
                child: DataTable(
                  headingRowHeight: 38,
                  dataRowMinHeight: 40,
                  dataRowMaxHeight: 48,
                  columnSpacing: 22,
                  columns: const <DataColumn>[
                    DataColumn(label: Text('Valued at')),
                    DataColumn(label: Text('Value')),
                    DataColumn(label: Text('Source')),
                  ],
                  rows: <DataRow>[
                    for (final valuation in _valuations)
                      DataRow(
                        cells: <DataCell>[
                          DataCell(Text(formatTimestamp(valuation.valuedAt))),
                          DataCell(Text(formatMoney(valuation.appraisedValue))),
                          DataCell(Text(valuation.source)),
                        ],
                      ),
                  ],
                ),
              ),
            const SizedBox(height: 14),
            Wrap(
              spacing: 12,
              runSpacing: 12,
              children: <Widget>[
                _field(
                  150,
                  TextField(
                    controller: _valuationValue,
                    enabled: !_valuationBusy,
                    keyboardType: const TextInputType.numberWithOptions(
                      decimal: true,
                    ),
                    decoration: const InputDecoration(labelText: 'New value'),
                  ),
                ),
                _field(
                  220,
                  TextField(
                    controller: _valuationSource,
                    enabled: !_valuationBusy,
                    decoration: const InputDecoration(
                      labelText: 'Valuation source',
                    ),
                  ),
                ),
                _field(
                  250,
                  TextField(
                    controller: _valuationAt,
                    enabled: !_valuationBusy,
                    decoration: const InputDecoration(
                      labelText: 'Valued at (optional)',
                      hintText: 'Defaults to now',
                    ),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 10),
            OutlinedButton.icon(
              onPressed: _valuationBusy ? null : _recordValuation,
              icon: _valuationBusy
                  ? const InlineSpinner(size: 16)
                  : const Icon(Icons.price_check_rounded, size: 17),
              label: const Text('Record valuation'),
            ),
            if (_valuationError != null) ...<Widget>[
              const SizedBox(height: 12),
              ApiErrorPanel(error: _valuationError!),
            ],
          ],
        ],
      ),
    );
  }

  Widget _buildLienCard() {
    final collateral = _collateral!;
    return SectionCard(
      title: 'Liens',
      subtitle: 'Active liens count toward collateral-gate coverage. Priority is unique among active liens and total active liens cannot exceed appraised value.',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (_liens.isEmpty)
            Text(
              'No liens on this collateral.',
              style: Theme.of(context).textTheme.bodySmall,
            )
          else
            SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: DataTable(
                headingRowHeight: 38,
                dataRowMinHeight: 44,
                dataRowMaxHeight: 52,
                columnSpacing: 20,
                columns: const <DataColumn>[
                  DataColumn(label: Text('Priority')),
                  DataColumn(label: Text('Pool id')),
                  DataColumn(label: Text('Amount')),
                  DataColumn(label: Text('Status')),
                  DataColumn(label: Text('Created')),
                  DataColumn(label: Text('')),
                ],
                rows: <DataRow>[
                  for (final lien in _liens)
                    DataRow(
                      cells: <DataCell>[
                        DataCell(Text('${lien.priority}')),
                        DataCell(
                          Text(
                            lien.poolId,
                            style: const TextStyle(
                              fontFamily: 'monospace',
                              fontSize: 11.5,
                            ),
                          ),
                        ),
                        DataCell(Text(formatMoney(lien.amount))),
                        DataCell(StatusChip(label: lien.status)),
                        DataCell(Text(formatTimestamp(lien.createdAt))),
                        DataCell(
                          lien.status == 'LIEN_STATUS_ACTIVE'
                              ? TextButton(
                                  onPressed: _releasingLienId == null
                                      ? () => _releaseLien(lien)
                                      : null,
                                  child: _releasingLienId == lien.id
                                      ? const InlineSpinner(size: 14)
                                      : const Text('Release'),
                                )
                              : const SizedBox.shrink(),
                        ),
                      ],
                    ),
                ],
              ),
            ),
          const SizedBox(height: 14),
          Wrap(
            spacing: 12,
            runSpacing: 12,
            children: <Widget>[
              _field(
                320,
                TextField(
                  controller: _lienPoolId,
                  enabled: !_lienBusy,
                  decoration: const InputDecoration(labelText: 'Pool id'),
                ),
              ),
              _field(
                120,
                TextField(
                  controller: _lienPriority,
                  enabled: !_lienBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Priority'),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _lienAmount,
                  enabled: !_lienBusy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: InputDecoration(
                    labelText: 'Lien amount',
                    suffixText: collateral.appraisedValue.currency,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),
          FilledButton.icon(
            onPressed: _lienBusy ? null : _createLien,
            icon: _lienBusy
                ? const InlineSpinner(size: 16)
                : const Icon(Icons.gavel_rounded, size: 17),
            label: const Text('Create lien'),
          ),
          if (_lienError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _lienError!),
          ],
        ],
      ),
    );
  }

  Widget _buildDefaultsCard() {
    final record = _defaultRecord;
    return SectionCard(
      title: 'Defaults & escalation',
      subtitle: 'Open one unresolved default per quota, then record audited actions that drive default and collateral state.',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Wrap(
            spacing: 12,
            runSpacing: 12,
            children: <Widget>[
              _field(
                320,
                TextField(
                  controller: _defaultQuotaId,
                  enabled: !_defaultBusy,
                  decoration: const InputDecoration(labelText: 'Quota id'),
                ),
              ),
              _field(
                320,
                TextField(
                  controller: _defaultCollateralId,
                  enabled: !_defaultBusy,
                  decoration: const InputDecoration(
                    labelText: 'Collateral id (optional)',
                  ),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _defaultMissed,
                  enabled: !_defaultBusy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: const InputDecoration(labelText: 'Missed amount'),
                ),
              ),
              _field(
                105,
                TextField(
                  controller: _defaultCurrency,
                  enabled: !_defaultBusy,
                  decoration: const InputDecoration(labelText: 'Currency'),
                ),
              ),
              _field(
                95,
                TextField(
                  controller: _defaultScale,
                  enabled: !_defaultBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Scale'),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _defaultPolicy,
                  enabled: !_defaultBusy,
                  decoration: const InputDecoration(
                    labelText: 'Policy version',
                  ),
                ),
              ),
              _field(
                230,
                DropdownButtonFormField<String>(
                  isExpanded: true,
                  initialValue: _defaultReason,
                  decoration: const InputDecoration(labelText: 'Reason code'),
                  items: const <DropdownMenuItem<String>>[
                    DropdownMenuItem(
                      value: 'REASON_CODE_COLLATERAL_DEFAULT',
                      child: Text('COLLATERAL_DEFAULT'),
                    ),
                    DropdownMenuItem(
                      value: 'REASON_CODE_DEFAULT_ESCALATION',
                      child: Text('DEFAULT_ESCALATION'),
                    ),
                    DropdownMenuItem(
                      value: 'REASON_CODE_ENFORCEMENT',
                      child: Text('ENFORCEMENT'),
                    ),
                  ],
                  onChanged: _defaultBusy
                      ? null
                      : (value) {
                          if (value != null) {
                            setState(() => _defaultReason = value);
                          }
                        },
                ),
              ),
            ],
          ),
          const SizedBox(height: 14),
          FilledButton.icon(
            onPressed: _defaultBusy ? null : _openDefault,
            icon: _defaultBusy
                ? const InlineSpinner(size: 16)
                : const Icon(Icons.report_problem_outlined, size: 18),
            label: Text(_defaultBusy ? 'Opening' : 'Open default'),
          ),
          if (_defaultError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _defaultError!),
          ],
          const SizedBox(height: 18),
          const Divider(),
          const SizedBox(height: 14),
          Row(
            crossAxisAlignment: CrossAxisAlignment.end,
            children: <Widget>[
              Expanded(
                child: TextField(
                  controller: _defaultLookup,
                  enabled: !_defaultLoadBusy,
                  decoration: const InputDecoration(
                    labelText: 'Default id lookup',
                    prefixIcon: Icon(Icons.fingerprint_rounded, size: 18),
                  ),
                  onSubmitted: (_) => _loadDefault(),
                ),
              ),
              const SizedBox(width: 10),
              OutlinedButton.icon(
                onPressed: _defaultLoadBusy ? null : _loadDefault,
                icon: const Icon(Icons.search_rounded, size: 17),
                label: const Text('Load default'),
              ),
            ],
          ),
          if (_defaultLoadError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _defaultLoadError!),
          ],
          const SizedBox(height: 14),
          if (record == null)
            const EmptyState(
              icon: Icons.report_outlined,
              title: 'No default loaded',
              message: 'Open a default for a quota or load one by id to see its state, reason codes, and action trail.',
            )
          else ...<Widget>[
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    'Default ${record.id}',
                    style: Theme.of(context).textTheme.titleMedium,
                    overflow: TextOverflow.ellipsis,
                  ),
                ),
                StatusChip(label: record.state),
              ],
            ),
            const SizedBox(height: 10),
            ReasonRow(
              reasonCode: record.reasonCode,
              policyVersion: record.policyVersion,
            ),
            const SizedBox(height: 12),
            InfoGrid(
              entries: <InfoEntry>[
                InfoEntry(
                  'Quota id',
                  CodeBadge(
                    value: record.quotaId,
                    copyable: true,
                    label: 'Quota',
                    copyLabel: 'Quota id',
                  ),
                ),
                InfoEntry(
                  'Collateral id',
                  record.collateralId.isEmpty
                      ? const Text('—')
                      : CodeBadge(
                          value: record.collateralId,
                          copyable: true,
                          label: 'Collateral',
                          copyLabel: 'Collateral id',
                        ),
                ),
                InfoEntry('Missed amount', formatMoney(record.missedAmount)),
                InfoEntry('Opened', formatTimestamp(record.openedAt)),
                InfoEntry('Resolved', formatTimestamp(record.resolvedAt)),
                InfoEntry(
                  'Default id',
                  CodeBadge(
                    value: record.id,
                    copyable: true,
                    label: 'Default',
                    copyLabel: 'Default id',
                  ),
                ),
              ],
            ),
            const SizedBox(height: 16),
            Text(
              'Action trail (${record.actions.length})',
              style: Theme.of(context).textTheme.titleMedium,
            ),
            const SizedBox(height: 8),
            if (record.actions.isEmpty)
              Text(
                'No actions recorded yet.',
                style: Theme.of(context).textTheme.bodySmall,
              )
            else
              SingleChildScrollView(
                scrollDirection: Axis.horizontal,
                child: DataTable(
                  headingRowHeight: 38,
                  dataRowMinHeight: 44,
                  dataRowMaxHeight: 54,
                  columnSpacing: 20,
                  columns: const <DataColumn>[
                    DataColumn(label: Text('Action')),
                    DataColumn(label: Text('Status')),
                    DataColumn(label: Text('Actor')),
                    DataColumn(label: Text('Performed')),
                    DataColumn(label: Text('Reason')),
                    DataColumn(label: Text('Note')),
                  ],
                  rows: <DataRow>[
                    for (final action in record.actions)
                      DataRow(
                        cells: <DataCell>[
                          DataCell(Text(enumLabel(action.actionType))),
                          DataCell(StatusChip(label: action.status)),
                          DataCell(Text(action.actorRef)),
                          DataCell(Text(formatTimestamp(action.performedAt))),
                          DataCell(
                            Text(
                              formatReason(action.reasonCode),
                              style: const TextStyle(fontSize: 11.5),
                            ),
                          ),
                          DataCell(
                            Text(action.note.isEmpty ? '—' : action.note),
                          ),
                        ],
                      ),
                  ],
                ),
              ),
            const SizedBox(height: 16),
            const Divider(),
            const SizedBox(height: 14),
            Wrap(
              spacing: 12,
              runSpacing: 12,
              children: <Widget>[
                _field(
                  230,
                  DropdownButtonFormField<String>(
                    isExpanded: true,
                    initialValue: _actionType,
                    decoration: const InputDecoration(labelText: 'Action type'),
                    items: const <DropdownMenuItem<String>>[
                      DropdownMenuItem(
                        value: 'DEFAULT_ACTION_TYPE_NOTICE',
                        child: Text('Notice'),
                      ),
                      DropdownMenuItem(
                        value: 'DEFAULT_ACTION_TYPE_RESTRUCTURE',
                        child: Text('Restructure'),
                      ),
                      DropdownMenuItem(
                        value: 'DEFAULT_ACTION_TYPE_REVALUATION',
                        child: Text('Revaluation'),
                      ),
                      DropdownMenuItem(
                        value: 'DEFAULT_ACTION_TYPE_LIEN_HARDENING',
                        child: Text('Lien hardening'),
                      ),
                      DropdownMenuItem(
                        value: 'DEFAULT_ACTION_TYPE_ENFORCEMENT',
                        child: Text('Enforcement'),
                      ),
                      DropdownMenuItem(
                        value: 'DEFAULT_ACTION_TYPE_LIQUIDATION',
                        child: Text('Liquidation'),
                      ),
                      DropdownMenuItem(
                        value: 'DEFAULT_ACTION_TYPE_RESOLUTION',
                        child: Text('Resolution'),
                      ),
                    ],
                    onChanged: _actionBusy
                        ? null
                        : (value) {
                            if (value != null) {
                              setState(() => _actionType = value);
                            }
                          },
                  ),
                ),
                _field(
                  190,
                  TextField(
                    controller: _actionActor,
                    enabled: !_actionBusy,
                    decoration: const InputDecoration(labelText: 'Actor ref'),
                  ),
                ),
                _field(
                  150,
                  TextField(
                    controller: _actionPolicy,
                    enabled: !_actionBusy,
                    decoration: const InputDecoration(
                      labelText: 'Policy version',
                    ),
                  ),
                ),
                _field(
                  280,
                  TextField(
                    controller: _actionNote,
                    enabled: !_actionBusy,
                    decoration: const InputDecoration(
                      labelText: 'Note (optional)',
                    ),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 12),
            FilledButton.icon(
              onPressed: _actionBusy ? null : _recordDefaultAction,
              icon: _actionBusy
                  ? const InlineSpinner(size: 16)
                  : const Icon(Icons.playlist_add_check_rounded, size: 18),
              label: Text(_actionBusy ? 'Recording' : 'Record default action'),
            ),
            if (_actionError != null) ...<Widget>[
              const SizedBox(height: 12),
              ApiErrorPanel(error: _actionError!),
            ],
            const SizedBox(height: 8),
            Text(
              'Notice, restructure, enforcement, liquidation, and resolution move default and linked collateral state. Revaluation and lien hardening keep the current state.',
              style: Theme.of(context).textTheme.bodySmall,
            ),
          ],
        ],
      ),
    );
  }

  Widget _field(double width, Widget child) =>
      SizedBox(width: width, child: child);
}
