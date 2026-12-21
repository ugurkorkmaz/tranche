import 'package:material_ui/material_ui.dart';

import '../../core/api_client.dart';
import '../../core/api_exception.dart';
import '../../core/formatting.dart';
import '../../core/l10n.dart';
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
  String? _drawingTrancheId;
  Object? _trancheActionError;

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

  final _facCode = TextEditingController();
  final _facProvider = TextEditingController(text: 'Demo Köprü Bankası');
  final _facCap = TextEditingController(text: '50000.00');
  final _facCurrency = TextEditingController(text: 'TRY');
  final _facScale = TextEditingController(text: '2');
  final _facFeeBps = TextEditingController(text: '150');
  final _facPolicy = TextEditingController(text: 'v1');
  bool _facBusy = false;
  Object? _facError;
  BridgeFacilityInfo? _createdFacility;

  String? _trancheFacilityId;
  late final TextEditingController _tranchePoolId;
  final _tranchePrincipal = TextEditingController(text: '10000.00');
  final _trancheDueOn = TextEditingController();
  final _tranchePolicy = TextEditingController(text: 'v1');
  bool _trancheBusy = false;
  Object? _trancheError;
  BridgeTrancheInfo? _openedTranche;

  @override
  void initState() {
    super.initState();
    _poolId = TextEditingController(
      text: widget.controller.selectedPoolId ?? '',
    );
    _tranchePoolId = TextEditingController(
      text: widget.controller.selectedPoolId ?? '',
    );
    if (widget.controller.bridgeFacilities.isNotEmpty) {
      _trancheFacilityId = widget.controller.bridgeFacilities.first.id;
    }
    if (_poolId.text.trim().isNotEmpty) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) _loadPosition();
      });
    }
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
      _facCode,
      _facProvider,
      _facCap,
      _facCurrency,
      _facScale,
      _facFeeBps,
      _facPolicy,
      _tranchePoolId,
      _tranchePrincipal,
      _trancheDueOn,
      _tranchePolicy,
    ]) {
      controller.dispose();
    }
    super.dispose();
  }

  ApiException _localError(String code, String message) {
    return ApiException(statusCode: null, code: code, message: message);
  }

  PoolInfo? _findPool(String id) {
    for (final pool in widget.controller.pools) {
      if (pool.id == id) return pool;
    }
    return null;
  }

  void _applyPoolDefaults(PoolInfo pool) {
    _reserveCurrency.text = pool.currency;
    _reserveScale.text = '${pool.scale}';
    _reservePolicy.text = pool.policyVersion;
    _closeCurrency.text = pool.currency;
    _closeScale.text = '${pool.scale}';
    _closePolicy.text = pool.policyVersion;
    _tranchePrincipal.text = majorInputFromMoney(
      Money(currency: pool.currency, amount: 1000000, scale: pool.scale),
    );
    _tranchePolicy.text = pool.policyVersion;
    _facCurrency.text = pool.currency;
    _facScale.text = '${pool.scale}';
    _facPolicy.text = pool.policyVersion;
  }

  void _selectPoolId(String poolId) {
    _poolId.text = poolId;
    widget.controller.selectPool(poolId);
    final pool = _findPool(poolId);
    if (pool != null) _applyPoolDefaults(pool);
  }

  Future<void> _loadPosition([String? explicitId]) async {
    final api = widget.controller.api;
    if (api == null) return;
    final poolId = (explicitId ?? _poolId.text).trim();
    _poolId.text = poolId;
    if (poolId.isEmpty) {
      setState(
        () => _positionError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Bir havuz seçin veya havuz kimliği girin.',
        ),
      );
      return;
    }
    setState(() {
      _positionBusy = true;
      _positionError = null;
      _trancheActionError = null;
    });
    try {
      final position = await api.getLiquidityPosition(poolId);
      if (!mounted) return;
      setState(() {
        _positionBusy = false;
        _position = position;
        _selectPoolId(poolId);
      });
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
    if (_poolId.text.trim().isEmpty) {
      setState(
        () => _reserveError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Önce bir havuz seçin.',
        ),
      );
      return;
    }
    final scale = int.tryParse(_reserveScale.text.trim());
    if (scale == null || scale < 0 || scale > 9) {
      setState(
        () => _reserveError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Basamak 0 ile 9 arasında bir tam sayı olmalıdır.',
        ),
      );
      return;
    }
    int target;
    try {
      target = parseMajorToMinor(_reserveTarget.text, scale);
    } on FormatException catch (error) {
      setState(
        () => _reserveError = _localError(
          'REQUEST_VALIDATION_FAILED',
          error.message,
        ),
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
      await _loadPosition(_poolId.text.trim());
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _reserveBusy = false;
        _reserveError = error;
      });
    }
  }

  Future<void> _createFacility() async {
    final api = widget.controller.api;
    if (api == null) return;
    final scale = int.tryParse(_facScale.text.trim());
    if (scale == null || scale < 0 || scale > 9) {
      setState(
        () => _facError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Basamak 0 ile 9 arasında bir tam sayı olmalıdır.',
        ),
      );
      return;
    }
    final feeBps = int.tryParse(_facFeeBps.text.trim());
    if (feeBps == null || feeBps < 0 || feeBps > 100000) {
      setState(
        () => _facError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Köprü ücreti 0 ile 100000 baz puan arasında olmalıdır.',
        ),
      );
      return;
    }
    int cap;
    try {
      cap = parseMajorToMinor(_facCap.text, scale);
    } on FormatException catch (error) {
      setState(
        () =>
            _facError = _localError('REQUEST_VALIDATION_FAILED', error.message),
      );
      return;
    }
    setState(() {
      _facBusy = true;
      _facError = null;
    });
    try {
      final facility = await api.createBridgeFacility(
        code: _facCode.text.trim(),
        providerName: _facProvider.text.trim(),
        capAmount: Money(
          currency: _facCurrency.text.trim().toUpperCase(),
          amount: cap,
          scale: scale,
        ),
        feeBps: feeBps,
        policyVersion: _facPolicy.text.trim(),
      );
      if (!mounted) return;
      setState(() {
        _facBusy = false;
        _createdFacility = facility;
        _trancheFacilityId = facility.id;
        _facCode.clear();
      });
      await widget.controller.refreshLists();
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _facBusy = false;
        _facError = error;
      });
    }
  }

  Future<void> _openTranche() async {
    final api = widget.controller.api;
    if (api == null) return;
    final facilityId = _trancheFacilityId;
    if (facilityId == null || facilityId.trim().isEmpty) {
      setState(
        () => _trancheError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Bir köprü tesisi seçin veya önce tesis oluşturun.',
        ),
      );
      return;
    }
    final poolId = _tranchePoolId.text.trim();
    if (poolId.isEmpty) {
      setState(
        () => _trancheError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Bir havuz seçin.',
        ),
      );
      return;
    }
    final pool = _findPool(poolId);
    final scale = pool?.scale ?? int.tryParse(_facScale.text.trim()) ?? 2;
    final currency = pool?.currency ?? _facCurrency.text.trim().toUpperCase();
    int principal;
    try {
      principal = parseMajorToMinor(_tranchePrincipal.text, scale);
    } on FormatException catch (error) {
      setState(
        () => _trancheError = _localError(
          'REQUEST_VALIDATION_FAILED',
          error.message,
        ),
      );
      return;
    }
    setState(() {
      _trancheBusy = true;
      _trancheError = null;
    });
    try {
      final tranche = await api.openBridgeTranche(
        facilityId: facilityId,
        poolId: poolId,
        principalAmount: Money(
          currency: currency,
          amount: principal,
          scale: scale,
        ),
        policyVersion: _tranchePolicy.text.trim(),
        dueOn: _trancheDueOn.text.trim(),
      );
      if (!mounted) return;
      setState(() {
        _trancheBusy = false;
        _openedTranche = tranche;
        _poolId.text = poolId;
        _tranchePoolId.text = poolId;
      });
      widget.controller.selectPool(poolId);
      await widget.controller.refreshLists();
      if (!mounted) return;
      await _loadPosition(poolId);
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _trancheBusy = false;
        _trancheError = error;
      });
    }
  }

  Future<void> _drawTranche(BridgeTrancheInfo tranche) async {
    final api = widget.controller.api;
    if (api == null) return;
    setState(() {
      _drawingTrancheId = tranche.id;
      _trancheActionError = null;
    });
    try {
      final updated = await api.drawBridgeTranche(tranche.id);
      if (!mounted) return;
      setState(() {
        _drawingTrancheId = null;
        _openedTranche = updated;
      });
      showMessage(
        context,
        context.s(
          'Köprü kullanımı çekildi: ${formatMoney(updated.outstandingAmount)}',
          'Bridge tranche drawn: ${formatMoney(updated.outstandingAmount)}',
        ),
      );
      await widget.controller.refreshLists();
      if (!mounted) return;
      await _loadPosition(_poolId.text.trim());
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _drawingTrancheId = null;
        _trancheActionError = error;
      });
    }
  }

  Future<void> _repayTranche(BridgeTrancheInfo tranche) async {
    final api = widget.controller.api;
    if (api == null) return;
    final updated = await showDialog<BridgeTrancheInfo>(
      context: context,
      barrierDismissible: false,
      builder: (context) => _RepayTrancheDialog(api: api, tranche: tranche),
    );
    if (!mounted || updated == null) return;
    setState(() {
      _openedTranche = updated;
      _trancheActionError = null;
    });
    showMessage(
      context,
      context.s(
        'Köprü geri ödemesi kaydedildi: kalan ${formatMoney(updated.outstandingAmount)}',
        'Bridge repayment recorded: ${formatMoney(updated.outstandingAmount)} remaining',
      ),
    );
    await widget.controller.refreshLists();
    if (!mounted) return;
    await _loadPosition(_poolId.text.trim());
  }

  Future<void> _closePeriodNow() async {
    final api = widget.controller.api;
    if (api == null) return;
    if (_poolId.text.trim().isEmpty) {
      setState(
        () => _closeError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Önce bir havuz seçin.',
        ),
      );
      return;
    }
    final period = int.tryParse(_closePeriod.text.trim());
    final scale = int.tryParse(_closeScale.text.trim());
    final slipDelta = int.tryParse(_slipDelta.text.trim());
    final maxSlip = int.tryParse(_maxSlipCount.text.trim());
    final maxFee = int.tryParse(_maxBridgeFeeBps.text.trim());
    if (period == null || period <= 0) {
      setState(
        () => _closeError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Dönem pozitif bir tam sayı olmalıdır.',
        ),
      );
      return;
    }
    if (scale == null || scale < 0 || scale > 9) {
      setState(
        () => _closeError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Basamak 0 ile 9 arasında bir tam sayı olmalıdır.',
        ),
      );
      return;
    }
    if (slipDelta == null || slipDelta <= 0) {
      setState(
        () => _closeError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Erteleme dönem sayısı pozitif bir tam sayı olmalıdır.',
        ),
      );
      return;
    }
    if (maxSlip == null || maxSlip < 0) {
      setState(
        () => _closeError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'En fazla erteleme sayısı negatif olamaz.',
        ),
      );
      return;
    }
    if (maxFee == null || maxFee < 0 || maxFee > 100000) {
      setState(
        () => _closeError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'En fazla köprü ücreti 0 ile 100000 baz puan arasında olmalıdır.',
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
        () => _closeError = _localError(
          'REQUEST_VALIDATION_FAILED',
          error.message,
        ),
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
      await _loadPosition(_poolId.text.trim());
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
    final controller = widget.controller;
    if (_trancheFacilityId == null && controller.bridgeFacilities.isNotEmpty) {
      _trancheFacilityId = controller.bridgeFacilities.first.id;
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        _buildPositionCard(),
        const SizedBox(height: 16),
        _buildReserveCard(),
        const SizedBox(height: 16),
        _buildFacilitiesCard(),
        const SizedBox(height: 16),
        _buildOpenTrancheCard(),
        const SizedBox(height: 16),
        _buildClosePeriodCard(),
      ],
    );
  }

  Widget _refreshButton() {
    final controller = widget.controller;
    return OutlinedButton.icon(
      onPressed: controller.listsBusy ? null : controller.refreshLists,
      icon: controller.listsBusy
          ? const InlineSpinner(size: 14)
          : const Icon(Icons.refresh_rounded, size: 16),
      label: Text(context.s('Listeyi yenile', 'Refresh list')),
    );
  }

  Widget _buildPositionCard() {
    final controller = widget.controller;
    final position = _position;
    final selectedPoolId =
        controller.pools.any((pool) => pool.id == _poolId.text.trim())
        ? _poolId.text.trim()
        : null;
    return SectionCard(
      title: context.s('Likidite durumu', 'Liquidity position'),
      subtitle: context.s(
        'Havuzun rezervini ve köprü kullanımlarını görün. Kayıtlı havuzlardan seçin; demo havuzu seçiliyse bilgiler otomatik yüklenir.',
        'View the pool reserve and bridge usage. Pick from saved pools; data loads automatically when the demo pool is selected.',
      ),
      trailing: _refreshButton(),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (controller.pools.isEmpty)
            InlineBanner(
              icon: Icons.info_outline_rounded,
              message: context.s(
                'Henüz kayıtlı havuz yok. Önce Havuzlar sekmesinden bir havuz oluşturun veya demo başlatın.',
                'No saved pools yet. Create a pool from Pools or start the demo first.',
              ),
            )
          else
            SelectField<String>(
              label: context.s('Kayıtlı havuz', 'Saved pool'),
              value: selectedPoolId,
              enabled: !_positionBusy,
              options: <SelectOption<String>>[
                for (final pool in controller.pools)
                  SelectOption<String>(
                    value: pool.id,
                    label:
                        '${pool.code} · ${pool.name} · ${enumLabel(pool.status)}',
                  ),
              ],
              prefixIcon: const Icon(
                Icons.account_balance_wallet_outlined,
                size: 18,
              ),
              onChanged: (value) {
                if (value == null) return;
                setState(() {
                  _poolId.text = value;
                  _tranchePoolId.text = value;
                  final pool = _findPool(value);
                  if (pool != null) _applyPoolDefaults(pool);
                });
                _loadPosition(value);
              },
            ),
          const SizedBox(height: 10),
          Theme(
            data: Theme.of(context).copyWith(dividerColor: Colors.transparent),
            child: ExpansionTile(
              tilePadding: EdgeInsets.zero,
              childrenPadding: const EdgeInsets.only(top: 8),
              title: Text(
                context.s(
                  'Gelişmiş: havuz kimliği ile yükle',
                  'Advanced: load by pool id',
                ),
                style: TextStyle(fontSize: 13, fontWeight: FontWeight.w600),
              ),
              children: <Widget>[
                Row(
                  crossAxisAlignment: CrossAxisAlignment.end,
                  children: <Widget>[
                    Expanded(
                      child: TextField(
                        controller: _poolId,
                        enabled: !_positionBusy,
                        decoration: InputDecoration(
                          labelText: context.s(
                            context.s('Havuz kimliği (UUID)', 'Pool id (UUID)'),
                            'Pool id (UUID)',
                          ),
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
                      label: Text(context.s('Durumu yükle', 'Load position')),
                    ),
                  ],
                ),
              ],
            ),
          ),
          if (_positionError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _positionError!, onRetry: _loadPosition),
          ],
          const SizedBox(height: 14),
          if (position == null)
            EmptyState(
              icon: Icons.waterfall_chart_rounded,
              title: context.s(
                'Henüz likidite durumu yüklenmedi',
                'No liquidity position loaded yet',
              ),
              message: context.s(
                'Bir havuz seçin; rezerv ve köprü kullanımları burada görünür.',
                'Select a pool to see reserve and bridge tranches.',
              ),
            )
          else ...<Widget>[
            if (position.reserve == null)
              InlineBanner(
                icon: Icons.savings_outlined,
                message: context.s(
                  'Bu havuzda henüz rezerv tanımlı değil. Dönem kapanışından önce aşağıdan rezerv hedefi belirleyin.',
                  'No reserve configured for this pool yet. Set a reserve target below before period close.',
                ),
              )
            else ...<Widget>[
              Text(
                context.s(
                  'Rezerv · kullanılabilir ${formatMoney(position.reserve!.availableAmount)}',
                  'Reserve · available ${formatMoney(position.reserve!.availableAmount)}',
                ),
                style: Theme.of(context).textTheme.titleMedium,
              ),
              const SizedBox(height: 10),
              InfoGrid(
                entries: <InfoEntry>[
                  InfoEntry(
                    context.s('Hedef', 'Target'),
                    formatMoney(position.reserve!.targetAmount),
                  ),
                  InfoEntry(
                    context.s('Kullanılabilir', 'Available'),
                    formatMoney(position.reserve!.availableAmount),
                  ),
                ],
              ),
            ],
            const SizedBox(height: 16),
            Text(
              context.s(
                'Köprü kullanımları (${position.bridgeTranches.length})',
                'Bridge tranches (${position.bridgeTranches.length})',
              ),
              style: Theme.of(context).textTheme.titleMedium,
            ),
            const SizedBox(height: 8),
            if (position.bridgeTranches.isEmpty)
              Text(
                context.s(
                  'Bu havuz için henüz köprü kullanımı açılmadı. Aşağıdaki “Köprü kullanımı aç” formuyla kullanım açabilirsiniz.',
                  'No bridge tranche has been opened for this pool yet. Use the “Open bridge tranche” form below.',
                ),
                style: Theme.of(context).textTheme.bodySmall,
              )
            else
              SingleChildScrollView(
                scrollDirection: Axis.horizontal,
                child: DataTable(
                  headingRowHeight: 38,
                  dataRowMinHeight: 44,
                  dataRowMaxHeight: 58,
                  columnSpacing: 22,
                  columns: <DataColumn>[
                    DataColumn(label: Text(context.s('Kullanım', 'Tranche'))),
                    DataColumn(label: Text(context.s('Anapara', 'Principal'))),
                    DataColumn(
                      label: Text(context.s('Kalan borç', 'Outstanding debt')),
                    ),
                    DataColumn(label: Text(context.s('Durum', 'Status'))),
                    DataColumn(label: Text(context.s('Vade', 'Due date'))),
                    DataColumn(label: Text(context.s('Karar', 'Decision'))),
                    DataColumn(label: Text(context.s('İşlem', 'Action'))),
                  ],
                  rows: <DataRow>[
                    for (final (index, tranche)
                        in position.bridgeTranches.indexed)
                      DataRow(
                        cells: <DataCell>[
                          DataCell(
                            Text(
                              context.s(
                                'Kullanım ${index + 1}',
                                'Tranche ${index + 1}',
                              ),
                            ),
                          ),
                          DataCell(Text(formatMoney(tranche.principalAmount))),
                          DataCell(
                            Text(formatMoney(tranche.outstandingAmount)),
                          ),
                          DataCell(StatusChip(label: tranche.state)),
                          DataCell(Text(formatDateOnly(tranche.dueOn))),
                          DataCell(
                            Text(
                              reasonLabel(tranche.reasonCode),
                              style: const TextStyle(fontSize: 11.5),
                            ),
                          ),
                          DataCell(_trancheActions(tranche)),
                        ],
                      ),
                  ],
                ),
              ),
            if (_trancheActionError != null) ...<Widget>[
              const SizedBox(height: 12),
              ApiErrorPanel(error: _trancheActionError!),
            ],
          ],
        ],
      ),
    );
  }

  Widget _trancheActions(BridgeTrancheInfo tranche) {
    final drawing = _drawingTrancheId == tranche.id;
    if (tranche.state == 'BRIDGE_TRANCHE_STATE_AVAILABLE') {
      return TextButton.icon(
        onPressed: _drawingTrancheId != null
            ? null
            : () => _drawTranche(tranche),
        icon: drawing
            ? const InlineSpinner(size: 14)
            : const Icon(Icons.download_rounded, size: 16),
        label: Text(
          drawing
              ? context.s('Çekiliyor', 'Drawing')
              : context.s('Kullan', 'Draw'),
        ),
      );
    }
    if (tranche.state == 'BRIDGE_TRANCHE_STATE_DRAWN' ||
        tranche.state == 'BRIDGE_TRANCHE_STATE_PARTIALLY_REPAID' ||
        tranche.state == 'BRIDGE_TRANCHE_STATE_OVERDUE_ESCALATED') {
      return TextButton.icon(
        onPressed: _drawingTrancheId != null
            ? null
            : () => _repayTranche(tranche),
        icon: const Icon(Icons.undo_rounded, size: 16),
        label: Text(context.s('Geri öde', 'Repay')),
      );
    }
    return const Text('—');
  }

  Widget _buildReserveCard() {
    return SectionCard(
      title: context.s('Rezerv hedefi', 'Reserve target'),
      subtitle: context.s(
        'Havuzun rezerv hedefini belirleyin. Güncelleme mevcut rezerv bakiyesini korur; form değerleri seçili havuzdan doldurulur.',
        'Set the pool reserve target. Updates preserve the current reserve balance; form values fill from the selected pool.',
      ),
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
                  decoration: InputDecoration(
                    labelText: context.s('Hedef tutar', 'Target amount'),
                  ),
                ),
              ),
              _field(
                110,
                TextField(
                  controller: _reserveCurrency,
                  enabled: !_reserveBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Para birimi', 'Currency'),
                  ),
                ),
              ),
              _field(
                95,
                TextField(
                  controller: _reserveScale,
                  enabled: !_reserveBusy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s('Basamak', 'Decimal places'),
                  ),
                ),
              ),
              _field(
                160,
                TextField(
                  controller: _reservePolicy,
                  enabled: !_reserveBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Politika sürümü', 'Policy version'),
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
            label: Text(
              _reserveBusy
                  ? context.s('Kaydediliyor', 'Saving')
                  : context.s('Rezervi kaydet', 'Save reserve'),
            ),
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
                InfoEntry(
                  context.s('Hedef', 'Target'),
                  formatMoney(_reserve!.targetAmount),
                ),
                InfoEntry(
                  context.s('Kullanılabilir', 'Available'),
                  formatMoney(_reserve!.availableAmount),
                ),
              ],
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildFacilitiesCard() {
    final controller = widget.controller;
    return SectionCard(
      title: context.s('Köprü tesisleri', 'Bridge facilities'),
      subtitle: context.s(
        'Kayıtlı köprü limitlerini görün ve yeni bir tesis kaydedin. Tesis limiti açılan kullanımların toplamını sınırlar.',
        'View saved bridge limits and register a new facility. The facility limit caps total open usage.',
      ),
      trailing: _refreshButton(),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Text(
            context.s(
              'Kayıtlı tesisler (${controller.bridgeFacilities.length})',
              'Saved facilities (${controller.bridgeFacilities.length})',
            ),
            style: Theme.of(context).textTheme.titleMedium,
          ),
          const SizedBox(height: 8),
          if (controller.bridgeFacilities.isEmpty)
            Text(
              context.s('Henüz köprü tesisi yok.', 'No bridge facilities yet.'),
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
                columns: <DataColumn>[
                  DataColumn(label: Text(context.s('Kod', 'Code'))),
                  DataColumn(label: Text(context.s('Sağlayıcı', 'Provider'))),
                  DataColumn(label: Text(context.s('Limit', 'Limit'))),
                  DataColumn(
                    label: Text(context.s('Ücret (bps)', 'Fee (bps)')),
                  ),
                  DataColumn(label: Text(context.s('Durum', 'Status'))),
                ],
                rows: <DataRow>[
                  for (final facility in controller.bridgeFacilities)
                    DataRow(
                      cells: <DataCell>[
                        DataCell(Text(facility.code)),
                        DataCell(Text(facility.providerName)),
                        DataCell(Text(formatMoney(facility.capAmount))),
                        DataCell(Text('${facility.feeBps}')),
                        DataCell(StatusChip(label: facility.status)),
                      ],
                    ),
                ],
              ),
            ),
          const SizedBox(height: 16),
          const Divider(),
          const SizedBox(height: 12),
          Wrap(
            spacing: 12,
            runSpacing: 12,
            children: <Widget>[
              _field(
                180,
                TextField(
                  controller: _facCode,
                  enabled: !_facBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Tesis kodu', 'Facility code'),
                    hintText: 'BRIDGE-1',
                  ),
                ),
              ),
              _field(
                220,
                TextField(
                  controller: _facProvider,
                  enabled: !_facBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Sağlayıcı adı', 'Provider name'),
                  ),
                ),
              ),
              _field(
                160,
                TextField(
                  controller: _facCap,
                  enabled: !_facBusy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: InputDecoration(
                    labelText: context.s('Limit tutar', 'Limit amount'),
                  ),
                ),
              ),
              _field(
                105,
                TextField(
                  controller: _facCurrency,
                  enabled: !_facBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Para birimi', 'Currency'),
                  ),
                ),
              ),
              _field(
                95,
                TextField(
                  controller: _facScale,
                  enabled: !_facBusy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s('Basamak', 'Decimal places'),
                  ),
                ),
              ),
              _field(
                130,
                TextField(
                  controller: _facFeeBps,
                  enabled: !_facBusy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s('Ücret (bps)', 'Fee (bps)'),
                  ),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _facPolicy,
                  enabled: !_facBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Politika sürümü', 'Policy version'),
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),
          FilledButton.icon(
            onPressed: _facBusy ? null : _createFacility,
            icon: _facBusy
                ? const InlineSpinner(size: 16)
                : const Icon(Icons.account_balance_outlined, size: 18),
            label: Text(
              _facBusy
                  ? context.s('Oluşturuluyor', 'Creating')
                  : context.s('Köprü tesisi oluştur', 'Create bridge facility'),
            ),
          ),
          if (_createdFacility != null) ...<Widget>[
            const SizedBox(height: 12),
            InlineBanner(
              tone: BannerTone.success,
              icon: Icons.check_circle_outline_rounded,
              message: context.s(
                'Köprü tesisi hazır: ${_createdFacility!.code} · limit ${formatMoney(_createdFacility!.capAmount)}',
                'Bridge facility ready: ${_createdFacility!.code} · limit ${formatMoney(_createdFacility!.capAmount)}',
              ),
            ),
          ],
          if (_facError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _facError!),
          ],
        ],
      ),
    );
  }

  Widget _buildOpenTrancheCard() {
    final controller = widget.controller;
    final facilityId =
        controller.bridgeFacilities.any(
          (facility) => facility.id == _trancheFacilityId,
        )
        ? _trancheFacilityId
        : null;
    final poolId =
        controller.pools.any((pool) => pool.id == _tranchePoolId.text.trim())
        ? _tranchePoolId.text.trim()
        : null;
    final selectedPool = poolId == null ? null : _findPool(poolId);
    final currency =
        selectedPool?.currency ?? _facCurrency.text.trim().toUpperCase();
    return SectionCard(
      title: context.s('Köprü kullanımı aç', 'Open bridge tranche'),
      subtitle: context.s(
        'Bir tesis altında havuz için AVAILABLE durumunda köprü kullanımı açın. Kullanım “Kullan” ile çekilir, “Geri öde” ile kapatılır.',
        'Open an AVAILABLE bridge tranche for a pool under a facility. Draw it with “Draw” and repay it with “Repay”.',
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (controller.bridgeFacilities.isEmpty || controller.pools.isEmpty)
            InlineBanner(
              icon: Icons.info_outline_rounded,
              message: context.s(
                'Köprü kullanımı açmak için en az bir tesis ve bir havuz gerekir. Önce yukarıdaki formlardan eksik olanı oluşturun.',
                'At least one facility and one pool are required to open a bridge tranche. Create the missing item from the forms above.',
              ),
            )
          else ...<Widget>[
            Wrap(
              spacing: 12,
              runSpacing: 12,
              children: <Widget>[
                _field(
                  300,
                  SelectField<String>(
                    label: context.s('Köprü tesisi', 'Bridge facility'),
                    value: facilityId,
                    enabled: !_trancheBusy,
                    options: <SelectOption<String>>[
                      for (final facility in controller.bridgeFacilities)
                        SelectOption<String>(
                          value: facility.id,
                          label:
                              '${facility.code} · ${facility.providerName} · ${facility.feeBps} bps',
                        ),
                    ],
                    onChanged: (value) {
                      if (value == null) return;
                      setState(() => _trancheFacilityId = value);
                    },
                  ),
                ),
                _field(
                  300,
                  SelectField<String>(
                    label: 'Havuz',
                    value: poolId,
                    enabled: !_trancheBusy,
                    options: <SelectOption<String>>[
                      for (final pool in controller.pools)
                        SelectOption<String>(
                          value: pool.id,
                          label:
                              '${pool.code} · ${pool.name} · ${enumLabel(pool.status)}',
                        ),
                    ],
                    onChanged: (value) {
                      if (value == null) return;
                      setState(() {
                        _tranchePoolId.text = value;
                        final pool = _findPool(value);
                        if (pool != null) {
                          _tranchePrincipal.text = majorInputFromMoney(
                            Money(
                              currency: pool.currency,
                              amount: 1000000,
                              scale: pool.scale,
                            ),
                          );
                          _tranchePolicy.text = pool.policyVersion;
                        }
                      });
                    },
                  ),
                ),
                _field(
                  160,
                  TextField(
                    controller: _tranchePrincipal,
                    enabled: !_trancheBusy,
                    keyboardType: const TextInputType.numberWithOptions(
                      decimal: true,
                    ),
                    decoration: InputDecoration(
                      labelText: context.s('Anapara', 'Principal'),
                      suffixText: currency,
                    ),
                  ),
                ),
                _field(
                  160,
                  TextField(
                    controller: _trancheDueOn,
                    enabled: !_trancheBusy,
                    decoration: InputDecoration(
                      labelText: context.s(
                        'Vade (isteğe bağlı)',
                        'Due date (optional)',
                      ),
                      hintText: 'YYYY-MM-DD',
                    ),
                  ),
                ),
                _field(
                  150,
                  TextField(
                    controller: _tranchePolicy,
                    enabled: !_trancheBusy,
                    decoration: InputDecoration(
                      labelText: context.s('Politika sürümü', 'Policy version'),
                    ),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 12),
            FilledButton.icon(
              onPressed: _trancheBusy ? null : _openTranche,
              icon: _trancheBusy
                  ? const InlineSpinner(size: 16)
                  : const Icon(Icons.add_card_rounded, size: 18),
              label: Text(
                _trancheBusy
                    ? context.s('Açılıyor', 'Opening')
                    : context.s('Köprü kullanımı aç', 'Open bridge tranche'),
              ),
            ),
          ],
          if (_openedTranche != null) ...<Widget>[
            const SizedBox(height: 14),
            const Divider(),
            const SizedBox(height: 12),
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    context.s('Son köprü kullanımı', 'Last bridge tranche'),
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                StatusChip(label: _openedTranche!.state),
              ],
            ),
            const SizedBox(height: 10),
            InfoGrid(
              entries: <InfoEntry>[
                InfoEntry(
                  context.s('Anapara', 'Principal'),
                  formatMoney(_openedTranche!.principalAmount),
                ),
                InfoEntry(
                  context.s('Kalan borç', 'Outstanding debt'),
                  formatMoney(_openedTranche!.outstandingAmount),
                ),
                InfoEntry(
                  context.s('Vade', 'Due date'),
                  formatDateOnly(_openedTranche!.dueOn),
                ),
              ],
            ),
          ],
          if (_trancheError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _trancheError!),
          ],
        ],
      ),
    );
  }

  Widget _buildClosePeriodCard() {
    final controller = widget.controller;
    final result = _closeResult;
    final facilityValue =
        controller.bridgeFacilities.any(
          (facility) => facility.id == _facilityId.text.trim(),
        )
        ? _facilityId.text.trim()
        : '';
    return SectionCard(
      title: context.s('Dönem kapanışı', 'Period close'),
      subtitle: context.s(
        'Önce köprü borcu ödenir; bekleyen teslimatlar fonlanır; yeni teslimatlar sırayla havuz nakdi, rezerv ve köprü ile karşılanır. Karşılanamayanlar ertelenir veya bekletilir. En sonda para girişi çıkışa tam eşit mi diye kontrol edilir.',
        'Bridge debt is repaid first, pending deliveries are funded, then new deliveries are covered from pool cash, reserve, and bridge in order. Uncovered ones slip or are held. Finally, inflows and outflows are checked to match exactly.',
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (controller.bridgeFacilities.isNotEmpty) ...<Widget>[
            SelectField<String>(
              label: context.s(
                'Köprü tesisi (isteğe bağlı)',
                'Bridge facility (optional)',
              ),
              value: facilityValue,
              enabled: !_closeBusy,
              helperText: context.s(
                'Boşsa en düşük ücretli uygun tesis seçilir',
                'If empty, the lowest-fee eligible facility is used',
              ),
              options: <SelectOption<String>>[
                SelectOption<String>(
                  value: '',
                  label: context.s(
                    'Otomatik seç (en düşük ücretli uygun tesis)',
                    'Auto select (lowest-fee eligible facility)',
                  ),
                ),
                for (final facility in controller.bridgeFacilities)
                  SelectOption<String>(
                    value: facility.id,
                    label:
                        '${facility.code} · ${facility.providerName} · ${facility.feeBps} bps',
                  ),
              ],
              onChanged: (value) {
                setState(() => _facilityId.text = value ?? '');
              },
            ),
            const SizedBox(height: 12),
          ],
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
                  decoration: InputDecoration(
                    labelText: context.s('Dönem', 'Period'),
                  ),
                ),
              ),
              _field(
                110,
                TextField(
                  controller: _closeCurrency,
                  enabled: !_closeBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Para birimi', 'Currency'),
                  ),
                ),
              ),
              _field(
                95,
                TextField(
                  controller: _closeScale,
                  enabled: !_closeBusy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s('Basamak', 'Decimal places'),
                  ),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _closePolicy,
                  enabled: !_closeBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Politika sürümü', 'Policy version'),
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
                  decoration: InputDecoration(
                    labelText: context.s('Açılış nakdi', 'Opening cash'),
                  ),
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
                  decoration: InputDecoration(
                    labelText: context.s('Dönem girişi', 'Period inflow'),
                  ),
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
                  decoration: InputDecoration(
                    labelText: context.s(
                      'Erken çıkış ödemesi',
                      'Early exit payout',
                    ),
                  ),
                ),
              ),
              _field(
                145,
                TextField(
                  controller: _slipDelta,
                  enabled: !_closeBusy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s('Erteleme dönemi', 'Slip periods'),
                  ),
                ),
              ),
              _field(
                135,
                TextField(
                  controller: _maxSlipCount,
                  enabled: !_closeBusy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s('En fazla erteleme', 'Max slip count'),
                    helperText: context.s('0 = sınırsız', '0 = unlimited'),
                  ),
                ),
              ),
              _field(
                160,
                TextField(
                  controller: _maxBridgeFeeBps,
                  enabled: !_closeBusy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s(
                      'En fazla köprü ücreti (bps)',
                      'Max bridge fee (bps)',
                    ),
                  ),
                ),
              ),
              _field(
                160,
                TextField(
                  controller: _bridgeDueOn,
                  enabled: !_closeBusy,
                  decoration: InputDecoration(
                    labelText: context.s(
                      'Köprü vadesi (isteğe bağlı)',
                      'Bridge due date (optional)',
                    ),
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
            label: Text(
              _closeBusy
                  ? context.s('Kapanıyor', 'Closing')
                  : context.s('Dönemi kapat', 'Close period'),
            ),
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
                    context.s(
                      '${result.period}. dönem sonucu',
                      'Period ${result.period} result',
                    ),
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
              ],
            ),
            const SizedBox(height: 12),
            InfoGrid(
              entries: <InfoEntry>[
                InfoEntry(
                  context.s('Kullanılan rezerv', 'Reserve used'),
                  formatMinorUnits(
                    result.reserveUsed,
                    result.currency,
                    result.scale,
                  ),
                ),
                InfoEntry(
                  context.s('Rezerve aktarılan', 'Transferred to reserve'),
                  formatMinorUnits(
                    result.reserveRefilled,
                    result.currency,
                    result.scale,
                  ),
                ),
                InfoEntry(
                  context.s('Köprüden kullanılan', 'Drawn from bridge'),
                  formatMinorUnits(
                    result.bridgeDrawn,
                    result.currency,
                    result.scale,
                  ),
                ),
                InfoEntry(
                  context.s('Köprü geri ödemesi', 'Bridge repayment'),
                  formatMinorUnits(
                    result.bridgeRepaid,
                    result.currency,
                    result.scale,
                  ),
                ),
                InfoEntry(
                  context.s('Köprü ücreti', 'Bridge fee'),
                  formatMinorUnits(
                    result.bridgeFeesPaid,
                    result.currency,
                    result.scale,
                  ),
                ),
                InfoEntry(
                  context.s('Teslimat ödemeleri', 'Delivery payouts'),
                  formatMinorUnits(
                    result.payouts,
                    result.currency,
                    result.scale,
                  ),
                ),
                InfoEntry(
                  context.s('Kapanış nakdi', 'Closing cash'),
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
              title: context.s('Fonlanan teslimatlar', 'Funded deliveries'),
              ids: result.fundedAllocationIds,
            ),
            _IdGroup(
              title: context.s(
                'Beklemeden fonlananlar',
                'Funded by hold release',
              ),
              ids: result.rebalancedAllocationIds,
            ),
            _IdGroup(
              title: context.s('Ertelenen teslimatlar', 'Slipped deliveries'),
              ids: result.slippedAllocationIds,
            ),
            _IdGroup(
              title: context.s('Beklemeye alınanlar', 'Deliveries on hold'),
              ids: result.heldAllocationIds,
            ),
            _IdGroup(
              title: context.s('Erteleme kayıtları', 'Slip records'),
              ids: result.slipEventIds,
            ),
            _IdGroup(
              title: context.s(
                'Etkilenen köprü kullanımları',
                'Affected bridge tranches',
              ),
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

class _RepayTrancheDialog extends StatefulWidget {
  const _RepayTrancheDialog({required this.api, required this.tranche});

  final ApiClient api;
  final BridgeTrancheInfo tranche;

  @override
  State<_RepayTrancheDialog> createState() => _RepayTrancheDialogState();
}

class _RepayTrancheDialogState extends State<_RepayTrancheDialog> {
  late final TextEditingController _amountController;
  late final TextEditingController _policyController;
  bool _submitting = false;
  Object? _error;

  int get _scale => widget.tranche.outstandingAmount.scale;
  String get _currency => widget.tranche.outstandingAmount.currency;

  @override
  void initState() {
    super.initState();
    _amountController = TextEditingController(
      text: majorInputFromMoney(widget.tranche.outstandingAmount),
    );
    _policyController = TextEditingController(
      text: widget.tranche.policyVersion,
    );
  }

  @override
  void dispose() {
    _amountController.dispose();
    _policyController.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    int amount;
    try {
      amount = parseMajorToMinor(_amountController.text, _scale);
    } on FormatException catch (error) {
      setState(
        () => _error = ApiException(
          statusCode: null,
          code: 'REQUEST_VALIDATION_FAILED',
          message: error.message,
        ),
      );
      return;
    }
    final policyVersion = _policyController.text.trim();
    if (policyVersion.isEmpty) {
      setState(
        () => _error = ApiException(
          statusCode: null,
          code: 'REQUEST_VALIDATION_FAILED',
          message: context.s(
            'Politika sürümü gerekli.',
            'Policy version is required.',
          ),
        ),
      );
      return;
    }
    setState(() {
      _submitting = true;
      _error = null;
    });
    try {
      final updated = await widget.api.repayBridgeTranche(
        trancheId: widget.tranche.id,
        amount: Money(currency: _currency, amount: amount, scale: _scale),
        policyVersion: policyVersion,
      );
      if (!mounted) return;
      Navigator.of(context).pop(updated);
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _submitting = false;
        _error = error;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final tranche = widget.tranche;
    return AlertDialog(
      title: Text(context.s('Köprü geri ödemesi', 'Bridge repayment')),
      content: SizedBox(
        width: 460,
        child: SingleChildScrollView(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              InlineBanner(
                message: context.s(
                  'Kalan borç: ${formatMoney(tranche.outstandingAmount)} · Anapara: ${formatMoney(tranche.principalAmount)}. '
                      'Geri ödeme tutarı kalan borcu aşamaz.',
                  'Outstanding debt: ${formatMoney(tranche.outstandingAmount)} · Principal: ${formatMoney(tranche.principalAmount)}. '
                      'Repayment amount cannot exceed outstanding debt.',
                ),
              ),
              const SizedBox(height: 14),
              TextField(
                controller: _amountController,
                enabled: !_submitting,
                keyboardType: const TextInputType.numberWithOptions(
                  decimal: true,
                ),
                decoration: InputDecoration(
                  labelText: context.s('Geri ödeme tutarı', 'Repayment amount'),
                  suffixText: _currency,
                ),
              ),
              const SizedBox(height: 12),
              TextField(
                controller: _policyController,
                enabled: !_submitting,
                decoration: InputDecoration(
                  labelText: context.s('Politika sürümü', 'Policy version'),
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
              ? const BusyLabel(label: 'Kaydediliyor')
              : Text(context.s('Geri ödemeyi kaydet', 'Record repayment')),
        ),
      ],
    );
  }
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
                  'Para koruma raporu',
                  style: Theme.of(context).textTheme.titleMedium,
                ),
              ),
              StatusChip(
                label: report.balanced ? 'BALANCED' : 'DRIFT',
                display: report.balanced ? 'Dengede' : 'Fark var',
              ),
            ],
          ),
          const SizedBox(height: 10),
          InfoGrid(
            entries: <InfoEntry>[
              InfoEntry(
                context.s('Açılış nakdi', 'Opening cash'),
                formatMinorUnits(
                  report.openingCash,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                context.s('Dönem girişi', 'Period inflow'),
                formatMinorUnits(report.cashIn, report.currency, report.scale),
              ),
              InfoEntry(
                context.s('Kullanılan rezerv', 'Reserve used'),
                formatMinorUnits(
                  report.reserveUsed,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                context.s('Köprüden kullanılan', 'Drawn from bridge'),
                formatMinorUnits(
                  report.bridgeDrawn,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                'Erken çıkış ödemesi',
                formatMinorUnits(
                  report.exitsPaid,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                context.s('Teslimat ödemeleri', 'Delivery payouts'),
                formatMinorUnits(report.payouts, report.currency, report.scale),
              ),
              InfoEntry(
                context.s('Köprü geri ödemesi', 'Bridge repayment'),
                formatMinorUnits(
                  report.bridgeRepaid,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                context.s('Köprü ücreti', 'Bridge fee'),
                formatMinorUnits(
                  report.bridgeFeesPaid,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                context.s('Rezerve aktarılan', 'Transferred to reserve'),
                formatMinorUnits(
                  report.reserveRefilled,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                context.s('Kapanış nakdi', 'Closing cash'),
                formatMinorUnits(
                  report.closingCash,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                'Fark',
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
            Text('Yok', style: Theme.of(context).textTheme.bodySmall)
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
