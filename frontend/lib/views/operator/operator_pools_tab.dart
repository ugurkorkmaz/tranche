import 'package:material_ui/material_ui.dart';

import '../../core/api_exception.dart';
import '../../core/formatting.dart';
import '../../core/models.dart';
import '../../core/money.dart';
import '../../state/app_controller.dart';
import '../../theme/app_theme.dart';
import '../../widgets/ui.dart';

class OperatorPoolsTab extends StatefulWidget {
  const OperatorPoolsTab({super.key, required this.controller});

  final AppController controller;

  @override
  State<OperatorPoolsTab> createState() => _OperatorPoolsTabState();
}

class _OperatorPoolsTabState extends State<OperatorPoolsTab> {
  final _poolCode = TextEditingController();
  final _poolName = TextEditingController();
  final _poolCurrency = TextEditingController(text: 'TRY');
  final _poolScale = TextEditingController(text: '2');
  final _poolPolicy = TextEditingController(text: 'v1');
  final _poolBranch = TextEditingController();
  final _startsOn = TextEditingController(text: dateInput(DateTime.now()));
  final _endsOn = TextEditingController();
  String _poolStrategy = 'DELIVERY_STRATEGY_LOTTERY';
  bool _poolBusy = false;
  Object? _poolFormError;
  Object? _poolActionError;
  bool _poolActionBusy = false;
  PoolInfo? _pool;

  late final TextEditingController _poolLookup;

  late final TextEditingController _quotaPoolId;
  final _quotaNo = TextEditingController(text: 'Q-101');
  final _participantId = TextEditingController(
    text: '11111111-1111-1111-1111-111111111111',
  );
  final _quotaCurrency = TextEditingController(text: 'TRY');
  final _quotaScale = TextEditingController(text: '2');
  final _quotaTarget = TextEditingController(text: '12000.00');
  final _quotaInstallment = TextEditingController(text: '1000.00');
  final _quotaCount = TextEditingController(text: '12');
  final _quotaTargetPeriod = TextEditingController(text: '3');
  final _quotaPolicy = TextEditingController(text: 'v1');
  final _quotaBranch = TextEditingController();
  String _quotaStrategy = 'DELIVERY_STRATEGY_UNSPECIFIED';
  bool _quotaBusy = false;
  Object? _quotaError;
  QuotaInfo? _quota;
  late final TextEditingController _quotaLookup;
  String _quotaTargetState = 'QUOTA_STATE_ACTIVE';
  bool _transitionBusy = false;
  Object? _transitionError;

  late final TextEditingController _drawPoolId;
  final _drawPeriod = TextEditingController(text: '1');
  final _drawNo = TextEditingController(text: '1');
  final _drawSeed = TextEditingController(text: 'tranche-demo-seed');
  final _drawAlgorithm = TextEditingController(text: 'sha256-fisher-yates-v1');
  final _drawPolicy = TextEditingController(text: 'v1');
  bool _drawBusy = false;
  Object? _drawError;
  LotteryDrawInfo? _draw;

  @override
  void initState() {
    super.initState();
    final selectedPool = widget.controller.selectedPoolId ?? '';
    final selectedQuota = widget.controller.selectedQuotaId ?? '';
    _poolLookup = TextEditingController(text: selectedPool);
    _quotaPoolId = TextEditingController(text: selectedPool);
    _quotaLookup = TextEditingController(text: selectedQuota);
    _drawPoolId = TextEditingController(text: selectedPool);
  }

  @override
  void dispose() {
    for (final controller in <TextEditingController>[
      _poolCode,
      _poolName,
      _poolCurrency,
      _poolScale,
      _poolPolicy,
      _poolBranch,
      _startsOn,
      _endsOn,
      _poolLookup,
      _quotaPoolId,
      _quotaNo,
      _participantId,
      _quotaCurrency,
      _quotaScale,
      _quotaTarget,
      _quotaInstallment,
      _quotaCount,
      _quotaTargetPeriod,
      _quotaPolicy,
      _quotaBranch,
      _quotaLookup,
      _drawPoolId,
      _drawPeriod,
      _drawNo,
      _drawSeed,
      _drawAlgorithm,
      _drawPolicy,
    ]) {
      controller.dispose();
    }
    super.dispose();
  }

  ApiException _localError(String code, String message) {
    return ApiException(statusCode: null, code: code, message: message);
  }

