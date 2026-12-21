import 'package:material_ui/material_ui.dart';

import '../../core/api_exception.dart';
import '../../core/formatting.dart';
import '../../core/l10n.dart';
import '../../core/models.dart';
import '../../core/money.dart';
import '../../state/app_controller.dart';
import '../../theme/app_theme.dart';
import '../../widgets/ui.dart';

class OperatorCampaignsTab extends StatefulWidget {
  const OperatorCampaignsTab({super.key, required this.controller});

  final AppController controller;

  @override
  State<OperatorCampaignsTab> createState() => _OperatorCampaignsTabState();
}

class _OperatorCampaignsTabState extends State<OperatorCampaignsTab> {
  final _code = TextEditingController();
  final _name = TextEditingController();
  final _description = TextEditingController();
  final _productType = TextEditingController(text: 'KONUT');
  final _currency = TextEditingController(text: 'TRY');
  final _scale = TextEditingController(text: '2');
  final _termMonths = TextEditingController(text: '24');
  final _installment = TextEditingController(text: '1000.00');
  final _target = TextEditingController(text: '24000.00');
  final _targetPeriod = TextEditingController(text: '3');
  final _splitCount = TextEditingController(text: '2');
  final _reserveTarget = TextEditingController(text: '5000.00');
  final _bridgeCap = TextEditingController(text: '50000.00');
  final _bridgeFeeBps = TextEditingController(text: '150');
  final _feeFixed = TextEditingController(text: '0.00');
  final _feeBps = TextEditingController(text: '0');
  final _policyVersion = TextEditingController(text: 'v1');
  String _strategy = 'DELIVERY_STRATEGY_LOTTERY';
  bool _earlyExitAllowed = true;
  bool _transferAllowed = true;
  bool _revisionAllowed = true;
  String? _editingId;
  bool _busy = false;
  String? _actionBusyId;
  bool _sampleBusy = false;
  Object? _formError;
  Object? _actionError;

  @override
  void dispose() {
    for (final controller in <TextEditingController>[
      _code,
      _name,
      _description,
      _productType,
      _currency,
      _scale,
      _termMonths,
      _installment,
      _target,
      _targetPeriod,
      _splitCount,
      _reserveTarget,
      _bridgeCap,
      _bridgeFeeBps,
      _feeFixed,
      _feeBps,
      _policyVersion,
    ]) {
      controller.dispose();
    }
    super.dispose();
  }

  ApiException _localError(String code, String message) {
    return ApiException(statusCode: null, code: code, message: message);
  }

  void _syncTarget() {
    final scale = int.tryParse(_scale.text.trim());
    final term = int.tryParse(_termMonths.text.trim());
    if (scale == null || scale < 0 || scale > 9 || term == null || term <= 0) {
      return;
    }
    try {
      final installment = parseMajorToMinor(_installment.text, scale);
      _target.text = majorInputFromMoney(
        Money(
          currency: _currency.text.trim().toUpperCase(),
          amount: installment * term,
          scale: scale,
        ),
      );
    } on FormatException {
      // Keep the current target text while the installment field is invalid.
    }
  }

  void _applyCampaign(CampaignInfo campaign) {
    _editingId = campaign.id;
    _code.text = campaign.code;
    _name.text = campaign.name;
    _description.text = campaign.description;
    _productType.text = campaign.productType;
    _currency.text = campaign.currency;
    _scale.text = '${campaign.scale}';
    _termMonths.text = '${campaign.termMonths}';
    _installment.text = majorInputFromMoney(campaign.installmentAmount);
    _target.text = majorInputFromMoney(campaign.targetAmount);
    _targetPeriod.text = '${campaign.targetPeriod}';
    _strategy = campaign.deliveryStrategy;
    _splitCount.text = '${campaign.splitCount}';
    _earlyExitAllowed = campaign.earlyExitAllowed;
    _transferAllowed = campaign.transferAllowed;
    _revisionAllowed = campaign.revisionAllowed;
    _reserveTarget.text = majorInputFromMoney(campaign.reserveTarget);
    _bridgeCap.text = majorInputFromMoney(campaign.bridgeCap);
    _bridgeFeeBps.text = '${campaign.bridgeFeeBps}';
    _feeFixed.text = majorInputFromMoney(campaign.participationFeeFixed);
    _feeBps.text = _bpsToPercentInput(campaign.participationFeeBps);
    _policyVersion.text = campaign.policyVersion;
    _formError = null;
  }

