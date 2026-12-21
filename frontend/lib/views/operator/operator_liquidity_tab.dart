import 'package:material_ui/material_ui.dart';

import '../../core/api_exception.dart';
import '../../core/formatting.dart';
import '../../core/models.dart';
import '../../core/money.dart';
import '../../state/app_controller.dart';
import '../../theme/app_theme.dart';
import '../../widgets/ui.dart';

class OperatorLiquidityTab extends StatefulWidget {
  const OperatorLiquidityTab({super.key, required this.controller});

  final AppController controller;

  @override
  State<OperatorLiquidityTab> createState() => _OperatorLiquidityTabState();
}

class _OperatorLiquidityTabState extends State<OperatorLiquidityTab> {
  late final TextEditingController _poolId;

  bool _positionBusy = false;
  Object? _positionError;
  LiquidityPosition? _position;

  final _reserveTarget = TextEditingController(text: '50000.00');
  final _reserveCurrency = TextEditingController(text: 'TRY');
  final _reserveScale = TextEditingController(text: '2');
  final _reservePolicy = TextEditingController(text: 'v1');
  bool _reserveBusy = false;
  Object? _reserveError;
  ReserveInfo? _reserve;

  final _closePeriod = TextEditingController(text: '1');
  final _closeCurrency = TextEditingController(text: 'TRY');
  final _closeScale = TextEditingController(text: '2');
  final _closePolicy = TextEditingController(text: 'v1');
  final _openingCash = TextEditingController(text: '0.00');
  final _cashIn = TextEditingController(text: '500.00');
  final _exitsPaid = TextEditingController(text: '0.00');
  final _slipDelta = TextEditingController(text: '1');
  final _maxSlipCount = TextEditingController(text: '1');
  final _maxBridgeFeeBps = TextEditingController(text: '1000');
  final _facilityId = TextEditingController();
  final _bridgeDueOn = TextEditingController();
  bool _closeBusy = false;
  Object? _closeError;
  ClosePeriodResult? _closeResult;

  @override
  void initState() {
    super.initState();
    _poolId = TextEditingController(
      text: widget.controller.selectedPoolId ?? '',
    );
  }

  @override
  void dispose() {
    for (final controller in <TextEditingController>[
      _poolId,
      _reserveTarget,
      _reserveCurrency,
      _reserveScale,
      _reservePolicy,
      _closePeriod,
      _closeCurrency,
      _closeScale,
      _closePolicy,
      _openingCash,
      _cashIn,
      _exitsPaid,
      _slipDelta,
      _maxSlipCount,
      _maxBridgeFeeBps,
      _facilityId,
      _bridgeDueOn,
    ]) {
      controller.dispose();
    }
    super.dispose();
  }

  ApiException _localError(String code, String message) {
    return ApiException(statusCode: null, code: code, message: message);
  }

