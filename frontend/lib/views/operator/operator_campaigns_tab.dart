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
  const OperatorCampaignsTab({
    super.key,
    required this.controller,
    this.readOnly = false,
    this.onUseCampaign,
  });

  final AppController controller;
  final bool readOnly;
  final ValueChanged<CampaignInfo>? onUseCampaign;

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
        context.s(
          'Kampanya kaydedildi: ${saved.code} · ${enumLabel(saved.status)}',
          'Campaign saved: ${saved.code} · ${enumLabel(saved.status)}',
        ),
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
        context.s(
          '${updated.code} ${enumLabel(updated.status)} durumuna alındı.',
          '${updated.code} moved to ${enumLabel(updated.status)}.',
        ),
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
            ? context.s(
                'Örnek kampanyalar zaten kayıtlı.',
                'Sample campaigns are already saved.',
              )
            : context.s(
                '$created örnek kampanya oluşturuldu ve aktifleştirildi.',
                '$created sample campaigns created and activated.',
              ),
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
    final readOnly = widget.readOnly;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        InlineBanner(
          icon: Icons.campaign_outlined,
          message: readOnly
              ? context.s(
                  'Aktif kampanyaları inceleyin ve yeni bir katılımcı planı açmak için seçin. Kampanya ve katılım payı tanımları Yönetim panelinden yapılır.',
                  'Browse active campaigns and select one to open a new member plan. Campaign and participation fee pricing is managed in the Admin panel.',
                )
              : context.s(
                  'Kampanyalar ürün kataloğunuzdur: vade, taksit, teslimat yöntemi, erken çıkış/devir/revizyon izinleri, katılım payı, rezerv ve köprü varsayımlarını burada tanımlayın.',
                  'Campaigns are your product catalog: define term, installments, delivery method, early exit/transfer/revision rules, participation fee, reserve, and bridge assumptions here.',
                ),
        ),
        const SizedBox(height: 16),
        _buildListCard(controller),
        if (!readOnly) ...<Widget>[
          const SizedBox(height: 16),
          _buildFormCard(controller),
        ],
      ],
    );
  }

  Widget _buildListCard(AppController controller) {
    final readOnly = widget.readOnly;
    final campaigns = readOnly
        ? controller.campaigns
              .where((item) => item.status == 'CAMPAIGN_STATUS_ACTIVE')
              .toList(growable: false)
        : controller.campaigns;
    return SectionCard(
      title: context.s('Kampanya kataloğu', 'Campaign catalog'),
      subtitle: readOnly
          ? context.s(
              'Aktif kampanyalar ve katılım payı koşulları.',
              'Active campaigns and participation fee terms.',
            )
          : context.s(
              'Kayıtlı kampanyaları görün, taslakları düzenleyin, aktifleştirin veya arşivleyin.',
              'View saved campaigns, edit drafts, activate, or archive them.',
            ),
      trailing: Wrap(
        spacing: 8,
        runSpacing: 8,
        children: <Widget>[
          if (!readOnly)
            OutlinedButton.icon(
              onPressed: _sampleBusy || _busy ? null : _createSamples,
              icon: _sampleBusy
                  ? const InlineSpinner(size: 14)
                  : const Icon(Icons.auto_awesome_rounded, size: 16),
              label: Text(context.s('Örnek kampanyalar', 'Sample campaigns')),
            ),
          OutlinedButton.icon(
            onPressed: controller.listsBusy ? null : controller.refreshLists,
            icon: controller.listsBusy
                ? const InlineSpinner(size: 14)
                : const Icon(Icons.refresh_rounded, size: 16),
            label: Text(context.s('Listeyi yenile', 'Refresh list')),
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
            EmptyState(
              icon: Icons.campaign_outlined,
              title: readOnly
                  ? context.s(
                      'Henüz aktif kampanya yok',
                      'No active campaigns yet',
                    )
                  : context.s('Henüz kampanya yok', 'No campaigns yet'),
              message: readOnly
                  ? context.s(
                      'Yönetim panelinden bir kampanya oluşturup aktifleştirin.',
                      'Create and activate a campaign from the Admin panel.',
                    )
                  : context.s(
                      'Aşağıdaki formla ilk ürününüzü tanımlayın veya “Örnek kampanyalar” ile üç hazır kampanya ekleyin.',
                      'Define your first product with the form below or add three starter campaigns with “Sample campaigns”.',
                    ),
            )
          else
            SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: DataTable(
                headingRowHeight: 38,
                dataRowMinHeight: 48,
                dataRowMaxHeight: 64,
                columnSpacing: 20,
                columns: <DataColumn>[
                  DataColumn(label: Text(context.s('Kod', 'Code'))),
                  DataColumn(label: Text(context.s('Kampanya', 'Campaign'))),
                  DataColumn(label: Text(context.s('Ürün', 'Product'))),
                  DataColumn(
                    label: Text(
                      context.s('Vade / Taksit', 'Term / Installment'),
                    ),
                  ),
                  DataColumn(label: Text(context.s('Hedef', 'Target'))),
                  DataColumn(
                    label: Text(context.s('Katılım payı', 'Participation fee')),
                  ),
                  DataColumn(
                    label: Text(context.s('Toplam maliyet', 'Total cost')),
                  ),
                  DataColumn(label: Text(context.s('Teslimat', 'Delivery'))),
                  DataColumn(label: Text(context.s('Durum', 'Status'))),
                  DataColumn(label: Text(context.s('İşlem', 'Action'))),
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
                            context.s(
                              '${campaign.termMonths} ay · ${formatMoney(campaign.installmentAmount)}',
                              '${campaign.termMonths} months · ${formatMoney(campaign.installmentAmount)}',
                            ),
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
                          readOnly
                              ? TextButton.icon(
                                  onPressed: widget.onUseCampaign == null
                                      ? null
                                      : () => widget.onUseCampaign!(campaign),
                                  icon: const Icon(
                                    Icons.playlist_add_rounded,
                                    size: 16,
                                  ),
                                  label: Text(
                                    context.s(
                                      'Bu kampanyayı kullan',
                                      'Use this campaign',
                                    ),
                                  ),
                                )
                              : _actionBusyId == campaign.id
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
                                        child: Text(
                                          context.s('Düzenle', 'Edit'),
                                        ),
                                      ),
                                      TextButton(
                                        onPressed: () => _campaignAction(
                                          campaign,
                                          activate: true,
                                        ),
                                        child: Text(
                                          context.s('Aktifleştir', 'Activate'),
                                        ),
                                      ),
                                    ],
                                    if (campaign.status ==
                                        'CAMPAIGN_STATUS_ACTIVE')
                                      TextButton(
                                        onPressed: () => _campaignAction(
                                          campaign,
                                          activate: false,
                                        ),
                                        child: Text(
                                          context.s('Arşivle', 'Archive'),
                                        ),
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
      title: editing
          ? context.s('Taslak kampanyayı düzenle', 'Edit draft campaign')
          : context.s('Yeni kampanya tanımla', 'Define a new campaign'),
      subtitle: editing
          ? context.s(
              'Sadece taslak kampanyalar düzenlenebilir. Kaydettiğinizde katalog güncellenir.',
              'Only draft campaigns can be edited. Saving updates the catalog.',
            )
          : context.s(
              'Taslak olarak oluşturulan kampanya, “Aktifleştir” dediğinizde katılımcılara sunulan ürün kataloğunda görünür.',
              'A campaign created as draft appears in the member-facing catalog once you activate it.',
            ),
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
                  decoration: InputDecoration(
                    labelText: context.s('Kampanya kodu', 'Campaign code'),
                  ),
                ),
              ),
              _field(
                250,
                TextField(
                  controller: _name,
                  enabled: !_busy,
                  decoration: InputDecoration(
                    labelText: context.s('Kampanya adı', 'Campaign name'),
                  ),
                ),
              ),
              _field(
                160,
                TextField(
                  controller: _productType,
                  enabled: !_busy,
                  decoration: InputDecoration(
                    labelText: context.s('Ürün türü', 'Product type'),
                    hintText: context.s(
                      'KONUT, TAŞIT, GENEL',
                      'HOUSING, VEHICLE, GENERAL',
                    ),
                  ),
                ),
              ),
              _field(
                280,
                TextField(
                  controller: _description,
                  enabled: !_busy,
                  decoration: InputDecoration(
                    labelText: context.s(
                      'Açıklama (isteğe bağlı)',
                      'Description (optional)',
                    ),
                  ),
                ),
              ),
              _field(
                110,
                TextField(
                  controller: _currency,
                  enabled: !_busy,
                  decoration: InputDecoration(
                    labelText: context.s('Para birimi', 'Currency'),
                  ),
                ),
              ),
              _field(
                95,
                TextField(
                  controller: _scale,
                  enabled: !_busy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s('Basamak', 'Decimal places'),
                  ),
                  onChanged: (_) => _syncTarget(),
                ),
              ),
              _field(
                120,
                TextField(
                  controller: _termMonths,
                  enabled: !_busy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s('Vade (ay)', 'Term (months)'),
                  ),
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
                  decoration: InputDecoration(
                    labelText: context.s('Aylık taksit', 'Monthly installment'),
                  ),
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
                  decoration: InputDecoration(
                    labelText: context.s('Hedef tutar', 'Target amount'),
                    helperText: context.s(
                      'Taksit × vade',
                      'Installment × term',
                    ),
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
                  decoration: InputDecoration(
                    labelText: context.s(
                      'Katılım payı (sabit)',
                      'Participation fee (fixed)',
                    ),
                    helperText: context.s(
                      'Taksitlerle birlikte tahsil edilir',
                      'Collected with installments',
                    ),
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
                  decoration: InputDecoration(
                    labelText: context.s(
                      'Katılım payı oranı (%)',
                      'Participation fee rate (%)',
                    ),
                    helperText: context.s(
                      'Hedef tutar üzerinden',
                      'Of target amount',
                    ),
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
                  decoration: InputDecoration(
                    labelText: context.s('Hedef dönem', 'Target period'),
                  ),
                ),
              ),
              _field(
                190,
                DropdownButtonFormField<String>(
                  isExpanded: true,
                  key: ValueKey<String>(_strategy),
                  initialValue: _strategy,
                  decoration: InputDecoration(
                    labelText: context.s('Teslimat yöntemi', 'Delivery method'),
                  ),
                  items: <DropdownMenuItem<String>>[
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_LOTTERY',
                      child: Text(context.s('Kura', 'Lottery')),
                    ),
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_SEQUENTIAL',
                      child: Text(context.s('Sıralı', 'Sequential')),
                    ),
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_SPLIT',
                      child: Text(context.s('Parçalı', 'Split')),
                    ),
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_ACCELERATED',
                      child: Text(context.s('Koşullu erken', 'Accelerated')),
                    ),
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_REVISED',
                      child: Text(context.s('Revizyonlu', 'Revised')),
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
                  decoration: InputDecoration(
                    labelText: context.s('Parça sayısı', 'Split count'),
                    helperText: context.s(
                      'Parçalı teslimat için',
                      'For split delivery',
                    ),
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
                  decoration: InputDecoration(
                    labelText: context.s('Rezerv hedefi', 'Reserve target'),
                  ),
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
                  decoration: InputDecoration(
                    labelText: context.s('Köprü limiti', 'Bridge limit'),
                  ),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _bridgeFeeBps,
                  enabled: !_busy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s(
                      'Köprü ücreti (bps)',
                      'Bridge fee (bps)',
                    ),
                  ),
                ),
              ),
              _field(
                140,
                TextField(
                  controller: _policyVersion,
                  enabled: !_busy,
                  decoration: InputDecoration(
                    labelText: context.s('Politika sürümü', 'Policy version'),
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
                label: Text(
                  context.s('Erken çıkış izinli', 'Early exit allowed'),
                ),
                selected: _earlyExitAllowed,
                onSelected: _busy
                    ? null
                    : (value) => setState(() => _earlyExitAllowed = value),
              ),
              FilterChip(
                label: Text(context.s('Devir izinli', 'Transfer allowed')),
                selected: _transferAllowed,
                onSelected: _busy
                    ? null
                    : (value) => setState(() => _transferAllowed = value),
              ),
              FilterChip(
                label: Text(context.s('Revizyon izinli', 'Revision allowed')),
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
                      ? context.s('Kaydediliyor', 'Saving')
                      : editing
                      ? context.s('Kampanyayı güncelle', 'Update campaign')
                      : context.s('Kampanya oluştur', 'Create campaign'),
                ),
              ),
              if (editing)
                OutlinedButton.icon(
                  onPressed: _busy ? null : () => setState(() => _resetForm()),
                  icon: const Icon(Icons.close_rounded, size: 17),
                  label: Text(
                    context.s('Yeni kampanyaya dön', 'Back to new campaign'),
                  ),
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
              message: context.s(
                'Kampanya listesi yenilenemedi. Bağlantıyı kontrol edip “Listeyi yenile” düğmesini kullanın.',
                'Campaign list could not be refreshed. Check the connection and use “Refresh list”.',
              ),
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