  void _resetForm() {
    _editingId = null;
    _code.clear();
    _name.clear();
    _description.clear();
    _productType.text = 'KONUT';
    _currency.text = 'TRY';
    _scale.text = '2';
    _termMonths.text = '24';
    _installment.text = '1000.00';
    _target.text = '24000.00';
    _targetPeriod.text = '3';
    _strategy = 'DELIVERY_STRATEGY_LOTTERY';
    _splitCount.text = '2';
    _earlyExitAllowed = true;
    _transferAllowed = true;
    _revisionAllowed = true;
    _reserveTarget.text = '5000.00';
    _bridgeCap.text = '50000.00';
    _bridgeFeeBps.text = '150';
    _feeFixed.text = '0.00';
    _feeBps.text = '0';
    _policyVersion.text = 'v1';
    _formError = null;
  }

  Future<void> _submit() async {
    final api = widget.controller.api;
    if (api == null) return;
    final scale = int.tryParse(_scale.text.trim());
    final term = int.tryParse(_termMonths.text.trim());
    final targetPeriod = int.tryParse(_targetPeriod.text.trim());
    final splitCount = int.tryParse(_splitCount.text.trim()) ?? 2;
    final bridgeFee = int.tryParse(_bridgeFeeBps.text.trim());
    int feeBps;
    try {
      feeBps = parsePercentToBps(
        _feeBps.text.trim().isEmpty ? '0' : _feeBps.text,
      );
    } on FormatException catch (error) {
      setState(
        () => _formError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Katılım payı oranı: ${error.message}',
        ),
      );
      return;
    }
    if (scale == null || scale < 0 || scale > 9) {
      setState(
        () => _formError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Basamak 0 ile 9 arasında olmalıdır.',
        ),
      );
      return;
    }
    if (term == null || term <= 0) {
      setState(
        () => _formError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Vade pozitif tam sayı olmalıdır.',
        ),
      );
      return;
    }
    if (targetPeriod == null || targetPeriod <= 0) {
      setState(
        () => _formError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Hedef dönem pozitif tam sayı olmalıdır.',
        ),
      );
      return;
    }
    if (bridgeFee == null || bridgeFee < 0 || bridgeFee > 100000) {
      setState(
        () => _formError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Köprü ücreti 0 ile 100000 bps arasında olmalıdır.',
        ),
      );
      return;
    }
    final currency = _currency.text.trim().toUpperCase();
    Money parseMoney(String text, String label) {
      try {
        return Money(
          currency: currency,
          amount: parseMajorToMinor(text, scale),
          scale: scale,
        );
      } on FormatException catch (error) {
        throw FormatException('$label: ${error.message}');
      }
    }

    late Money installment;
    late Money target;
    late Money reserve;
    late Money bridge;
    late Money feeFixed;
    try {
      installment = parseMoney(_installment.text, 'Aylık taksit');
      target = parseMoney(_target.text, 'Hedef tutar');
      reserve = parseMoney(_reserveTarget.text, 'Rezerv hedefi');
      bridge = parseMoney(_bridgeCap.text, 'Köprü limiti');
      feeFixed = _feeFixed.text.trim().isEmpty
          ? Money(currency: currency, amount: 0, scale: scale)
          : parseMoney(_feeFixed.text, 'Katılım payı (sabit)');
      calculateParticipationFee(
        targetAmount: target.amount,
        fixedAmount: feeFixed.amount,
        bps: feeBps,
      );
    } on FormatException catch (error) {
      setState(
        () => _formError = _localError(
          'REQUEST_VALIDATION_FAILED',
          error.message,
        ),
      );
      return;
    }
    setState(() {
      _busy = true;
      _formError = null;
      _actionError = null;
    });
    try {
      final CampaignInfo saved;
      if (_editingId == null) {
        saved = await api.createCampaign(
          code: _code.text.trim(),
          name: _name.text.trim(),
          description: _description.text.trim(),
          productType: _productType.text.trim(),
          installmentAmount: installment,
          targetAmount: target,
          reserveTarget: reserve,
          bridgeCap: bridge,
          termMonths: term,
          targetPeriod: targetPeriod,
          deliveryStrategy: _strategy,
          splitCount: splitCount,
          earlyExitAllowed: _earlyExitAllowed,
          transferAllowed: _transferAllowed,
          revisionAllowed: _revisionAllowed,
          bridgeFeeBps: bridgeFee,
          participationFeeFixed: feeFixed,
          participationFeeBps: feeBps,
          policyVersion: _policyVersion.text.trim(),
        );
      } else {
        saved = await api.updateCampaign(
          campaignId: _editingId!,
          code: _code.text.trim(),
          name: _name.text.trim(),
          description: _description.text.trim(),
          productType: _productType.text.trim(),
          installmentAmount: installment,
          targetAmount: target,
          reserveTarget: reserve,
          bridgeCap: bridge,
          termMonths: term,
          targetPeriod: targetPeriod,
          deliveryStrategy: _strategy,
          splitCount: splitCount,
          earlyExitAllowed: _earlyExitAllowed,
          transferAllowed: _transferAllowed,
          revisionAllowed: _revisionAllowed,
          bridgeFeeBps: bridgeFee,
          participationFeeFixed: feeFixed,
          participationFeeBps: feeBps,
          policyVersion: _policyVersion.text.trim(),
        );
      }
      if (!mounted) return;
      setState(() {
        _busy = false;
        _applyCampaign(saved);
      });
      showMessage(
        context,
        'Kampanya kaydedildi: ${saved.code} · ${enumLabel(saved.status)}',
      );
      await widget.controller.refreshLists();
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _formError = error;
      });
    }
  }

  Future<void> _campaignAction(
    CampaignInfo campaign, {
    required bool activate,
  }) async {
    final api = widget.controller.api;
    if (api == null) return;
    setState(() {
      _actionBusyId = campaign.id;
      _actionError = null;
    });
    try {
      final updated = activate
          ? await api.activateCampaign(campaign.id)
          : await api.archiveCampaign(campaign.id);
      if (!mounted) return;
      setState(() => _actionBusyId = null);
      showMessage(
        context,
        '${updated.code} ${enumLabel(updated.status)} durumuna alındı.',
      );
      await widget.controller.refreshLists();
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _actionBusyId = null;
        _actionError = error;
      });
    }
  }

  Future<void> _createSamples() async {
    setState(() {
      _sampleBusy = true;
      _actionError = null;
    });
    try {
      final created = await widget.controller.createSampleCampaigns();
      if (!mounted) return;
      setState(() => _sampleBusy = false);
      showMessage(
        context,
        created == 0
            ? 'Örnek kampanyalar zaten kayıtlı.'
            : '$created örnek kampanya oluşturuldu ve aktifleştirildi.',
      );
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _sampleBusy = false;
        _actionError = error;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final controller = widget.controller;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        const InlineBanner(
          icon: Icons.campaign_outlined,
          message: 'Kampanyalar ürün kataloğunuzdur: vade, taksit, teslimat yöntemi, erken çıkış/devir/revizyon izinleri, rezerv ve köprü varsayımlarını burada tanımlayın. Aktif kampanyalar katılımcılara sunulan ürünlerdir.',
        ),
        const SizedBox(height: 16),
        _buildListCard(controller),
        const SizedBox(height: 16),
        _buildFormCard(controller),
      ],
    );
  }

  Widget _buildListCard(AppController controller) {
    final campaigns = controller.campaigns;
    return SectionCard(
      title: 'Kampanya kataloğu',
      subtitle: 'Kayıtlı kampanyaları görün, taslakları düzenleyin, aktifleştirin veya arşivleyin.',
      trailing: Wrap(
        spacing: 8,
        runSpacing: 8,
        children: <Widget>[
          OutlinedButton.icon(
            onPressed: _sampleBusy || _busy ? null : _createSamples,
            icon: _sampleBusy
                ? const InlineSpinner(size: 14)
                : const Icon(Icons.auto_awesome_rounded, size: 16),
            label: const Text('Örnek kampanyalar'),
          ),
          OutlinedButton.icon(
            onPressed: controller.listsBusy ? null : controller.refreshLists,
            icon: controller.listsBusy
                ? const InlineSpinner(size: 14)
                : const Icon(Icons.refresh_rounded, size: 16),
            label: const Text('Listeyi yenile'),
          ),
        ],
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (_actionError != null) ...<Widget>[
            ApiErrorPanel(error: _actionError!),
            const SizedBox(height: 12),
          ],
          if (campaigns.isEmpty)
            const EmptyState(
              icon: Icons.campaign_outlined,
              title: 'Henüz kampanya yok',
              message: 'Aşağıdaki formla ilk ürününüzü tanımlayın veya “Örnek kampanyalar” ile üç hazır kampanya ekleyin.',
            )
          else
            SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: DataTable(
                headingRowHeight: 38,
                dataRowMinHeight: 48,
                dataRowMaxHeight: 64,
                columnSpacing: 20,
                columns: const <DataColumn>[
                  DataColumn(label: Text('Kod')),
                  DataColumn(label: Text('Kampanya')),
                  DataColumn(label: Text('Ürün')),
                  DataColumn(label: Text('Vade / Taksit')),
                  DataColumn(label: Text('Hedef')),
                  DataColumn(label: Text('Katılım payı')),
                  DataColumn(label: Text('Toplam maliyet')),
                  DataColumn(label: Text('Teslimat')),
                  DataColumn(label: Text('Durum')),
                  DataColumn(label: Text('İşlem')),
                ],
                rows: <DataRow>[
                  for (final campaign in campaigns)
                    DataRow(
                      cells: <DataCell>[
                        DataCell(
                          Text(
                            campaign.code,
                            style: const TextStyle(
                              fontFamily: 'monospace',
                              fontSize: 12,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                        ),
                        DataCell(
                          ConstrainedBox(
                            constraints: const BoxConstraints(maxWidth: 230),
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              mainAxisAlignment: MainAxisAlignment.center,
                              children: <Widget>[
                                Text(
                                  campaign.name,
                                  style: const TextStyle(
                                    fontWeight: FontWeight.w600,
                                  ),
                                  overflow: TextOverflow.ellipsis,
                                ),
                                if (campaign.description.isNotEmpty)
                                  Text(
                                    campaign.description,
                                    style: Theme.of(context)
                                        .textTheme
                                        .bodySmall,
                                    overflow: TextOverflow.ellipsis,
                                  ),
                              ],
                            ),
                          ),
                        ),
                        DataCell(Text(campaign.productType)),
                        DataCell(
                          Text(
                            '${campaign.termMonths} ay · ${formatMoney(campaign.installmentAmount)}',
                          ),
                        ),
                        DataCell(Text(formatMoney(campaign.targetAmount))),
                        DataCell(
                          Text(
                            campaign.participationFeeBps > 0
                                ? '${formatMoney(campaign.participationFeeTotal)} (${formatBpsPercent(campaign.participationFeeBps)})'
                                : formatMoney(campaign.participationFeeTotal),
                          ),
                        ),
                        DataCell(Text(formatMoney(campaign.totalMemberCost))),
                        DataCell(Text(enumLabel(campaign.deliveryStrategy))),
                        DataCell(StatusChip(label: campaign.status)),
                        DataCell(
                          _actionBusyId == campaign.id
                              ? const InlineSpinner(size: 14)
                              : Row(
                                  mainAxisSize: MainAxisSize.min,
                                  children: <Widget>[
                                    if (campaign.status ==
                                        'CAMPAIGN_STATUS_DRAFT') ...<Widget>[
                                      TextButton(
                                        onPressed: () => setState(() {
                                          _applyCampaign(campaign);
                                        }),
                                        child: const Text('Düzenle'),
                                      ),
                                      TextButton(
                                        onPressed: () => _campaignAction(
                                          campaign,
                                          activate: true,
                                        ),
                                        child: const Text('Aktifleştir'),
                                      ),
                                    ],
                                    if (campaign.status ==
                                        'CAMPAIGN_STATUS_ACTIVE')
                                      TextButton(
                                        onPressed: () => _campaignAction(
                                          campaign,
                                          activate: false,
                                        ),
                                        child: const Text('Arşivle'),
                                      ),
                                    if (campaign.status ==
                                        'CAMPAIGN_STATUS_ARCHIVED')
                                      const Text('—'),
                                  ],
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

  Widget _buildFormCard(AppController controller) {
    final editing = _editingId != null;
    return SectionCard(
      title: editing ? 'Taslak kampanyayı düzenle' : 'Yeni kampanya tanımla',
      subtitle: editing
          ? 'Sadece taslak kampanyalar düzenlenebilir. Kaydettiğinizde katalog güncellenir.'
          : 'Taslak olarak oluşturulan kampanya, “Aktifleştir” dediğinizde katılımcılara sunulan ürün kataloğunda görünür.',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Wrap(
            spacing: 12,
            runSpacing: 12,
            children: <Widget>[
              _field(
                150,
                TextField(
                  controller: _code,
                  enabled: !_busy,
                  decoration: const InputDecoration(labelText: 'Kampanya kodu'),
                ),
              ),
              _field(
                250,
                TextField(
                  controller: _name,
                  enabled: !_busy,
                  decoration: const InputDecoration(labelText: 'Kampanya adı'),
                ),
              ),
              _field(
                160,
                TextField(
                  controller: _productType,
                  enabled: !_busy,
                  decoration: const InputDecoration(
                    labelText: 'Ürün türü',
                    hintText: 'KONUT, TAŞIT, GENEL',
                  ),
                ),
              ),
              _field(
                280,
                TextField(
                  controller: _description,
                  enabled: !_busy,
                  decoration: const InputDecoration(
                    labelText: 'Açıklama (isteğe bağlı)',
                  ),
                ),
              ),
              _field(
                110,
                TextField(
                  controller: _currency,
                  enabled: !_busy,
                  decoration: const InputDecoration(labelText: 'Para birimi'),
                ),
              ),
              _field(
                95,
                TextField(
                  controller: _scale,
                  enabled: !_busy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Basamak'),
                  onChanged: (_) => _syncTarget(),
                ),
              ),
              _field(
                120,
                TextField(
                  controller: _termMonths,
                  enabled: !_busy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Vade (ay)'),
                  onChanged: (_) => _syncTarget(),
                ),
              ),
              _field(
                160,
                TextField(
                  controller: _installment,
                  enabled: !_busy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: const InputDecoration(labelText: 'Aylık taksit'),
                  onChanged: (_) => _syncTarget(),
                ),
              ),
              _field(
                170,
                TextField(
                  controller: _target,
                  enabled: !_busy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: const InputDecoration(
                    labelText: 'Hedef tutar',
                    helperText: 'Taksit × vade',
                  ),
                ),
              ),
              _field(
                170,
                TextField(
                  controller: _feeFixed,
                  enabled: !_busy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: const InputDecoration(
                    labelText: 'Katılım payı (sabit)',
                    helperText: 'Peşin + taksitle ayrıştırılır',
                  ),
                  onChanged: (_) => setState(() {}),
                ),
              ),
              _field(
                170,
                TextField(
                  controller: _feeBps,
                  enabled: !_busy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: const InputDecoration(
                    labelText: 'Katılım payı oranı (%)',
                    helperText: 'Hedef tutar üzerinden',
                  ),
                  onChanged: (_) => setState(() {}),
                ),
              ),
              _field(
                130,
                TextField(
                  controller: _targetPeriod,
                  enabled: !_busy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Hedef dönem'),
                ),
              ),
              _field(
                190,
                DropdownButtonFormField<String>(
                  isExpanded: true,
                  key: ValueKey<String>(_strategy),
                  initialValue: _strategy,
                  decoration: const InputDecoration(
                    labelText: 'Teslimat yöntemi',
                  ),
                  items: const <DropdownMenuItem<String>>[
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_LOTTERY',
                      child: Text('Kura'),
                    ),
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_SEQUENTIAL',
                      child: Text('Sıralı'),
                    ),
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_SPLIT',
                      child: Text('Parçalı'),
                    ),
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_ACCELERATED',
                      child: Text('Koşullu erken'),
                    ),
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_REVISED',
                      child: Text('Revizyonlu'),
                    ),
                  ],
                  onChanged: _busy
                      ? null
                      : (value) {
                          if (value != null) {
                            setState(() => _strategy = value);
                          }
                        },
                ),
              ),
              _field(
                120,
                TextField(
                  controller: _splitCount,
                  enabled: !_busy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(
                    labelText: 'Parça sayısı',
                    helperText: 'SPLIT için',
                  ),
                ),
              ),
              _field(
                160,
                TextField(
                  controller: _reserveTarget,
                  enabled: !_busy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: const InputDecoration(labelText: 'Rezerv hedefi'),
                ),
              ),
              _field(
                160,
                TextField(
                  controller: _bridgeCap,
                  enabled: !_busy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: const InputDecoration(labelText: 'Köprü limiti'),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _bridgeFeeBps,
                  enabled: !_busy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(
                    labelText: 'Köprü ücreti (bps)',
                  ),
                ),
              ),
              _field(
                140,
                TextField(
                  controller: _policyVersion,
                  enabled: !_busy,
                  decoration: const InputDecoration(
                    labelText: 'Politika sürümü',
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 14),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: <Widget>[
              FilterChip(
                label: const Text('Erken çıkış izinli'),
                selected: _earlyExitAllowed,
                onSelected: _busy
                    ? null
                    : (value) => setState(() => _earlyExitAllowed = value),
              ),
              FilterChip(
                label: const Text('Devir izinli'),
                selected: _transferAllowed,
                onSelected: _busy
                    ? null
                    : (value) => setState(() => _transferAllowed = value),
              ),
              FilterChip(
                label: const Text('Revizyon izinli'),
                selected: _revisionAllowed,
                onSelected: _busy
                    ? null
                    : (value) => setState(() => _revisionAllowed = value),
              ),
            ],
          ),
          const SizedBox(height: 12),
          _buildFeePreview(),
          const SizedBox(height: 14),
          Wrap(
            spacing: 10,
            runSpacing: 8,
            children: <Widget>[
              FilledButton.icon(
                onPressed: _busy ? null : _submit,
                icon: _busy
                    ? const InlineSpinner(size: 16)
                    : Icon(
                        editing ? Icons.save_rounded : Icons.add_rounded,
                        size: 18,
                      ),
                label: Text(
                  _busy
                      ? 'Kaydediliyor'
                      : editing
                      ? 'Kampanyayı güncelle'
                      : 'Kampanya oluştur',
                ),
              ),
              if (editing)
                OutlinedButton.icon(
                  onPressed: _busy ? null : () => setState(() => _resetForm()),
                  icon: const Icon(Icons.close_rounded, size: 17),
                  label: const Text('Yeni kampanyaya dön'),
                ),
            ],
          ),
          if (_formError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _formError!),
          ],
          if (controller.listsError != null) ...<Widget>[
            const SizedBox(height: 12),
            InlineBanner(
              tone: BannerTone.warning,
              message: 'Kampanya listesi yenilenemedi. Bağlantıyı kontrol edip “Listeyi yenile” düğmesini kullanın.',
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildFeePreview() {
    final scale = int.tryParse(_scale.text.trim());
    final count = int.tryParse(_termMonths.text.trim());
    if (scale == null ||
        scale < 0 ||
        scale > 9 ||
        count == null ||
        count <= 0) {
      return const SizedBox.shrink();
    }
    try {
      final currency = _currency.text.trim().toUpperCase();
      final target = parseMajorToMinor(_target.text, scale);
      final fixed = _feeFixed.text.trim().isEmpty
          ? 0
          : parseMajorToMinor(_feeFixed.text, scale);
      final bps = parsePercentToBps(
        _feeBps.text.trim().isEmpty ? '0' : _feeBps.text,
      );
      final totalFee = calculateParticipationFee(
        targetAmount: target,
        fixedAmount: fixed,
        bps: bps,
      );
      final monthly = distributeParticipationFee(totalFee, count).first;
      final feeMoney = Money(
        currency: currency,
        amount: totalFee,
        scale: scale,
      );
      final totalMoney = Money(
        currency: currency,
        amount: target + totalFee,
        scale: scale,
      );
      final monthlyMoney = Money(
        currency: currency,
        amount: monthly,
        scale: scale,
      );
      return Container(
        width: double.infinity,
        padding: const EdgeInsets.all(12),
        decoration: BoxDecoration(
          color: AppColors.brandSoft,
          borderRadius: BorderRadius.circular(10),
        ),
        child: Text(
          context.s(
            'Toplam katılım payı: ${formatMoney(feeMoney)} · Aylık katılım payı (ilk taksit): ${formatMoney(monthlyMoney)} · Müşteri toplam maliyeti: ${formatMoney(totalMoney)}',
            'Total participation fee: ${formatMoney(feeMoney)} · Monthly participation fee (first installment): ${formatMoney(monthlyMoney)} · Total member cost: ${formatMoney(totalMoney)}',
          ),
          style: const TextStyle(fontWeight: FontWeight.w600, fontSize: 13),
        ),
      );
    } on FormatException {
      return const SizedBox.shrink();
    }
  }

  String _bpsToPercentInput(int bps) {
    final whole = bps ~/ 100;
    final fraction = bps % 100;
    if (fraction == 0) return '$whole';
    if (fraction % 10 == 0) return '$whole.${fraction ~/ 10}';
    return '$whole.${fraction.toString().padLeft(2, '0')}';
  }

  Widget _field(double width, Widget child) =>
      SizedBox(width: width, child: child);
}