  Future<void> _loadPosition() async {
    final api = widget.controller.api;
    if (api == null) return;
    final poolId = _poolId.text.trim();
    if (poolId.isEmpty) {
      setState(
        () => _positionError = _localError(
          'POOL_ID_REQUIRED',
          'Enter a pool id.',
        ),
      );
      return;
    }
    setState(() {
      _positionBusy = true;
      _positionError = null;
    });
    try {
      final position = await api.getLiquidityPosition(poolId);
      if (!mounted) return;
      setState(() {
        _positionBusy = false;
        _position = position;
      });
      widget.controller.selectPool(poolId);
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _positionBusy = false;
        _positionError = error;
      });
    }
  }

  Future<void> _configureReserve() async {
    final api = widget.controller.api;
    if (api == null) return;
    final scale = int.tryParse(_reserveScale.text.trim());
    if (scale == null || scale < 0 || scale > 9) {
      setState(
        () => _reserveError = _localError(
          'INVALID_SCALE',
          'Scale must be a whole number from 0 to 9.',
        ),
      );
      return;
    }
    int target;
    try {
      target = parseMajorToMinor(_reserveTarget.text, scale);
    } on FormatException catch (error) {
      setState(
        () => _reserveError = _localError('INVALID_AMOUNT', error.message),
      );
      return;
    }
    setState(() {
      _reserveBusy = true;
      _reserveError = null;
    });
    try {
      final reserve = await api.configureReserve(
        poolId: _poolId.text.trim(),
        targetAmount: Money(
          currency: _reserveCurrency.text.trim().toUpperCase(),
          amount: target,
          scale: scale,
        ),
        policyVersion: _reservePolicy.text.trim(),
      );
      if (!mounted) return;
      setState(() {
        _reserveBusy = false;
        _reserve = reserve;
      });
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _reserveBusy = false;
        _reserveError = error;
      });
    }
  }

  Future<void> _closePeriodNow() async {
    final api = widget.controller.api;
    if (api == null) return;
    final period = int.tryParse(_closePeriod.text.trim());
    final scale = int.tryParse(_closeScale.text.trim());
    final slipDelta = int.tryParse(_slipDelta.text.trim());
    final maxSlip = int.tryParse(_maxSlipCount.text.trim());
    final maxFee = int.tryParse(_maxBridgeFeeBps.text.trim());
    if (period == null || period <= 0) {
      setState(
        () => _closeError = _localError(
          'INVALID_PERIOD',
          'Period must be a positive whole number.',
        ),
      );
      return;
    }
    if (scale == null || scale < 0 || scale > 9) {
      setState(
        () => _closeError = _localError(
          'INVALID_SCALE',
          'Scale must be a whole number from 0 to 9.',
        ),
      );
      return;
    }
    if (slipDelta == null || slipDelta <= 0) {
      setState(
        () => _closeError = _localError(
          'INVALID_SLIP',
          'Slip delta periods must be a positive whole number.',
        ),
      );
      return;
    }
    if (maxSlip == null || maxSlip < 0) {
      setState(
        () => _closeError = _localError(
          'INVALID_SLIP',
          'Max slip count must not be negative.',
        ),
      );
      return;
    }
    if (maxFee == null || maxFee < 0 || maxFee > 100000) {
      setState(
        () => _closeError = _localError(
          'INVALID_FEE',
          'Max bridge fee bps must be between 0 and 100000.',
        ),
      );
      return;
    }
    int opening;
    int cashIn;
    int exitsPaid;
    try {
      opening = parseMajorToMinor(_openingCash.text, scale);
      cashIn = parseMajorToMinor(_cashIn.text, scale);
      exitsPaid = parseMajorToMinor(_exitsPaid.text, scale);
    } on FormatException catch (error) {
      setState(
        () => _closeError = _localError('INVALID_AMOUNT', error.message),
      );
      return;
    }
    setState(() {
      _closeBusy = true;
      _closeError = null;
    });
    try {
      final result = await api.closePeriod(
        poolId: _poolId.text.trim(),
        period: period,
        currency: _closeCurrency.text.trim().toUpperCase(),
        scale: scale,
        policyVersion: _closePolicy.text.trim(),
        openingCash: opening,
        cashIn: cashIn,
        exitsPaid: exitsPaid,
        slipDeltaPeriods: slipDelta,
        maxSlipCount: maxSlip,
        maxBridgeFeeBps: maxFee,
        facilityId: _facilityId.text.trim(),
        bridgeDueOn: _bridgeDueOn.text.trim(),
      );
      if (!mounted) return;
      setState(() {
        _closeBusy = false;
        _closeResult = result;
      });
      widget.controller.selectPool(_poolId.text.trim());
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _closeBusy = false;
        _closeError = error;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        _buildPositionCard(),
        const SizedBox(height: 16),
        _buildReserveCard(),
        const SizedBox(height: 16),
        _buildClosePeriodCard(),
      ],
    );
  }

  Widget _buildPositionCard() {
    final position = _position;
    return SectionCard(
      title: 'Liquidity position',
      subtitle: 'Load the reserve and bridge tranches for a pool from GET /v1/pools/{pool_id}/liquidity.',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            crossAxisAlignment: CrossAxisAlignment.end,
            children: <Widget>[
              Expanded(
                child: TextField(
                  controller: _poolId,
                  enabled: !_positionBusy,
                  decoration: const InputDecoration(
                    labelText: 'Pool id',
                    prefixIcon: Icon(Icons.fingerprint_rounded, size: 18),
                  ),
                  onSubmitted: (_) => _loadPosition(),
                ),
              ),
              const SizedBox(width: 10),
              FilledButton.icon(
                onPressed: _positionBusy ? null : _loadPosition,
                icon: _positionBusy
                    ? const InlineSpinner(size: 16)
                    : const Icon(Icons.search_rounded, size: 18),
                label: const Text('Load position'),
              ),
            ],
          ),
          if (_positionError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _positionError!, onRetry: _loadPosition),
          ],
          const SizedBox(height: 14),
          if (position == null)
            const EmptyState(
              icon: Icons.waterfall_chart_rounded,
              title: 'No liquidity position loaded',
              message:
                  'Load a pool to see its reserve buffer and bridge tranches.',
            )
          else ...<Widget>[
            if (position.reserve == null)
              const InlineBanner(
                icon: Icons.savings_outlined,
                message: 'This pool has no reserve configured yet. Configure one below before closing a period.',
              )
            else ...<Widget>[
              Row(
                children: <Widget>[
                  Expanded(
                    child: Text(
                      'Reserve · ${formatMoney(position.reserve!.availableAmount)} available',
                      style: Theme.of(context).textTheme.titleMedium,
                    ),
                  ),
                  CodeBadge(
                    label: 'Policy',
                    value: position.reserve!.policyVersion,
                    mono: false,
                  ),
                ],
              ),
              const SizedBox(height: 10),
              InfoGrid(
                entries: <InfoEntry>[
                  InfoEntry(
                    'Target',
                    formatMoney(position.reserve!.targetAmount),
                  ),
                  InfoEntry(
                    'Available',
                    formatMoney(position.reserve!.availableAmount),
                  ),
                  InfoEntry(
                    'Reserve id',
                    CodeBadge(
                      value: position.reserve!.id,
                      copyable: true,
                      label: 'Reserve',
                      copyLabel: 'Reserve id',
                    ),
                  ),
                ],
              ),
            ],
            const SizedBox(height: 16),
            Text(
              'Bridge tranches (${position.bridgeTranches.length})',
              style: Theme.of(context).textTheme.titleMedium,
            ),
            const SizedBox(height: 8),
            if (position.bridgeTranches.isEmpty)
              Text(
                'No bridge tranches have been opened for this pool.',
                style: Theme.of(context).textTheme.bodySmall,
              )
            else
              SingleChildScrollView(
                scrollDirection: Axis.horizontal,
                child: DataTable(
                  headingRowHeight: 38,
                  dataRowMinHeight: 44,
                  dataRowMaxHeight: 54,
                  columnSpacing: 22,
                  columns: const <DataColumn>[
                    DataColumn(label: Text('Tranche')),
                    DataColumn(label: Text('Principal')),
                    DataColumn(label: Text('Outstanding')),
                    DataColumn(label: Text('State')),
                    DataColumn(label: Text('Due on')),
                    DataColumn(label: Text('Reason')),
                  ],
                  rows: <DataRow>[
                    for (final tranche in position.bridgeTranches)
                      DataRow(
                        cells: <DataCell>[
                          DataCell(
                            CodeBadge(
                              value: tranche.id,
                              copyable: true,
                              label: 'Tranche',
                              copyLabel: 'Tranche id',
                            ),
                          ),
                          DataCell(Text(formatMoney(tranche.principalAmount))),
                          DataCell(
                            Text(formatMoney(tranche.outstandingAmount)),
                          ),
                          DataCell(StatusChip(label: tranche.state)),
                          DataCell(
                            Text(tranche.dueOn.isEmpty ? '—' : tranche.dueOn),
                          ),
                          DataCell(
                            Text(
                              formatReason(tranche.reasonCode),
                              style: const TextStyle(fontSize: 11.5),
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

  Widget _buildReserveCard() {
    return SectionCard(
      title: 'Reserve target',
      subtitle: 'Create or update the reserve target for the pool id above. Updating keeps the available balance.',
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
                  controller: _reserveTarget,
                  enabled: !_reserveBusy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: const InputDecoration(labelText: 'Target amount'),
                ),
              ),
              _field(
                110,
                TextField(
                  controller: _reserveCurrency,
                  enabled: !_reserveBusy,
                  decoration: const InputDecoration(labelText: 'Currency'),
                ),
              ),
              _field(
                95,
                TextField(
                  controller: _reserveScale,
                  enabled: !_reserveBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Scale'),
                ),
              ),
              _field(
                160,
                TextField(
                  controller: _reservePolicy,
                  enabled: !_reserveBusy,
                  decoration: const InputDecoration(
                    labelText: 'Policy version',
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 14),
          FilledButton.icon(
            onPressed: _reserveBusy ? null : _configureReserve,
            icon: _reserveBusy
                ? const InlineSpinner(size: 16)
                : const Icon(Icons.savings_outlined, size: 18),
            label: Text(_reserveBusy ? 'Saving' : 'Configure reserve'),
          ),
          if (_reserveError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _reserveError!),
          ],
          if (_reserve != null) ...<Widget>[
            const SizedBox(height: 14),
            const Divider(),
            const SizedBox(height: 12),
            InfoGrid(
              entries: <InfoEntry>[
                InfoEntry('Target', formatMoney(_reserve!.targetAmount)),
                InfoEntry('Available', formatMoney(_reserve!.availableAmount)),
                InfoEntry('Policy version', _reserve!.policyVersion),
                InfoEntry(
                  'Reserve id',
                  CodeBadge(
                    value: _reserve!.id,
                    copyable: true,
                    label: 'Reserve',
                    copyLabel: 'Reserve id',
                  ),
                ),
              ],
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildClosePeriodCard() {
    final result = _closeResult;
    return SectionCard(
      title: 'Period close waterfall',
      subtitle: 'Repay bridge debt first, rebalance on-hold allocations, fund drafts from cash → reserve → bridge, slip or hold unfunded drafts, refill reserve, then verify zero-tolerance conservation.',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Wrap(
            spacing: 12,
            runSpacing: 12,
            children: <Widget>[
              _field(
                105,
                TextField(
                  controller: _closePeriod,
                  enabled: !_closeBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Period'),
                ),
              ),
              _field(
                110,
                TextField(
                  controller: _closeCurrency,
                  enabled: !_closeBusy,
                  decoration: const InputDecoration(labelText: 'Currency'),
                ),
              ),
              _field(
                95,
                TextField(
                  controller: _closeScale,
                  enabled: !_closeBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Scale'),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _closePolicy,
                  enabled: !_closeBusy,
                  decoration: const InputDecoration(
                    labelText: 'Policy version',
                  ),
                ),
              ),
              _field(
                155,
                TextField(
                  controller: _openingCash,
                  enabled: !_closeBusy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: const InputDecoration(labelText: 'Opening cash'),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _cashIn,
                  enabled: !_closeBusy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: const InputDecoration(labelText: 'Cash in'),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _exitsPaid,
                  enabled: !_closeBusy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: const InputDecoration(labelText: 'Exits paid'),
                ),
              ),
              _field(
                145,
                TextField(
                  controller: _slipDelta,
                  enabled: !_closeBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(
                    labelText: 'Slip delta periods',
                  ),
                ),
              ),
              _field(
                135,
                TextField(
                  controller: _maxSlipCount,
                  enabled: !_closeBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(
                    labelText: 'Max slip count',
                    helperText: '0 = unlimited',
                  ),
                ),
              ),
              _field(
                160,
                TextField(
                  controller: _maxBridgeFeeBps,
                  enabled: !_closeBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(
                    labelText: 'Max bridge fee bps',
                  ),
                ),
              ),
              _field(
                300,
                TextField(
                  controller: _facilityId,
                  enabled: !_closeBusy,
                  decoration: const InputDecoration(
                    labelText: 'Facility id (optional)',
                    helperText: 'Empty picks the lowest-fee active facility',
                  ),
                ),
              ),
              _field(
                160,
                TextField(
                  controller: _bridgeDueOn,
                  enabled: !_closeBusy,
                  decoration: const InputDecoration(
                    labelText: 'Bridge due on (optional)',
                    hintText: 'YYYY-MM-DD',
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 14),
          FilledButton.icon(
            onPressed: _closeBusy ? null : _closePeriodNow,
            icon: _closeBusy
                ? const InlineSpinner(size: 16)
                : const Icon(Icons.play_circle_outline_rounded, size: 18),
            label: Text(_closeBusy ? 'Closing period' : 'Close period'),
          ),
          if (_closeError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _closeError!),
          ],
          if (result != null) ...<Widget>[
            const SizedBox(height: 18),
            const Divider(),
            const SizedBox(height: 14),
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    'Period ${result.period} result',
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                CodeBadge(
                  label: 'Policy',
                  value: result.policyVersion,
                  mono: false,
                ),
              ],
            ),
            const SizedBox(height: 12),
            InfoGrid(
              entries: <InfoEntry>[
                InfoEntry(
                  'Reserve used',
                  formatMinorUnits(
                    result.reserveUsed,
                    result.currency,
                    result.scale,
                  ),
                ),
                InfoEntry(
                  'Reserve refilled',
                  formatMinorUnits(
                    result.reserveRefilled,
                    result.currency,
                    result.scale,
                  ),
                ),
                InfoEntry(
                  'Bridge drawn',
                  formatMinorUnits(
                    result.bridgeDrawn,
                    result.currency,
                    result.scale,
                  ),
                ),
                InfoEntry(
                  'Bridge repaid',
                  formatMinorUnits(
                    result.bridgeRepaid,
                    result.currency,
                    result.scale,
                  ),
                ),
                InfoEntry(
                  'Bridge fees paid',
                  formatMinorUnits(
                    result.bridgeFeesPaid,
                    result.currency,
                    result.scale,
                  ),
                ),
                InfoEntry(
                  'Payouts',
                  formatMinorUnits(
                    result.payouts,
                    result.currency,
                    result.scale,
                  ),
                ),
                InfoEntry(
                  'Closing cash',
                  formatMinorUnits(
                    result.closingCash,
                    result.currency,
                    result.scale,
                  ),
                ),
              ],
            ),
            if (result.conservation != null) ...<Widget>[
              const SizedBox(height: 16),
              _ConservationPanel(report: result.conservation!),
            ],
            const SizedBox(height: 16),
            _IdGroup(
              title: 'Funded allocations',
              ids: result.fundedAllocationIds,
            ),
            _IdGroup(
              title: 'Rebalanced on-hold allocations',
              ids: result.rebalancedAllocationIds,
            ),
            _IdGroup(
              title: 'Slipped allocations',
              ids: result.slippedAllocationIds,
            ),
            _IdGroup(title: 'Held allocations', ids: result.heldAllocationIds),
            _IdGroup(title: 'Slip events', ids: result.slipEventIds),
            _IdGroup(
              title: 'Bridge tranches touched',
              ids: result.bridgeTrancheIds,
            ),
          ],
        ],
      ),
    );
  }

  Widget _field(double width, Widget child) =>
      SizedBox(width: width, child: child);
}

class _ConservationPanel extends StatelessWidget {
  const _ConservationPanel({required this.report});

  final ConservationReport report;

  @override
  Widget build(BuildContext context) {
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: const Color(0xFFFAF9F5),
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: AppColors.border),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            children: <Widget>[
              Expanded(
                child: Text(
                  'Conservation report',
                  style: Theme.of(context).textTheme.titleMedium,
                ),
              ),
              StatusChip(label: report.balanced ? 'BALANCED' : 'DRIFT'),
            ],
          ),
          const SizedBox(height: 10),
          InfoGrid(
            entries: <InfoEntry>[
              InfoEntry(
                'Opening cash',
                formatMinorUnits(
                  report.openingCash,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                'Cash in',
                formatMinorUnits(report.cashIn, report.currency, report.scale),
              ),
              InfoEntry(
                'Reserve used',
                formatMinorUnits(
                  report.reserveUsed,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                'Bridge drawn',
                formatMinorUnits(
                  report.bridgeDrawn,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                'Exits paid',
                formatMinorUnits(
                  report.exitsPaid,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                'Payouts',
                formatMinorUnits(report.payouts, report.currency, report.scale),
              ),
              InfoEntry(
                'Bridge repaid',
                formatMinorUnits(
                  report.bridgeRepaid,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                'Bridge fees paid',
                formatMinorUnits(
                  report.bridgeFeesPaid,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                'Reserve refilled',
                formatMinorUnits(
                  report.reserveRefilled,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                'Closing cash',
                formatMinorUnits(
                  report.closingCash,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                'Difference',
                formatMinorUnits(
                  report.difference,
                  report.currency,
                  report.scale,
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }
}

class _IdGroup extends StatelessWidget {
  const _IdGroup({required this.title, required this.ids});

  final String title;
  final List<String> ids;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.only(bottom: 10),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Text(
            '$title · ${ids.length}',
            style: const TextStyle(fontSize: 12, fontWeight: FontWeight.w700),
          ),
          const SizedBox(height: 4),
          if (ids.isEmpty)
            Text('None', style: Theme.of(context).textTheme.bodySmall)
          else
            Wrap(
              spacing: 8,
              runSpacing: 6,
              children: <Widget>[
                for (final id in ids)
                  CodeBadge(
                    value: id,
                    copyable: true,
                    copyLabel: title,
                    mono: true,
                  ),
              ],
            ),
        ],
      ),
    );
  }
}