  void _applyPool(PoolInfo pool, {bool remember = true}) {
    _pool = pool;
    _poolLookup.text = pool.id;
    _quotaPoolId.text = pool.id;
    _drawPoolId.text = pool.id;
    _quotaCurrency.text = pool.currency;
    _quotaScale.text = '${pool.scale}';
    _quotaPolicy.text = pool.policyVersion;
    _drawPolicy.text = pool.policyVersion;
    if (remember) widget.controller.rememberPool(pool);
  }

  Future<void> _createPool() async {
    final api = widget.controller.api;
    if (api == null) return;
    final scale = int.tryParse(_poolScale.text.trim());
    if (scale == null || scale < 0 || scale > 9) {
      setState(
        () => _poolFormError = _localError(
          'INVALID_SCALE',
          'Scale must be a whole number from 0 to 9.',
        ),
      );
      return;
    }
    setState(() {
      _poolBusy = true;
      _poolFormError = null;
      _poolActionError = null;
    });
    try {
      final pool = await api.createPool(
        code: _poolCode.text.trim(),
        name: _poolName.text.trim(),
        currency: _poolCurrency.text.trim().toUpperCase(),
        scale: scale,
        deliveryStrategy: _poolStrategy,
        policyVersion: _poolPolicy.text.trim(),
        branchId: _poolBranch.text.trim(),
        startsOn: _startsOn.text.trim(),
        endsOn: _endsOn.text.trim(),
      );
      if (!mounted) return;
      setState(() {
        _poolBusy = false;
        _applyPool(pool);
      });
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _poolBusy = false;
        _poolFormError = error;
      });
    }
  }

  Future<void> _loadPool([String? explicitId]) async {
    final api = widget.controller.api;
    if (api == null) return;
    final id = (explicitId ?? _poolLookup.text).trim();
    if (id.isEmpty) {
      setState(
        () => _poolActionError = _localError(
          'POOL_ID_REQUIRED',
          'Enter a pool id.',
        ),
      );
      return;
    }
    setState(() {
      _poolActionBusy = true;
      _poolActionError = null;
    });
    try {
      final pool = await api.getPool(id);
      if (!mounted) return;
      setState(() {
        _poolActionBusy = false;
        _applyPool(pool);
      });
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _poolActionBusy = false;
        _poolActionError = error;
      });
    }
  }

  Future<void> _poolAction({required bool activate}) async {
    final api = widget.controller.api;
    final pool = _pool;
    if (api == null || pool == null) return;
    setState(() {
      _poolActionBusy = true;
      _poolActionError = null;
    });
    try {
      final updated = activate
          ? await api.activatePool(pool.id)
          : await api.closePool(pool.id);
      if (!mounted) return;
      setState(() {
        _poolActionBusy = false;
        _applyPool(updated);
      });
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _poolActionBusy = false;
        _poolActionError = error;
      });
    }
  }

  Future<void> _createQuota() async {
    final api = widget.controller.api;
    if (api == null) return;
    final scale = int.tryParse(_quotaScale.text.trim());
    final count = int.tryParse(_quotaCount.text.trim());
    final targetPeriod = int.tryParse(_quotaTargetPeriod.text.trim());
    if (scale == null || scale < 0 || scale > 9) {
      setState(
        () => _quotaError = _localError(
          'INVALID_SCALE',
          'Scale must be a whole number from 0 to 9.',
        ),
      );
      return;
    }
    int target;
    int installment;
    try {
      target = parseMajorToMinor(_quotaTarget.text, scale);
      installment = parseMajorToMinor(_quotaInstallment.text, scale);
    } on FormatException catch (error) {
      setState(
        () => _quotaError = _localError('INVALID_AMOUNT', error.message),
      );
      return;
    }
    if (count == null ||
        count <= 0 ||
        targetPeriod == null ||
        targetPeriod <= 0) {
      setState(
        () => _quotaError = _localError(
          'INVALID_TERM',
          'Installment count and target period must be positive whole numbers.',
        ),
      );
      return;
    }
    final currency = _quotaCurrency.text.trim().toUpperCase();
    setState(() {
      _quotaBusy = true;
      _quotaError = null;
      _transitionError = null;
    });
    try {
      final quota = await api.createQuota(
        poolId: _quotaPoolId.text.trim(),
        quotaNo: _quotaNo.text.trim(),
        participantId: _participantId.text.trim(),
        targetAmount: Money(currency: currency, amount: target, scale: scale),
        installmentAmount: Money(
          currency: currency,
          amount: installment,
          scale: scale,
        ),
        installmentCount: count,
        targetPeriod: targetPeriod,
        deliveryStrategy: _quotaStrategy,
        policyVersion: _quotaPolicy.text.trim(),
        branchId: _quotaBranch.text.trim(),
      );
      if (!mounted) return;
      setState(() {
        _quotaBusy = false;
        _quota = quota;
        _quotaLookup.text = quota.id;
        _drawPoolId.text = quota.poolId;
      });
      widget.controller.rememberQuota(quota);
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _quotaBusy = false;
        _quotaError = error;
      });
    }
  }

  Future<void> _loadQuota() async {
    final api = widget.controller.api;
    if (api == null) return;
    final id = _quotaLookup.text.trim();
    if (id.isEmpty) {
      setState(
        () => _transitionError = _localError(
          'QUOTA_ID_REQUIRED',
          'Enter a quota id.',
        ),
      );
      return;
    }
    setState(() {
      _quotaBusy = true;
      _transitionError = null;
    });
    try {
      final quota = await api.getQuota(id);
      if (!mounted) return;
      setState(() {
        _quotaBusy = false;
        _quota = quota;
        _drawPoolId.text = quota.poolId;
      });
      widget.controller.rememberQuota(quota);
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _quotaBusy = false;
        _transitionError = error;
      });
    }
  }

  Future<void> _transitionQuota() async {
    final api = widget.controller.api;
    final quota = _quota;
    if (api == null || quota == null) return;
    setState(() {
      _transitionBusy = true;
      _transitionError = null;
    });
    try {
      final updated = await api.transitionQuotaState(
        quota.id,
        _quotaTargetState,
      );
      if (!mounted) return;
      setState(() {
        _transitionBusy = false;
        _quota = updated;
      });
      widget.controller.rememberQuota(updated);
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _transitionBusy = false;
        _transitionError = error;
      });
    }
  }

  Future<void> _runDraw() async {
    final api = widget.controller.api;
    if (api == null) return;
    final period = int.tryParse(_drawPeriod.text.trim());
    final drawNo = int.tryParse(_drawNo.text.trim());
    if (period == null || period <= 0 || drawNo == null || drawNo <= 0) {
      setState(
        () => _drawError = _localError(
          'INVALID_DRAW',
          'Period and draw number must be positive whole numbers.',
        ),
      );
      return;
    }
    setState(() {
      _drawBusy = true;
      _drawError = null;
    });
    try {
      final draw = await api.runDraw(
        poolId: _drawPoolId.text.trim(),
        period: period,
        drawNo: drawNo,
        seed: _drawSeed.text,
        algorithm: _drawAlgorithm.text.trim(),
        policyVersion: _drawPolicy.text.trim(),
      );
      if (!mounted) return;
      setState(() {
        _drawBusy = false;
        _draw = draw;
      });
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _drawBusy = false;
        _drawError = error;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        _buildPoolCard(),
        const SizedBox(height: 16),
        _buildQuotaCard(),
        const SizedBox(height: 16),
        _buildDrawCard(),
      ],
    );
  }

  Widget _buildPoolCard() {
    return SectionCard(
      title: 'Pools',
      subtitle: 'Create a pool, activate or close it, and load a pool by id.',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Wrap(
            spacing: 12,
            runSpacing: 12,
            children: <Widget>[
              _field(
                170,
                TextField(
                  controller: _poolCode,
                  enabled: !_poolBusy,
                  decoration: const InputDecoration(
                    labelText: 'Code',
                    hintText: 'DEMO-POOL-1',
                  ),
                ),
              ),
              _field(
                230,
                TextField(
                  controller: _poolName,
                  enabled: !_poolBusy,
                  decoration: const InputDecoration(
                    labelText: 'Name',
                    hintText: 'Demo savings pool',
                  ),
                ),
              ),
              _field(
                160,
                DropdownButtonFormField<String>(
                  isExpanded: true,
                  initialValue: _poolStrategy,
                  decoration: const InputDecoration(labelText: 'Strategy'),
                  items: const <DropdownMenuItem<String>>[
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_LOTTERY',
                      child: Text('Lottery'),
                    ),
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_SEQUENTIAL',
                      child: Text('Sequential'),
                    ),
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_SPLIT',
                      child: Text('Split'),
                    ),
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_ACCELERATED',
                      child: Text('Accelerated'),
                    ),
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_REVISED',
                      child: Text('Revised'),
                    ),
                  ],
                  onChanged: _poolBusy
                      ? null
                      : (value) {
                          if (value != null) {
                            setState(() => _poolStrategy = value);
                          }
                        },
                ),
              ),
              _field(
                105,
                TextField(
                  controller: _poolCurrency,
                  enabled: !_poolBusy,
                  decoration: const InputDecoration(labelText: 'Currency'),
                ),
              ),
              _field(
                95,
                TextField(
                  controller: _poolScale,
                  enabled: !_poolBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Scale'),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _poolPolicy,
                  enabled: !_poolBusy,
                  decoration: const InputDecoration(
                    labelText: 'Policy version',
                  ),
                ),
              ),
              _field(
                170,
                TextField(
                  controller: _startsOn,
                  enabled: !_poolBusy,
                  decoration: const InputDecoration(
                    labelText: 'Starts on',
                    hintText: 'YYYY-MM-DD',
                  ),
                ),
              ),
              _field(
                170,
                TextField(
                  controller: _endsOn,
                  enabled: !_poolBusy,
                  decoration: const InputDecoration(
                    labelText: 'Ends on (optional)',
                    hintText: 'YYYY-MM-DD',
                  ),
                ),
              ),
              _field(
                230,
                TextField(
                  controller: _poolBranch,
                  enabled: !_poolBusy,
                  decoration: const InputDecoration(
                    labelText: 'Branch id (optional)',
                    hintText: 'UUID',
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 14),
          FilledButton.icon(
            onPressed: _poolBusy ? null : _createPool,
            icon: _poolBusy
                ? const InlineSpinner(size: 16)
                : const Icon(Icons.add_rounded, size: 18),
            label: Text(_poolBusy ? 'Creating' : 'Create pool'),
          ),
          if (_poolFormError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _poolFormError!),
          ],
          const SizedBox(height: 18),
          const Divider(),
          const SizedBox(height: 14),
          Row(
            crossAxisAlignment: CrossAxisAlignment.end,
            children: <Widget>[
              Expanded(
                child: TextField(
                  controller: _poolLookup,
                  enabled: !_poolActionBusy,
                  decoration: const InputDecoration(
                    labelText: 'Pool id lookup',
                    prefixIcon: Icon(Icons.fingerprint_rounded, size: 18),
                  ),
                  onSubmitted: (_) => _loadPool(),
                ),
              ),
              const SizedBox(width: 10),
              OutlinedButton.icon(
                onPressed: _poolActionBusy ? null : () => _loadPool(),
                icon: const Icon(Icons.search_rounded, size: 17),
                label: const Text('Load pool'),
              ),
            ],
          ),
          if (_poolActionError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _poolActionError!),
          ],
          const SizedBox(height: 14),
          if (_pool == null)
            const EmptyState(
              icon: Icons.account_balance_wallet_outlined,
              title: 'No pool selected',
              message: 'Create a pool or load one by id to see its status, lifecycle actions, and policy version.',
            )
          else ...<Widget>[
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    '${_pool!.code} · ${_pool!.name}',
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                StatusChip(label: _pool!.status),
              ],
            ),
            const SizedBox(height: 12),
            InfoGrid(
              entries: <InfoEntry>[
                InfoEntry('Strategy', enumLabel(_pool!.deliveryStrategy)),
                InfoEntry(
                  'Currency',
                  '${_pool!.currency} · scale ${_pool!.scale}',
                ),
                InfoEntry('Policy version', _pool!.policyVersion),
                InfoEntry(
                  'Starts on',
                  _pool!.startsOn.isEmpty ? '—' : _pool!.startsOn,
                ),
                InfoEntry(
                  'Ends on',
                  _pool!.endsOn.isEmpty ? '—' : _pool!.endsOn,
                ),
                InfoEntry(
                  'Branch',
                  _pool!.branchId.isEmpty ? '—' : _pool!.branchId,
                ),
                InfoEntry(
                  'Pool id',
                  CodeBadge(
                    value: _pool!.id,
                    copyable: true,
                    label: 'Pool',
                    copyLabel: 'Pool id',
                  ),
                ),
                InfoEntry('Updated', formatTimestamp(_pool!.updatedAt)),
              ],
            ),
            const SizedBox(height: 14),
            Wrap(
              spacing: 10,
              runSpacing: 8,
              children: <Widget>[
                FilledButton.icon(
                  onPressed: _poolActionBusy
                      ? null
                      : () => _poolAction(activate: true),
                  icon: const Icon(Icons.play_arrow_rounded, size: 18),
                  label: const Text('Activate pool'),
                ),
                OutlinedButton.icon(
                  onPressed: _poolActionBusy
                      ? null
                      : () => _poolAction(activate: false),
                  icon: const Icon(Icons.stop_circle_outlined, size: 17),
                  label: const Text('Close pool'),
                ),
                if (_poolActionBusy)
                  const Padding(
                    padding: EdgeInsets.all(8),
                    child: InlineSpinner(),
                  ),
              ],
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildQuotaCard() {
    return SectionCard(
      title: 'Quotas',
      subtitle: 'Create a quota inside an ACTIVE pool, look it up, and move it through the quota state machine.',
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
                  controller: _quotaPoolId,
                  enabled: !_quotaBusy,
                  decoration: const InputDecoration(labelText: 'Pool id'),
                ),
              ),
              _field(
                140,
                TextField(
                  controller: _quotaNo,
                  enabled: !_quotaBusy,
                  decoration: const InputDecoration(labelText: 'Quota no'),
                ),
              ),
              _field(
                320,
                TextField(
                  controller: _participantId,
                  enabled: !_quotaBusy,
                  decoration: const InputDecoration(
                    labelText: 'Participant id',
                  ),
                ),
              ),
              _field(
                105,
                TextField(
                  controller: _quotaCurrency,
                  enabled: !_quotaBusy,
                  decoration: const InputDecoration(labelText: 'Currency'),
                ),
              ),
              _field(
                95,
                TextField(
                  controller: _quotaScale,
                  enabled: !_quotaBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Scale'),
                ),
              ),
              _field(
                160,
                TextField(
                  controller: _quotaTarget,
                  enabled: !_quotaBusy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: const InputDecoration(labelText: 'Target amount'),
                ),
              ),
              _field(
                170,
                TextField(
                  controller: _quotaInstallment,
                  enabled: !_quotaBusy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: const InputDecoration(
                    labelText: 'Installment amount',
                  ),
                ),
              ),
              _field(
                115,
                TextField(
                  controller: _quotaCount,
                  enabled: !_quotaBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Installments'),
                ),
              ),
              _field(
                125,
                TextField(
                  controller: _quotaTargetPeriod,
                  enabled: !_quotaBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Target period'),
                ),
              ),
              _field(
                185,
                DropdownButtonFormField<String>(
                  isExpanded: true,
                  initialValue: _quotaStrategy,
                  decoration: const InputDecoration(
                    labelText: 'Quota strategy',
                  ),
                  items: const <DropdownMenuItem<String>>[
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_UNSPECIFIED',
                      child: Text('Inherit from pool'),
                    ),
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_LOTTERY',
                      child: Text('Lottery'),
                    ),
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_SEQUENTIAL',
                      child: Text('Sequential'),
                    ),
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_SPLIT',
                      child: Text('Split'),
                    ),
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_ACCELERATED',
                      child: Text('Accelerated'),
                    ),
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_REVISED',
                      child: Text('Revised'),
                    ),
                  ],
                  onChanged: _quotaBusy
                      ? null
                      : (value) {
                          if (value != null) {
                            setState(() => _quotaStrategy = value);
                          }
                        },
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _quotaPolicy,
                  enabled: !_quotaBusy,
                  decoration: const InputDecoration(
                    labelText: 'Policy version',
                  ),
                ),
              ),
              _field(
                210,
                TextField(
                  controller: _quotaBranch,
                  enabled: !_quotaBusy,
                  decoration: const InputDecoration(
                    labelText: 'Branch id (optional)',
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 14),
          FilledButton.icon(
            onPressed: _quotaBusy ? null : _createQuota,
            icon: _quotaBusy
                ? const InlineSpinner(size: 16)
                : const Icon(Icons.person_add_alt_1_rounded, size: 18),
            label: Text(_quotaBusy ? 'Creating' : 'Create quota'),
          ),
          if (_quotaError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _quotaError!),
          ],
          const SizedBox(height: 18),
          const Divider(),
          const SizedBox(height: 14),
          Row(
            crossAxisAlignment: CrossAxisAlignment.end,
            children: <Widget>[
              Expanded(
                child: TextField(
                  controller: _quotaLookup,
                  enabled: !_quotaBusy,
                  decoration: const InputDecoration(
                    labelText: 'Quota id lookup',
                    prefixIcon: Icon(Icons.fingerprint_rounded, size: 18),
                  ),
                  onSubmitted: (_) => _loadQuota(),
                ),
              ),
              const SizedBox(width: 10),
              OutlinedButton.icon(
                onPressed: _quotaBusy ? null : _loadQuota,
                icon: const Icon(Icons.search_rounded, size: 17),
                label: const Text('Load quota'),
              ),
            ],
          ),
          if (_transitionError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _transitionError!),
          ],
          const SizedBox(height: 14),
          if (_quota == null)
            const EmptyState(
              icon: Icons.person_search_rounded,
              title: 'No quota selected',
              message: 'Create a quota or load one by id. Created quotas also appear in the Member view as recent items.',
            )
          else ...<Widget>[
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    'Quota ${_quota!.quotaNo}',
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                StatusChip(label: _quota!.state),
              ],
            ),
            const SizedBox(height: 12),
            InfoGrid(
              entries: <InfoEntry>[
                InfoEntry('Target', formatMoney(_quota!.targetAmount)),
                InfoEntry('Paid', formatMoney(_quota!.paidAmount)),
                InfoEntry(
                  'Installment',
                  formatMoney(_quota!.installmentAmount),
                ),
                InfoEntry(
                  'Count / target period',
                  '${_quota!.installmentCount} · period ${_quota!.targetPeriod}',
                ),
                InfoEntry('Strategy', enumLabel(_quota!.deliveryStrategy)),
                InfoEntry('Policy version', _quota!.policyVersion),
                InfoEntry(
                  'Pool id',
                  CodeBadge(
                    value: _quota!.poolId,
                    copyable: true,
                    label: 'Pool',
                    copyLabel: 'Pool id',
                  ),
                ),
                InfoEntry(
                  'Quota id',
                  CodeBadge(
                    value: _quota!.id,
                    copyable: true,
                    label: 'Quota',
                    copyLabel: 'Quota id',
                  ),
                ),
                InfoEntry(
                  'Participant',
                  CodeBadge(
                    value: _quota!.participantId,
                    copyable: true,
                    label: 'Participant',
                    copyLabel: 'Participant id',
                  ),
                ),
              ],
            ),
            const SizedBox(height: 14),
            Wrap(
              spacing: 12,
              runSpacing: 10,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: <Widget>[
                SizedBox(
                  width: 240,
                  child: DropdownButtonFormField<String>(
                    isExpanded: true,
                    initialValue: _quotaTargetState,
                    decoration: const InputDecoration(
                      labelText: 'Target state',
                    ),
                    items: const <DropdownMenuItem<String>>[
                      DropdownMenuItem(
                        value: 'QUOTA_STATE_PENDING',
                        child: Text('PENDING'),
                      ),
                      DropdownMenuItem(
                        value: 'QUOTA_STATE_ACTIVE',
                        child: Text('ACTIVE'),
                      ),
                      DropdownMenuItem(
                        value: 'QUOTA_STATE_DELINQUENT',
                        child: Text('DELINQUENT'),
                      ),
                      DropdownMenuItem(
                        value: 'QUOTA_STATE_ELIGIBLE',
                        child: Text('ELIGIBLE'),
                      ),
                      DropdownMenuItem(
                        value: 'QUOTA_STATE_SCHEDULED',
                        child: Text('SCHEDULED'),
                      ),
                      DropdownMenuItem(
                        value: 'QUOTA_STATE_DELIVERED',
                        child: Text('DELIVERED'),
                      ),
                      DropdownMenuItem(
                        value: 'QUOTA_STATE_RESCHEDULED',
                        child: Text('RESCHEDULED'),
                      ),
                      DropdownMenuItem(
                        value: 'QUOTA_STATE_EARLY_EXIT_SETTLED',
                        child: Text('EARLY_EXIT_SETTLED'),
                      ),
                      DropdownMenuItem(
                        value: 'QUOTA_STATE_TRANSFERRED',
                        child: Text('TRANSFERRED'),
                      ),
                      DropdownMenuItem(
                        value: 'QUOTA_STATE_COLLATERAL_DEFAULT',
                        child: Text('COLLATERAL_DEFAULT'),
                      ),
                    ],
                    onChanged: _transitionBusy
                        ? null
                        : (value) {
                            if (value != null) {
                              setState(() => _quotaTargetState = value);
                            }
                          },
                  ),
                ),
                FilledButton.icon(
                  onPressed: _transitionBusy ? null : _transitionQuota,
                  icon: _transitionBusy
                      ? const InlineSpinner(size: 16)
                      : const Icon(Icons.swap_horiz_rounded, size: 18),
                  label: const Text('Transition state'),
                ),
              ],
            ),
            const SizedBox(height: 8),
            Text(
              'Normal path: PENDING → ACTIVE → ELIGIBLE → SCHEDULED → DELIVERED. The server rejects transitions outside the state machine.',
              style: Theme.of(context).textTheme.bodySmall,
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildDrawCard() {
    return SectionCard(
      title: 'Lottery draw',
      subtitle: 'Run a deterministic seeded draw for an ACTIVE LOTTERY pool.',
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
                  controller: _drawPoolId,
                  enabled: !_drawBusy,
                  decoration: const InputDecoration(labelText: 'Pool id'),
                ),
              ),
              _field(
                105,
                TextField(
                  controller: _drawPeriod,
                  enabled: !_drawBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Period'),
                ),
              ),
              _field(
                110,
                TextField(
                  controller: _drawNo,
                  enabled: !_drawBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Draw no'),
                ),
              ),
              _field(
                220,
                TextField(
                  controller: _drawSeed,
                  enabled: !_drawBusy,
                  decoration: const InputDecoration(
                    labelText: 'Seed text',
                    helperText: 'Sent as base64 bytes',
                  ),
                ),
              ),
              _field(
                230,
                TextField(
                  controller: _drawAlgorithm,
                  enabled: !_drawBusy,
                  decoration: const InputDecoration(labelText: 'Algorithm'),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _drawPolicy,
                  enabled: !_drawBusy,
                  decoration: const InputDecoration(
                    labelText: 'Policy version',
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 14),
          FilledButton.icon(
            onPressed: _drawBusy ? null : _runDraw,
            icon: _drawBusy
                ? const InlineSpinner(size: 16)
                : const Icon(Icons.casino_outlined, size: 18),
            label: Text(_drawBusy ? 'Drawing' : 'Run draw'),
          ),
          if (_drawError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _drawError!),
          ],
          if (_draw != null) ...<Widget>[
            const SizedBox(height: 16),
            const Divider(),
            const SizedBox(height: 14),
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    'Draw ${_draw!.drawNo} · period ${_draw!.period}',
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                ReasonRow(
                  reasonCode: _draw!.reasonCode,
                  policyVersion: _draw!.policyVersion,
                ),
              ],
            ),
            const SizedBox(height: 12),
            InfoGrid(
              entries: <InfoEntry>[
                InfoEntry('Algorithm', _draw!.algorithm),
                InfoEntry('Entries', '${_draw!.entries.length}'),
                InfoEntry(
                  'Draw id',
                  CodeBadge(
                    value: _draw!.id,
                    copyable: true,
                    label: 'Draw',
                    copyLabel: 'Draw id',
                  ),
                ),
              ],
            ),
            const SizedBox(height: 12),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: <Widget>[
                for (final entry in _draw!.entries)
                  Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 10,
                      vertical: 8,
                    ),
                    decoration: BoxDecoration(
                      color: entry.selected
                          ? const Color(0xFFE1F1EA)
                          : const Color(0xFFF7F5F0),
                      borderRadius: BorderRadius.circular(10),
                      border: Border.all(
                        color: entry.selected
                            ? AppColors.green
                            : AppColors.border,
                      ),
                    ),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: <Widget>[
                        Text(
                          '#${entry.position}${entry.selected ? ' · selected' : ''}',
                          style: TextStyle(
                            fontSize: 11,
                            fontWeight: FontWeight.w700,
                            color: entry.selected
                                ? AppColors.green
                                : AppColors.muted,
                          ),
                        ),
                        const SizedBox(height: 2),
                        Text(
                          entry.quotaId,
                          style: const TextStyle(
                            fontFamily: 'monospace',
                            fontSize: 11.5,
                          ),
                        ),
                      ],
                    ),
                  ),
              ],
            ),
          ],
        ],
      ),
    );
  }

  Widget _field(double width, Widget child) {
    return SizedBox(width: width, child: child);
  }
}
