import 'package:material_ui/material_ui.dart';

import '../../core/api_exception.dart';
import '../../core/formatting.dart';
import '../../core/l10n.dart';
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
    final selectedParticipant = widget.controller.participantIdForQuota(
      selectedQuota,
    );
    if (selectedParticipant != null && selectedParticipant.isNotEmpty) {
      _collParticipantId.text = selectedParticipant;
    }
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

  QuotaInfo? _findQuota(String id) {
    for (final quota in widget.controller.quotas) {
      if (quota.id == id) return quota;
    }
    return null;
  }

  String _quotaLabel(String id) {
    final quota = _findQuota(id);
    if (quota == null) {
      return 'Kota ${id.length > 8 ? '${id.substring(0, 8)}…' : id}';
    }
    return '${quota.quotaNo} · ${widget.controller.participantLabel(quota.participantId)}';
  }

  void _selectQuotaDefaults(String quotaId) {
    _collQuotaId.text = quotaId;
    _defaultQuotaId.text = quotaId;
    final quota = _findQuota(quotaId);
    if (quota == null) return;
    _collParticipantId.text = quota.participantId;
    _collCurrency.text = quota.targetAmount.currency;
    _collScale.text = '${quota.targetAmount.scale}';
    _collPolicy.text = quota.policyVersion;
    _defaultCurrency.text = quota.targetAmount.currency;
    _defaultScale.text = '${quota.targetAmount.scale}';
    _defaultPolicy.text = quota.policyVersion;
    final currentCollateral = _defaultCollateralId.text.trim();
    if (currentCollateral.isNotEmpty) {
      final matches = widget.controller.collaterals.any(
        (item) => item.id == currentCollateral && item.quotaId == quotaId,
      );
      if (!matches) _defaultCollateralId.clear();
    }
  }

  Future<void> _createCollateral() async {
    final api = widget.controller.api;
    if (api == null) return;
    final scale = int.tryParse(_collScale.text.trim());
    if (scale == null || scale < 0 || scale > 9) {
      setState(
        () => _collError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Basamak 0 ile 9 arasında bir tam sayı olmalıdır.',
        ),
      );
      return;
    }
    int value;
    try {
      value = parseMajorToMinor(_collValue.text, scale);
    } on FormatException catch (error) {
      setState(
        () => _collError = _localError(
          'REQUEST_VALIDATION_FAILED',
          error.message,
        ),
      );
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
      await _loadCollateral(collateral.id);
      if (!mounted) return;
      setState(() => _collBusy = false);
      await widget.controller.refreshLists();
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
          'Bir teminat kimliği girin.',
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
        () => _valuationError = _localError(
          'REQUEST_VALIDATION_FAILED',
          error.message,
        ),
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
            'REQUEST_VALIDATION_FAILED',
            'Değerleme zamanı ISO-8601 biçiminde olmalı veya boş bırakılmalıdır.',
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
      await widget.controller.refreshLists();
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
          'REQUEST_VALIDATION_FAILED',
          'Öncelik pozitif bir tam sayı olmalıdır.',
        ),
      );
      return;
    }
    final scale = collateral.appraisedValue.scale;
    int amount;
    try {
      amount = parseMajorToMinor(_lienAmount.text, scale);
    } on FormatException catch (error) {
      setState(
        () => _lienError = _localError(
          'REQUEST_VALIDATION_FAILED',
          error.message,
        ),
      );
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
      await widget.controller.refreshLists();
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
      await widget.controller.refreshLists();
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
      await widget.controller.refreshLists();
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
          'REQUEST_VALIDATION_FAILED',
          'Basamak 0 ile 9 arasında bir tam sayı olmalıdır.',
        ),
      );
      return;
    }
    int missed;
    try {
      missed = parseMajorToMinor(_defaultMissed.text, scale);
    } on FormatException catch (error) {
      setState(
        () => _defaultError = _localError(
          'REQUEST_VALIDATION_FAILED',
          error.message,
        ),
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
      await widget.controller.refreshLists();
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _defaultBusy = false;
        _defaultError = error;
      });
    }
  }

  Future<void> _loadDefault([String? explicitId]) async {
    final api = widget.controller.api;
    if (api == null) return;
    final id = (explicitId ?? _defaultLookup.text).trim();
    _defaultLookup.text = id;
    if (id.isEmpty) {
      setState(
        () => _defaultLoadError = _localError(
          'DEFAULT_ID_REQUIRED',
          'Bir temerrüt kimliği girin.',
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
      await widget.controller.refreshLists();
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
    final controller = widget.controller;
    final selectedCollateralId =
        controller.collaterals.any((item) => item.id == _collLookup.text.trim())
        ? _collLookup.text.trim()
        : null;
    final selectedQuotaId =
        controller.quotas.any((quota) => quota.id == _collQuotaId.text.trim())
        ? _collQuotaId.text.trim()
        : null;
    return SectionCard(
      title: context.s('Teminat', 'Collateral'),
      subtitle: context.s(
        'Bir kota için teminat kaydedin, değerleme ekleyin, rehin oluşturun ve aktif rehin kalmadığında teminatı serbest bırakın.',
        'Register collateral for a plan, add a valuation, create a lien, and release the collateral when no active lien remains.',
      ),
      trailing: OutlinedButton.icon(
        onPressed: controller.listsBusy ? null : controller.refreshLists,
        icon: controller.listsBusy
            ? const InlineSpinner(size: 14)
            : const Icon(Icons.refresh_rounded, size: 16),
        label: Text(context.s('Listeyi yenile', 'Refresh list')),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (controller.collaterals.isEmpty)
            InlineBanner(
              icon: Icons.info_outline_rounded,
              message: context.s(
                'Henüz kayıtlı teminat yok. Aşağıdaki formla ilk teminatı oluşturun.',
                'No saved collateral yet. Create the first collateral with the form below.',
              ),
            )
          else
            SelectField<String>(
              label: context.s(
                'Kayıtlı teminatlar (${controller.collaterals.length})',
                'Saved collateral (${controller.collaterals.length})',
              ),
              value: selectedCollateralId,
              enabled: !_collLoadBusy,
              options: <SelectOption<String>>[
                for (final item in controller.collaterals)
                  SelectOption<String>(
                    value: item.id,
                    label:
                        '${item.collateralType} · ${controller.participantLabel(item.participantId)} · ${formatMoney(item.appraisedValue)} · ${enumLabel(item.state)}',
                  ),
              ],
              prefixIcon: const Icon(Icons.home_work_outlined, size: 18),
              onChanged: (value) {
                if (value == null) return;
                _collLookup.text = value;
                _loadCollateral(value);
              },
            ),
          const SizedBox(height: 14),
          const Divider(),
          const SizedBox(height: 14),
          if (controller.quotas.isEmpty)
            InlineBanner(
              icon: Icons.info_outline_rounded,
              message: context.s(
                'Teminat oluşturmak için önce bir kota gerekir.',
                'A plan is required before creating collateral.',
              ),
            )
          else
            SelectField<String>(
              label: 'Kota',
              value: selectedQuotaId,
              enabled: !_collBusy,
              options: <SelectOption<String>>[
                for (final quota in controller.quotas)
                  SelectOption<String>(
                    value: quota.id,
                    label:
                        '${quota.quotaNo} · ${controller.participantLabel(quota.participantId)} · ${enumLabel(quota.state)}',
                  ),
              ],
              onChanged: (value) {
                if (value == null) return;
                setState(() => _selectQuotaDefaults(value));
              },
            ),
          const SizedBox(height: 12),
          Wrap(
            spacing: 12,
            runSpacing: 12,
            children: <Widget>[
              _field(
                320,
                TextField(
                  controller: _collParticipantId,
                  enabled: !_collBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Katılımcı kimliği', 'Member id'),
                    helperText: context.s(
                      'Kota seçilince otomatik dolar',
                      'Filled automatically when a plan is selected',
                    ),
                  ),
                ),
              ),
              _field(
                320,
                TextField(
                  controller: _collParticipantId,
                  enabled: !_collBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Katılımcı kimliği', 'Member id'),
                  ),
                ),
              ),
              _field(
                160,
                TextField(
                  controller: _collType,
                  enabled: !_collBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Teminat türü', 'Collateral type'),
                    hintText: 'PROPERTY, CASH, VEHICLE...',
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
                  decoration: InputDecoration(
                    labelText: context.s('Değer', 'Value'),
                  ),
                ),
              ),
              _field(
                105,
                TextField(
                  controller: _collCurrency,
                  enabled: !_collBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Para birimi', 'Currency'),
                  ),
                ),
              ),
              _field(
                95,
                TextField(
                  controller: _collScale,
                  enabled: !_collBusy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s('Basamak', 'Decimal places'),
                  ),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _collPolicy,
                  enabled: !_collBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Politika sürümü', 'Policy version'),
                  ),
                ),
              ),
              _field(
                260,
                TextField(
                  controller: _collDescription,
                  enabled: !_collBusy,
                  decoration: InputDecoration(
                    labelText: context.s(
                      'Açıklama (isteğe bağlı)',
                      'Description (optional)',
                    ),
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
            label: Text(
              _collBusy
                  ? context.s('Oluşturuluyor', 'Creating')
                  : context.s('Teminat oluştur', 'Create collateral'),
            ),
          ),
          if (_collError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _collError!),
          ],
          const SizedBox(height: 18),
          const Divider(),
          const SizedBox(height: 14),
          Theme(
            data: Theme.of(context).copyWith(dividerColor: Colors.transparent),
            child: ExpansionTile(
              tilePadding: EdgeInsets.zero,
              childrenPadding: const EdgeInsets.only(top: 8),
              title: Text(
                context.s(
                  'Gelişmiş: teminat kimliği ile yükle',
                  'Advanced: load by collateral id',
                ),
                style: TextStyle(fontSize: 13, fontWeight: FontWeight.w600),
              ),
              children: <Widget>[
                Row(
                  crossAxisAlignment: CrossAxisAlignment.end,
                  children: <Widget>[
                    Expanded(
                      child: TextField(
                        controller: _collLookup,
                        enabled: !_collLoadBusy,
                        decoration: InputDecoration(
                          labelText: context.s(
                            context.s(
                              'Teminat kimliği (UUID)',
                              'Collateral id (UUID)',
                            ),
                            'Collateral id (UUID)',
                          ),
                          prefixIcon: Icon(Icons.fingerprint_rounded, size: 18),
                        ),
                        onSubmitted: (_) => _loadCollateral(),
                      ),
                    ),
                    const SizedBox(width: 10),
                    OutlinedButton.icon(
                      onPressed: _collLoadBusy ? null : () => _loadCollateral(),
                      icon: const Icon(Icons.search_rounded, size: 17),
                      label: Text(
                        context.s('Teminatı yükle', 'Load collateral'),
                      ),
                    ),
                  ],
                ),
              ],
            ),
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
            EmptyState(
              icon: Icons.home_work_outlined,
              title: context.s(
                'Henüz teminat yüklenmedi',
                'No collateral loaded yet',
              ),
              message: context.s(
                'Yeni bir teminat oluşturun veya bu oturumdaki teminatlardan birini seçin.',
                'Create new collateral or pick one from this session.',
              ),
            )
          else ...<Widget>[
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    '${collateral.collateralType} · ${widget.controller.participantLabel(collateral.participantId)}',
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
                  context.s('Değer', 'Value'),
                  formatMoney(collateral.appraisedValue),
                ),
                InfoEntry(
                  context.s('Katılımcı', 'Member'),
                  widget.controller.participantLabel(collateral.participantId),
                ),
                InfoEntry(
                  context.s('Açıklama', 'Description'),
                  collateral.description.isEmpty ? '—' : collateral.description,
                ),
                InfoEntry(
                  context.s('Son güncelleme', 'Last updated'),
                  formatTimestamp(collateral.updatedAt),
                ),
              ],
            ),
            const SizedBox(height: 12),
            OutlinedButton.icon(
              onPressed: _releaseBusy ? null : _releaseCollateral,
              icon: _releaseBusy
                  ? const InlineSpinner(size: 16)
                  : const Icon(Icons.lock_open_rounded, size: 17),
              label: Text(
                context.s('Teminatı serbest bırak', 'Release collateral'),
              ),
            ),
            if (_collateralActionError != null) ...<Widget>[
              const SizedBox(height: 12),
              ApiErrorPanel(error: _collateralActionError!),
            ],
            const SizedBox(height: 16),
            const Divider(),
            const SizedBox(height: 14),
            Text(
              context.s(
                'Değerlemeler (${_valuations.length})',
                'Valuations (${_valuations.length})',
              ),
              style: Theme.of(context).textTheme.titleMedium,
            ),
            const SizedBox(height: 8),
            if (_valuations.isEmpty)
              Text(
                context.s(
                  'Henüz değerleme kaydı yok.',
                  'No valuation records yet.',
                ),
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
                  columns: <DataColumn>[
                    DataColumn(
                      label: Text(
                        context.s('Değerleme zamanı', 'Valuation time'),
                      ),
                    ),
                    DataColumn(label: Text(context.s('Değer', 'Value'))),
                    DataColumn(label: Text(context.s('Kaynak', 'Source'))),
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
                    decoration: InputDecoration(
                      labelText: context.s('Yeni değer', 'New value'),
                    ),
                  ),
                ),
                _field(
                  220,
                  TextField(
                    controller: _valuationSource,
                    enabled: !_valuationBusy,
                    decoration: InputDecoration(
                      labelText: context.s(
                        'Değerleme kaynağı',
                        'Valuation source',
                      ),
                    ),
                  ),
                ),
                _field(
                  250,
                  TextField(
                    controller: _valuationAt,
                    enabled: !_valuationBusy,
                    decoration: InputDecoration(
                      labelText: context.s(
                        'Değerleme zamanı (isteğe bağlı)',
                        'Valuation time (optional)',
                      ),
                      hintText: context.s(
                        'Boşsa şu an kullanılır',
                        'If empty, the current time is used',
                      ),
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
              label: Text(context.s('Değerleme kaydet', 'Record valuation')),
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
      title: context.s('Rehinler', 'Liens'),
      subtitle: context.s(
        'Aktif rehinler teminat korumasına sayılır. Aynı teminatta öncelik numarası benzersiz olmalı ve toplam aktif rehin teminat değerini aşmamalıdır.',
        'Active liens count toward collateral coverage. Priority is unique per collateral and total active liens must not exceed the collateral value.',
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (_liens.isEmpty)
            Text(
              context.s(
                'Bu teminat üzerinde rehin yok.',
                'No liens on this collateral.',
              ),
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
                columns: <DataColumn>[
                  DataColumn(label: Text(context.s('Öncelik', 'Priority'))),
                  DataColumn(
                    label: Text(context.s('Havuz kimliği', 'Pool id')),
                  ),
                  DataColumn(label: Text(context.s('Tutar', 'Amount'))),
                  DataColumn(label: Text(context.s('Durum', 'Status'))),
                  DataColumn(label: Text(context.s('Oluşturma', 'Created at'))),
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
                                      : Text(
                                          context.s('Serbest bırak', 'Release'),
                                        ),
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
                widget.controller.pools.isEmpty
                    ? TextField(
                        controller: _lienPoolId,
                        enabled: !_lienBusy,
                        decoration: InputDecoration(
                          labelText: context.s('Havuz kimliği', 'Pool id'),
                        ),
                      )
                    : SelectField<String>(
                        label: 'Havuz',
                        value:
                            widget.controller.pools.any(
                              (pool) => pool.id == _lienPoolId.text.trim(),
                            )
                            ? _lienPoolId.text.trim()
                            : null,
                        enabled: !_lienBusy,
                        options: <SelectOption<String>>[
                          for (final pool in widget.controller.pools)
                            SelectOption<String>(
                              value: pool.id,
                              label:
                                  '${pool.code} · ${pool.name} · ${enumLabel(pool.status)}',
                            ),
                        ],
                        onChanged: (value) {
                          if (value == null) return;
                          setState(() => _lienPoolId.text = value);
                        },
                      ),
              ),
              _field(
                120,
                TextField(
                  controller: _lienPriority,
                  enabled: !_lienBusy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s('Öncelik', 'Priority'),
                  ),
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
                    labelText: context.s('Rehin tutarı', 'Lien amount'),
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
            label: Text(context.s('Rehin oluştur', 'Create lien')),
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
    final controller = widget.controller;
    final selectedDefaultId =
        controller.defaults.any((item) => item.id == _defaultLookup.text.trim())
        ? _defaultLookup.text.trim()
        : null;
    final selectedDefaultQuotaId =
        controller.quotas.any(
          (quota) => quota.id == _defaultQuotaId.text.trim(),
        )
        ? _defaultQuotaId.text.trim()
        : null;
    final collateralOptions = <SelectOption<String>>[
      SelectOption<String>(
        value: '',
        label: context.s(
          'Teminat bağlama (isteğe bağlı)',
          'Link collateral (optional)',
        ),
      ),
      for (final item in controller.collaterals)
        if (selectedDefaultQuotaId == null ||
            item.quotaId == selectedDefaultQuotaId)
          SelectOption<String>(
            value: item.id,
            label:
                '${item.collateralType} · ${formatMoney(item.appraisedValue)} · ${enumLabel(item.state)}',
          ),
    ];
    final selectedDefaultCollateralId =
        collateralOptions.any(
          (option) => option.value == _defaultCollateralId.text.trim(),
        )
        ? _defaultCollateralId.text.trim()
        : '';
    return SectionCard(
      title: context.s('Temerrüt ve takip', 'Defaults and follow-up'),
      subtitle: context.s(
        'Bir kota için tek bir açık temerrüt başlatın; ardından temerrüt ve teminat durumunu ilerleten denetimli adımları kaydedin.',
        'Open a single default per plan, then record audited steps that advance default and collateral status.',
      ),
      trailing: OutlinedButton.icon(
        onPressed: controller.listsBusy ? null : controller.refreshLists,
        icon: controller.listsBusy
            ? const InlineSpinner(size: 14)
            : const Icon(Icons.refresh_rounded, size: 16),
        label: Text(context.s('Listeyi yenile', 'Refresh list')),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (controller.defaults.isEmpty)
            InlineBanner(
              icon: Icons.info_outline_rounded,
              message: context.s(
                'Henüz kayıtlı temerrüt yok. Aşağıdaki formla ilk temerrüdü başlatın.',
                'No saved defaults yet. Open the first default with the form below.',
              ),
            )
          else
            SelectField<String>(
              label: context.s(
                'Kayıtlı temerrütler (${controller.defaults.length})',
                'Saved defaults (${controller.defaults.length})',
              ),
              value: selectedDefaultId,
              enabled: !_defaultLoadBusy,
              options: <SelectOption<String>>[
                for (final item in controller.defaults)
                  SelectOption<String>(
                    value: item.id,
                    label:
                        '${enumLabel(item.state)} · ${_quotaLabel(item.quotaId)} · ${formatMoney(item.missedAmount)}',
                  ),
              ],
              prefixIcon: const Icon(Icons.report_outlined, size: 18),
              onChanged: (value) {
                if (value == null) return;
                _defaultLookup.text = value;
                _loadDefault(value);
              },
            ),
          const SizedBox(height: 14),
          const Divider(),
          const SizedBox(height: 14),
          if (controller.quotas.isEmpty)
            InlineBanner(
              icon: Icons.info_outline_rounded,
              message: context.s(
                'Temerrüt başlatmak için önce bir kota gerekir.',
                'A plan is required before opening a default.',
              ),
            )
          else
            SelectField<String>(
              label: 'Kota',
              value: selectedDefaultQuotaId,
              enabled: !_defaultBusy,
              options: <SelectOption<String>>[
                for (final quota in controller.quotas)
                  SelectOption<String>(
                    value: quota.id,
                    label:
                        '${quota.quotaNo} · ${controller.participantLabel(quota.participantId)} · ${enumLabel(quota.state)}',
                  ),
              ],
              onChanged: (value) {
                if (value == null) return;
                setState(() => _selectQuotaDefaults(value));
              },
            ),
          const SizedBox(height: 12),
          Wrap(
            spacing: 12,
            runSpacing: 12,
            children: <Widget>[
              _field(
                320,
                SelectField<String>(
                  label: context.s(
                    'Teminat (isteğe bağlı)',
                    'Collateral (optional)',
                  ),
                  value: selectedDefaultCollateralId,
                  enabled: !_defaultBusy,
                  options: collateralOptions,
                  onChanged: (value) {
                    setState(() => _defaultCollateralId.text = value ?? '');
                  },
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
                  decoration: InputDecoration(
                    labelText: context.s('Geciken tutar', 'Overdue amount'),
                  ),
                ),
              ),
              _field(
                105,
                TextField(
                  controller: _defaultCurrency,
                  enabled: !_defaultBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Para birimi', 'Currency'),
                  ),
                ),
              ),
              _field(
                95,
                TextField(
                  controller: _defaultScale,
                  enabled: !_defaultBusy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s('Basamak', 'Decimal places'),
                  ),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _defaultPolicy,
                  enabled: !_defaultBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Politika sürümü', 'Policy version'),
                  ),
                ),
              ),
              _field(
                230,
                DropdownButtonFormField<String>(
                  isExpanded: true,
                  initialValue: _defaultReason,
                  decoration: InputDecoration(
                    labelText: context.s('Karar kodu', 'Reason code'),
                  ),
                  items: <DropdownMenuItem<String>>[
                    DropdownMenuItem(
                      value: 'REASON_CODE_COLLATERAL_DEFAULT',
                      child: Text(
                        context.s('Teminat temerrüdü', 'Collateral default'),
                      ),
                    ),
                    DropdownMenuItem(
                      value: 'REASON_CODE_DEFAULT_ESCALATION',
                      child: Text(
                        context.s('Temerrüt takibi', 'Default follow-up'),
                      ),
                    ),
                    DropdownMenuItem(
                      value: 'REASON_CODE_ENFORCEMENT',
                      child: Text(context.s('Takip / haciz', 'Enforcement')),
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
            label: Text(
              _defaultBusy
                  ? context.s('Açılıyor', 'Opening')
                  : context.s('Temerrüt başlat', 'Open default'),
            ),
          ),
          if (_defaultError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _defaultError!),
          ],
          const SizedBox(height: 18),
          const Divider(),
          const SizedBox(height: 14),
          Theme(
            data: Theme.of(context).copyWith(dividerColor: Colors.transparent),
            child: ExpansionTile(
              tilePadding: EdgeInsets.zero,
              childrenPadding: const EdgeInsets.only(top: 8),
              title: Text(
                context.s(
                  'Gelişmiş: temerrüt kimliği ile yükle',
                  'Advanced: load by default id',
                ),
                style: TextStyle(fontSize: 13, fontWeight: FontWeight.w600),
              ),
              children: <Widget>[
                Row(
                  crossAxisAlignment: CrossAxisAlignment.end,
                  children: <Widget>[
                    Expanded(
                      child: TextField(
                        controller: _defaultLookup,
                        enabled: !_defaultLoadBusy,
                        decoration: InputDecoration(
                          labelText: context.s(
                            context.s(
                              'Temerrüt kimliği (UUID)',
                              'Default id (UUID)',
                            ),
                            'Default id (UUID)',
                          ),
                          prefixIcon: Icon(Icons.fingerprint_rounded, size: 18),
                        ),
                        onSubmitted: (_) => _loadDefault(),
                      ),
                    ),
                    const SizedBox(width: 10),
                    OutlinedButton.icon(
                      onPressed: _defaultLoadBusy ? null : _loadDefault,
                      icon: const Icon(Icons.search_rounded, size: 17),
                      label: Text(context.s('Temerrüdü yükle', 'Load default')),
                    ),
                  ],
                ),
              ],
            ),
          ),
          if (_defaultLoadError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _defaultLoadError!),
          ],
          const SizedBox(height: 14),
          if (record == null)
            EmptyState(
              icon: Icons.report_outlined,
              title: context.s(
                'Henüz temerrüt yüklenmedi',
                'No default loaded yet',
              ),
              message: context.s(
                'Bir kota için temerrüt başlatın veya bu oturumdaki kayıtlardan birini seçin.',
                'Open a default for a plan or pick one from this session.',
              ),
            )
          else ...<Widget>[
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    context.s('Temerrüt kaydı', 'Default record'),
                    style: Theme.of(context).textTheme.titleMedium,
                    overflow: TextOverflow.ellipsis,
                  ),
                ),
                StatusChip(label: record.state),
              ],
            ),
            const SizedBox(height: 12),
            InfoGrid(
              entries: <InfoEntry>[
                InfoEntry(
                  context.s('Geciken tutar', 'Overdue amount'),
                  formatMoney(record.missedAmount),
                ),
                InfoEntry(
                  context.s('Açılış', 'Opened at'),
                  formatTimestamp(record.openedAt),
                ),
                InfoEntry(
                  context.s('Çözüm', 'Resolved at'),
                  formatTimestamp(record.resolvedAt),
                ),
              ],
            ),
            const SizedBox(height: 16),
            Text(
              context.s(
                'İşlem geçmişi (${record.actions.length})',
                'Action history (${record.actions.length})',
              ),
              style: Theme.of(context).textTheme.titleMedium,
            ),
            const SizedBox(height: 8),
            if (record.actions.isEmpty)
              Text(
                context.s(
                  'Henüz kaydedilmiş adım yok.',
                  'No recorded steps yet.',
                ),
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
                    DataColumn(label: Text(context.s('Adım', 'Step'))),
                    DataColumn(label: Text(context.s('Durum', 'Status'))),
                    DataColumn(label: Text(context.s('İşlemi yapan', 'Actor'))),
                    DataColumn(label: Text(context.s('Zaman', 'Time'))),
                    DataColumn(label: Text(context.s('Karar', 'Decision'))),
                    DataColumn(label: Text(context.s('Not', 'Note'))),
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
                    decoration: InputDecoration(
                      labelText: context.s('Adım türü', 'Step type'),
                    ),
                    items: <DropdownMenuItem<String>>[
                      DropdownMenuItem(
                        value: 'DEFAULT_ACTION_TYPE_NOTICE',
                        child: Text(context.s('İhtar', 'Notice')),
                      ),
                      DropdownMenuItem(
                        value: 'DEFAULT_ACTION_TYPE_RESTRUCTURE',
                        child: Text(
                          context.s('Yeniden yapılandır', 'Restructure'),
                        ),
                      ),
                      DropdownMenuItem(
                        value: 'DEFAULT_ACTION_TYPE_REVALUATION',
                        child: Text(context.s('Yeniden değerle', 'Revalue')),
                      ),
                      DropdownMenuItem(
                        value: 'DEFAULT_ACTION_TYPE_LIEN_HARDENING',
                        child: Text(
                          context.s('Teminatı güçlendir', 'Harden lien'),
                        ),
                      ),
                      DropdownMenuItem(
                        value: 'DEFAULT_ACTION_TYPE_ENFORCEMENT',
                        child: Text(
                          context.s('Takip başlat', 'Start enforcement'),
                        ),
                      ),
                      DropdownMenuItem(
                        value: 'DEFAULT_ACTION_TYPE_LIQUIDATION',
                        child: Text(context.s('Tasfiye et', 'Liquidate')),
                      ),
                      DropdownMenuItem(
                        value: 'DEFAULT_ACTION_TYPE_RESOLUTION',
                        child: Text(context.s('Çözüme kavuştur', 'Resolve')),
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
                    decoration: InputDecoration(
                      labelText: context.s('İşlemi yapan', 'Actor'),
                    ),
                  ),
                ),
                _field(
                  150,
                  TextField(
                    controller: _actionPolicy,
                    enabled: !_actionBusy,
                    decoration: InputDecoration(
                      labelText: context.s('Politika sürümü', 'Policy version'),
                    ),
                  ),
                ),
                _field(
                  280,
                  TextField(
                    controller: _actionNote,
                    enabled: !_actionBusy,
                    decoration: InputDecoration(
                      labelText: context.s(
                        'Not (isteğe bağlı)',
                        'Note (optional)',
                      ),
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
              label: Text(
                _actionBusy
                    ? context.s('Kaydediliyor', 'Saving')
                    : context.s('Adımı kaydet', 'Save step'),
              ),
            ),
            if (_actionError != null) ...<Widget>[
              const SizedBox(height: 12),
              ApiErrorPanel(error: _actionError!),
            ],
            const SizedBox(height: 8),
            Text(
              context.s(
                'İhtar, yeniden yapılandırma, takip, tasfiye ve çözüm adımları temerrüt ve bağlı teminatın durumunu değiştirir. Yeniden değerleme ve teminat güçlendirme mevcut durumu korur.',
                'Notice, restructure, enforcement, liquidation, and resolution steps change default and collateral state. Revaluation and lien hardening keep the current state.',
              ),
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
