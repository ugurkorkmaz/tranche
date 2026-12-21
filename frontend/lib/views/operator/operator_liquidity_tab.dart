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
          'REQUEST_VALIDATION_FAILED',
          'Bir havuz kimliği girin.',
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
      title: 'Likidite durumu',
      subtitle: 'Havuzun rezervini ve köprü kullanımlarını görün. Demo havuzu seçiliyse bilgiler otomatik yüklenir.',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (widget.controller.recentPools.isNotEmpty) ...<Widget>[
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: <Widget>[
                for (final ref in widget.controller.recentPools)
                  ActionChip(
                    avatar: const Icon(Icons.history_rounded, size: 16),
                    label: Text(ref.label),
                    onPressed: _positionBusy
                        ? null
                        : () {
                            _poolId.text = ref.id;
                            _loadPosition();
                          },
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
                  controller: _poolId,
                  enabled: !_positionBusy,
                  decoration: const InputDecoration(
                    labelText: 'Havuz kimliği (gelişmiş)',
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
                label: const Text('Durumu yükle'),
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
              title: 'Henüz likidite durumu yüklenmedi',
              message: 'Bir havuz seçin veya bu oturumdaki havuzlardan birine dokunun.',
            )
          else ...<Widget>[
            if (position.reserve == null)
              const InlineBanner(
                icon: Icons.savings_outlined,
                message: 'Bu havuzda henüz rezerv tanımlı değil. Dönem kapanışından önce aşağıdan rezerv hedefi belirleyin.',
              )
            else ...<Widget>[
              Row(
                children: <Widget>[
                  Expanded(
                    child: Text(
                      'Rezerv · kullanılabilir ${formatMoney(position.reserve!.availableAmount)}',
                      style: Theme.of(context).textTheme.titleMedium,
                    ),
                  ),
                  CodeBadge(
                    label: 'Politika',
                    value: position.reserve!.policyVersion,
                    mono: false,
                  ),
                ],
              ),
              const SizedBox(height: 10),
              InfoGrid(
                entries: <InfoEntry>[
                  InfoEntry(
                    'Hedef',
                    formatMoney(position.reserve!.targetAmount),
                  ),
                  InfoEntry(
                    'Kullanılabilir',
                    formatMoney(position.reserve!.availableAmount),
                  ),
                  InfoEntry(
                    'Rezerv kimliği',
                    CodeBadge(
                      value: position.reserve!.id,
                      copyable: true,
                      label: 'Rezerv',
                      copyLabel: 'Rezerv kimliği',
                    ),
                  ),
                ],
              ),
            ],
            const SizedBox(height: 16),
            Text(
              'Köprü kullanımları (${position.bridgeTranches.length})',
              style: Theme.of(context).textTheme.titleMedium,
            ),
            const SizedBox(height: 8),
            if (position.bridgeTranches.isEmpty)
              Text(
                'Bu havuz için henüz köprü kullanımı açılmadı.',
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
                    DataColumn(label: Text('Kullanım')),
                    DataColumn(label: Text('Anapara')),
                    DataColumn(label: Text('Kalan borç')),
                    DataColumn(label: Text('Durum')),
                    DataColumn(label: Text('Vade')),
                    DataColumn(label: Text('Karar')),
                  ],
                  rows: <DataRow>[
                    for (final tranche in position.bridgeTranches)
                      DataRow(
                        cells: <DataCell>[
                          DataCell(
                            CodeBadge(
                              value: tranche.id,
                              copyable: true,
                              label: 'Kullanım',
                              copyLabel: 'Köprü kullanım kimliği',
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
      title: 'Rezerv hedefi',
      subtitle: 'Havuzun rezerv hedefini belirleyin. Güncelleme mevcut rezerv bakiyesini korur.',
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
                  decoration: const InputDecoration(labelText: 'Hedef tutar'),
                ),
              ),
              _field(
                110,
                TextField(
                  controller: _reserveCurrency,
                  enabled: !_reserveBusy,
                  decoration: const InputDecoration(labelText: 'Para birimi'),
                ),
              ),
              _field(
                95,
                TextField(
                  controller: _reserveScale,
                  enabled: !_reserveBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Basamak'),
                ),
              ),
              _field(
                160,
                TextField(
                  controller: _reservePolicy,
                  enabled: !_reserveBusy,
                  decoration: const InputDecoration(
                    labelText: 'Politika sürümü',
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
            label: Text(_reserveBusy ? 'Kaydediliyor' : 'Rezervi kaydet'),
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
                InfoEntry('Hedef', formatMoney(_reserve!.targetAmount)),
                InfoEntry(
                  'Kullanılabilir',
                  formatMoney(_reserve!.availableAmount),
                ),
                InfoEntry('Politika sürümü', _reserve!.policyVersion),
                InfoEntry(
                  'Rezerv kimliği',
                  CodeBadge(
                    value: _reserve!.id,
                    copyable: true,
                    label: 'Rezerv',
                    copyLabel: 'Rezerv kimliği',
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
      title: 'Dönem kapanışı',
      subtitle: 'Önce köprü borcu ödenir; bekleyen teslimatlar fonlanır; yeni teslimatlar sırayla havuz nakdi, rezerv ve köprü ile karşılanır. Karşılanamayanlar ertelenir veya bekletilir. En sonda para girişi çıkışa tam eşit mi diye kontrol edilir.',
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
                  decoration: const InputDecoration(labelText: 'Dönem'),
                ),
              ),
              _field(
                110,
                TextField(
                  controller: _closeCurrency,
                  enabled: !_closeBusy,
                  decoration: const InputDecoration(labelText: 'Para birimi'),
                ),
              ),
              _field(
                95,
                TextField(
                  controller: _closeScale,
                  enabled: !_closeBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Basamak'),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _closePolicy,
                  enabled: !_closeBusy,
                  decoration: const InputDecoration(
                    labelText: 'Politika sürümü',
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
                  decoration: const InputDecoration(labelText: 'Açılış nakdi'),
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
                  decoration: const InputDecoration(labelText: 'Dönem girişi'),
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
                  decoration: const InputDecoration(
                    labelText: 'Erken çıkış ödemesi',
                  ),
                ),
              ),
              _field(
                145,
                TextField(
                  controller: _slipDelta,
                  enabled: !_closeBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(
                    labelText: 'Erteleme dönemi',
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
                    labelText: 'En fazla erteleme',
                    helperText: '0 = sınırsız',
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
                    labelText: 'En fazla köprü ücreti (bps)',
                  ),
                ),
              ),
              _field(
                300,
                TextField(
                  controller: _facilityId,
                  enabled: !_closeBusy,
                  decoration: const InputDecoration(
                    labelText: 'Köprü tesisi kimliği (isteğe bağlı)',
                    helperText: 'Boşsa en düşük ücretli uygun tesis seçilir',
                  ),
                ),
              ),
              _field(
                160,
                TextField(
                  controller: _bridgeDueOn,
                  enabled: !_closeBusy,
                  decoration: const InputDecoration(
                    labelText: 'Köprü vadesi (isteğe bağlı)',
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
            label: Text(_closeBusy ? 'Kapanıyor' : 'Dönemi kapat'),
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
                    '${result.period}. dönem sonucu',
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                CodeBadge(
                  label: 'Politika',
                  value: result.policyVersion,
                  mono: false,
                ),
              ],
            ),
            const SizedBox(height: 12),
            InfoGrid(
              entries: <InfoEntry>[
                InfoEntry(
                  'Kullanılan rezerv',
                  formatMinorUnits(
                    result.reserveUsed,
                    result.currency,
                    result.scale,
                  ),
                ),
                InfoEntry(
                  'Rezerve aktarılan',
                  formatMinorUnits(
                    result.reserveRefilled,
                    result.currency,
                    result.scale,
                  ),
                ),
                InfoEntry(
                  'Köprüden kullanılan',
                  formatMinorUnits(
                    result.bridgeDrawn,
                    result.currency,
                    result.scale,
                  ),
                ),
                InfoEntry(
                  'Köprü geri ödemesi',
                  formatMinorUnits(
                    result.bridgeRepaid,
                    result.currency,
                    result.scale,
                  ),
                ),
                InfoEntry(
                  'Köprü ücreti',
                  formatMinorUnits(
                    result.bridgeFeesPaid,
                    result.currency,
                    result.scale,
                  ),
                ),
                InfoEntry(
                  'Teslimat ödemeleri',
                  formatMinorUnits(
                    result.payouts,
                    result.currency,
                    result.scale,
                  ),
                ),
                InfoEntry(
                  'Kapanış nakdi',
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
              title: 'Fonlanan teslimatlar',
              ids: result.fundedAllocationIds,
            ),
            _IdGroup(
              title: 'Beklemeden fonlananlar',
              ids: result.rebalancedAllocationIds,
            ),
            _IdGroup(
              title: 'Ertelenen teslimatlar',
              ids: result.slippedAllocationIds,
            ),
            _IdGroup(
              title: 'Beklemeye alınanlar',
              ids: result.heldAllocationIds,
            ),
            _IdGroup(title: 'Erteleme kayıtları', ids: result.slipEventIds),
            _IdGroup(
              title: 'Etkilenen köprü kullanımları',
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
                'Açılış nakdi',
                formatMinorUnits(
                  report.openingCash,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                'Dönem girişi',
                formatMinorUnits(report.cashIn, report.currency, report.scale),
              ),
              InfoEntry(
                'Kullanılan rezerv',
                formatMinorUnits(
                  report.reserveUsed,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                'Köprüden kullanılan',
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
                'Teslimat ödemeleri',
                formatMinorUnits(report.payouts, report.currency, report.scale),
              ),
              InfoEntry(
                'Köprü geri ödemesi',
                formatMinorUnits(
                  report.bridgeRepaid,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                'Köprü ücreti',
                formatMinorUnits(
                  report.bridgeFeesPaid,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                'Rezerve aktarılan',
                formatMinorUnits(
                  report.reserveRefilled,
                  report.currency,
                  report.scale,
                ),
              ),
              InfoEntry(
                'Kapanış nakdi',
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
