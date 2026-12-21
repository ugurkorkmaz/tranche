import 'package:material_ui/material_ui.dart';

import '../../core/api_exception.dart';
import '../../core/formatting.dart';
import '../../core/ids.dart';
import '../../core/models.dart';
import '../../core/l10n.dart';
import '../../core/money.dart';
import '../../state/app_controller.dart';
import '../../theme/app_theme.dart';
import '../../widgets/ui.dart';

class OperatorPoolsTab extends StatefulWidget {
  const OperatorPoolsTab({
    super.key,
    required this.controller,
    this.prefillCampaign,
  });

  final AppController controller;
  final CampaignInfo? prefillCampaign;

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
  final _participantName = TextEditingController(text: 'Yeni Katılımcı');
  final _quotaCurrency = TextEditingController(text: 'TRY');
  final _quotaScale = TextEditingController(text: '2');
  final _quotaTarget = TextEditingController(text: '12000.00');
  final _quotaInstallment = TextEditingController(text: '1000.00');
  final _quotaCount = TextEditingController(text: '12');
  final _quotaTargetPeriod = TextEditingController(text: '3');
  final _quotaFeeFixed = TextEditingController(text: '0.00');
  final _quotaFeeBps = TextEditingController(text: '2');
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

  String? _allocQuotaId;
  final _allocPeriod = TextEditingController(text: '2');
  final _allocAmount = TextEditingController(text: '12000.00');
  final _allocPolicy = TextEditingController(text: 'v1');
  final _allocDrawEntry = TextEditingController();
  String _allocReason = 'REASON_CODE_LOTTERY_DRAW';
  bool _allocBusy = false;
  Object? _allocError;
  PoolAllocationInfo? _createdAllocation;

  final _revEffective = TextEditingController(text: '1');
  final _revTarget = TextEditingController();
  final _revInstallment = TextEditingController();
  final _revTermMonths = TextEditingController(text: '12');
  final _revPolicy = TextEditingController(text: 'v1');
  bool _revBusy = false;
  Object? _revError;
  QuotaRevisionResult? _revisionResult;

  final _transferName = TextEditingController(text: 'Yeni Katılımcı');
  final _transferToId = TextEditingController();
  final _transferFee = TextEditingController(text: '0.00');
  final _transferPolicy = TextEditingController(text: 'v1');
  String _transferFeePayer = 'TRANSFER_FEE_PAYER_NONE';
  bool _transferBusy = false;
  Object? _transferError;
  QuotaTransferResult? _transferResult;

  @override
  void initState() {
    super.initState();
    final selectedPool = widget.controller.selectedPoolId ?? '';
    final selectedQuota = widget.controller.selectedQuotaId ?? '';
    _poolLookup = TextEditingController(text: selectedPool);
    _quotaPoolId = TextEditingController(text: selectedPool);
    _quotaLookup = TextEditingController(text: selectedQuota);
    _drawPoolId = TextEditingController(text: selectedPool);
    final campaign = widget.prefillCampaign;
    if (campaign != null) {
      _quotaCurrency.text = campaign.currency;
      _quotaScale.text = '${campaign.scale}';
      _quotaTarget.text = majorInputFromMoney(campaign.targetAmount);
      _quotaInstallment.text = majorInputFromMoney(campaign.installmentAmount);
      _quotaCount.text = '${campaign.termMonths}';
      _quotaTargetPeriod.text = '${campaign.targetPeriod}';
      _quotaStrategy = campaign.deliveryStrategy.isEmpty
          ? 'DELIVERY_STRATEGY_UNSPECIFIED'
          : campaign.deliveryStrategy;
      _quotaFeeFixed.text = majorInputFromMoney(campaign.participationFeeFixed);
      _quotaFeeBps.text = _bpsPercentInput(campaign.participationFeeBps);
      _quotaPolicy.text = campaign.policyVersion;
    }
    if (selectedPool.isNotEmpty) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) _loadPool(selectedPool);
      });
    }
    if (selectedQuota.isNotEmpty) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) _loadQuota(selectedQuota);
      });
    }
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
      _participantName,
      _quotaCurrency,
      _quotaScale,
      _quotaTarget,
      _quotaInstallment,
      _quotaCount,
      _quotaTargetPeriod,
      _quotaFeeFixed,
      _quotaFeeBps,
      _quotaPolicy,
      _quotaBranch,
      _quotaLookup,
      _drawPoolId,
      _drawPeriod,
      _drawNo,
      _drawSeed,
      _drawAlgorithm,
      _drawPolicy,
      _allocPeriod,
      _allocAmount,
      _allocPolicy,
      _allocDrawEntry,
      _revEffective,
      _revTarget,
      _revInstallment,
      _revTermMonths,
      _revPolicy,
      _transferName,
      _transferToId,
      _transferFee,
      _transferPolicy,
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

  QuotaInfo? _findQuota(String id) {
    for (final quota in widget.controller.quotas) {
      if (quota.id == id) return quota;
    }
    return null;
  }

  String _quotaLabel(String id) {
    final quota = _findQuota(id);
    if (quota == null) return shortId(id);
    return '${quota.quotaNo} · ${widget.controller.participantLabel(quota.participantId)}';
  }

  void _applyPool(PoolInfo pool) {
    _pool = pool;
    _poolLookup.text = pool.id;
    _quotaPoolId.text = pool.id;
    _drawPoolId.text = pool.id;
    _quotaCurrency.text = pool.currency;
    _quotaScale.text = '${pool.scale}';
    _quotaPolicy.text = pool.policyVersion;
    _drawPolicy.text = pool.policyVersion;
    widget.controller.selectPool(pool.id);
  }

  void _applyQuota(QuotaInfo quota) {
    _quota = quota;
    _quotaLookup.text = quota.id;
    _drawPoolId.text = quota.poolId;
    widget.controller.quotaParticipantIds[quota.id] = quota.participantId;
    widget.controller.selectQuota(quota.id);
    _revEffective.text = '1';
    _revTarget.text = majorInputFromMoney(quota.targetAmount);
    _revInstallment.text = majorInputFromMoney(quota.installmentAmount);
    _revTermMonths.text = '${quota.installmentCount}';
    _revPolicy.text = quota.policyVersion;
    _transferPolicy.text = quota.policyVersion;
    _transferFee.text = majorInputFromMoney(
      Money(
        currency: quota.targetAmount.currency,
        amount: 0,
        scale: quota.targetAmount.scale,
      ),
    );
    if (_allocQuotaId == null || _allocQuotaId!.trim().isEmpty) {
      _applyAllocQuota(quota.id);
    }
  }

  void _applyAllocQuota(String? quotaId) {
    _allocQuotaId = quotaId;
    if (quotaId == null || quotaId.trim().isEmpty) return;
    final quota = _findQuota(quotaId);
    if (quota == null) return;
    _allocAmount.text = majorInputFromMoney(quota.targetAmount);
    _allocPolicy.text = quota.policyVersion;
    _allocReason = switch (quota.deliveryStrategy) {
      'DELIVERY_STRATEGY_SEQUENTIAL' => 'REASON_CODE_SEQUENTIAL_DELIVERY',
      'DELIVERY_STRATEGY_SPLIT' => 'REASON_CODE_SPLIT_DELIVERY',
      'DELIVERY_STRATEGY_ACCELERATED' => 'REASON_CODE_ACCELERATED_DELIVERY',
      _ => 'REASON_CODE_LOTTERY_DRAW',
    };
  }

  Future<void> _createPool() async {
    final api = widget.controller.api;
    if (api == null) return;
    final scale = int.tryParse(_poolScale.text.trim());
    if (scale == null || scale < 0 || scale > 9) {
      setState(
        () => _poolFormError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Basamak 0 ile 9 arasında bir tam sayı olmalıdır.',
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
      await widget.controller.refreshLists();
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
          'REQUEST_VALIDATION_FAILED',
          'Bir havuz seçin veya havuz kimliği girin.',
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
      await widget.controller.refreshLists();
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
    if (_quotaPoolId.text.trim().isEmpty) {
      setState(
        () => _quotaError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Bir havuz seçin.',
        ),
      );
      return;
    }
    final scale = int.tryParse(_quotaScale.text.trim());
    final count = int.tryParse(_quotaCount.text.trim());
    final targetPeriod = int.tryParse(_quotaTargetPeriod.text.trim());
    if (scale == null || scale < 0 || scale > 9) {
      setState(
        () => _quotaError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Basamak 0 ile 9 arasında bir tam sayı olmalıdır.',
        ),
      );
      return;
    }
    int target;
    int installment;
    int feeFixed;
    int feeBps;
    try {
      target = parseMajorToMinor(_quotaTarget.text, scale);
      installment = parseMajorToMinor(_quotaInstallment.text, scale);
      feeFixed = _quotaFeeFixed.text.trim().isEmpty
          ? 0
          : parseMajorToMinor(_quotaFeeFixed.text, scale);
      feeBps = parsePercentToBps(
        _quotaFeeBps.text.trim().isEmpty ? '0' : _quotaFeeBps.text,
      );
      calculateParticipationFee(
        targetAmount: target,
        fixedAmount: feeFixed,
        bps: feeBps,
      );
    } on FormatException catch (error) {
      setState(
        () => _quotaError = _localError(
          'REQUEST_VALIDATION_FAILED',
          error.message,
        ),
      );
      return;
    }
    if (count == null ||
        count <= 0 ||
        targetPeriod == null ||
        targetPeriod <= 0) {
      setState(
        () => _quotaError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Taksit sayısı ve hedef dönem pozitif tam sayı olmalıdır.',
        ),
      );
      return;
    }
    final currency = _quotaCurrency.text.trim().toUpperCase();
    final participantId = newUuidV4();
    final participantName = _participantName.text.trim().isEmpty
        ? 'Katılımcı'
        : _participantName.text.trim();
    setState(() {
      _quotaBusy = true;
      _quotaError = null;
      _transitionError = null;
      _revisionResult = null;
      _transferResult = null;
    });
    try {
      final quota = await api.createQuota(
        poolId: _quotaPoolId.text.trim(),
        quotaNo: _quotaNo.text.trim(),
        participantId: participantId,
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
        participationFeeFixed: Money(
          currency: currency,
          amount: feeFixed,
          scale: scale,
        ),
        participationFeeBps: feeBps,
      );
      if (!mounted) return;
      widget.controller.rememberParticipant(participantId, participantName);
      setState(() {
        _quotaBusy = false;
        _applyQuota(quota);
      });
      await widget.controller.refreshLists();
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _quotaBusy = false;
        _quotaError = error;
      });
    }
  }

  Future<void> _loadQuota([String? explicitId]) async {
    final api = widget.controller.api;
    if (api == null) return;
    final id = (explicitId ?? _quotaLookup.text).trim();
    _quotaLookup.text = id;
    if (id.isEmpty) {
      setState(
        () => _transitionError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Bir kota seçin veya kota kimliği girin.',
        ),
      );
      return;
    }
    setState(() {
      _quotaBusy = true;
      _transitionError = null;
      _revisionResult = null;
      _transferResult = null;
    });
    try {
      final quota = await api.getQuota(id);
      if (!mounted) return;
      setState(() {
        _quotaBusy = false;
        _applyQuota(quota);
      });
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
        _applyQuota(updated);
      });
      await widget.controller.refreshLists();
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _transitionBusy = false;
        _transitionError = error;
      });
    }
  }

  Future<void> _createAllocation() async {
    final api = widget.controller.api;
    final quotaId = _allocQuotaId;
    if (api == null) return;
    if (quotaId == null || quotaId.trim().isEmpty) {
      setState(
        () => _allocError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Bir kota seçin.',
        ),
      );
      return;
    }
    final quota = _findQuota(quotaId);
    if (quota == null) {
      setState(
        () => _allocError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Seçili kota listede bulunamadı. Listeyi yenileyin.',
        ),
      );
      return;
    }
    final period = int.tryParse(_allocPeriod.text.trim());
    if (period == null || period <= 0) {
      setState(
        () => _allocError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Dönem pozitif bir tam sayı olmalıdır.',
        ),
      );
      return;
    }
    final scale = quota.targetAmount.scale;
    int amount;
    try {
      amount = parseMajorToMinor(_allocAmount.text, scale);
    } on FormatException catch (error) {
      setState(
        () => _allocError = _localError(
          'REQUEST_VALIDATION_FAILED',
          error.message,
        ),
      );
      return;
    }
    final policyVersion = _allocPolicy.text.trim();
    if (policyVersion.isEmpty) {
      setState(
        () => _allocError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Politika sürümü gerekli.',
        ),
      );
      return;
    }
    final money = Money(
      currency: quota.targetAmount.currency,
      amount: amount,
      scale: scale,
    );
    setState(() {
      _allocBusy = true;
      _allocError = null;
    });
    try {
      final allocation = await api.createAllocation(
        quotaId: quota.id,
        period: period,
        amount: money,
        holdAmount: money,
        policyVersion: policyVersion,
        reasonCode: _allocReason,
        drawEntryId: _allocDrawEntry.text.trim(),
      );
      if (!mounted) return;
      setState(() {
        _allocBusy = false;
        _createdAllocation = allocation;
      });
      await widget.controller.refreshLists();
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _allocBusy = false;
        _allocError = error;
      });
    }
  }

  Future<void> _reviseQuota() async {
    final api = widget.controller.api;
    final quota = _quota;
    if (api == null || quota == null) return;
    final effectivePeriod = int.tryParse(_revEffective.text.trim());
    final termMonths = int.tryParse(_revTermMonths.text.trim());
    if (effectivePeriod == null ||
        effectivePeriod <= 0 ||
        termMonths == null ||
        termMonths <= 0) {
      setState(
        () => _revError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Başlangıç dönemi ve yeni vade pozitif tam sayı olmalıdır.',
        ),
      );
      return;
    }
    final scale = quota.targetAmount.scale;
    int target;
    int installment;
    try {
      target = parseMajorToMinor(_revTarget.text, scale);
      installment = parseMajorToMinor(_revInstallment.text, scale);
    } on FormatException catch (error) {
      setState(
        () =>
            _revError = _localError('REQUEST_VALIDATION_FAILED', error.message),
      );
      return;
    }
    final policyVersion = _revPolicy.text.trim();
    if (policyVersion.isEmpty) {
      setState(
        () => _revError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Politika sürümü gerekli.',
        ),
      );
      return;
    }
    setState(() {
      _revBusy = true;
      _revError = null;
    });
    try {
      final result = await api.reviseQuota(
        quotaId: quota.id,
        effectivePeriod: effectivePeriod,
        newTargetAmount: Money(
          currency: quota.targetAmount.currency,
          amount: target,
          scale: scale,
        ),
        newInstallmentAmount: Money(
          currency: quota.targetAmount.currency,
          amount: installment,
          scale: scale,
        ),
        newTermMonths: termMonths,
        policyVersion: policyVersion,
      );
      if (!mounted) return;
      setState(() {
        _revBusy = false;
        _revisionResult = result;
        _applyQuota(result.quota);
      });
      await widget.controller.refreshLists();
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _revBusy = false;
        _revError = error;
      });
    }
  }

  Future<void> _transferQuota() async {
    final api = widget.controller.api;
    final quota = _quota;
    if (api == null || quota == null) return;
    final advancedId = _transferToId.text.trim();
    final name = _transferName.text.trim();
    final generated = advancedId.isEmpty;
    final toParticipantId = generated ? newUuidV4() : advancedId;
    final scale = quota.targetAmount.scale;
    int fee;
    try {
      fee = parseMajorToMinor(_transferFee.text, scale);
    } on FormatException catch (error) {
      setState(
        () => _transferError = _localError(
          'REQUEST_VALIDATION_FAILED',
          error.message,
        ),
      );
      return;
    }
    if (_transferFeePayer == 'TRANSFER_FEE_PAYER_NONE' && fee != 0) {
      setState(
        () => _transferError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Ücret ödeyicisi “Ücret yok” iken devir ücreti 0 olmalıdır.',
        ),
      );
      return;
    }
    if (_transferFeePayer != 'TRANSFER_FEE_PAYER_NONE' && fee <= 0) {
      setState(
        () => _transferError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Seçilen ücret ödeyicisi için pozitif bir devir ücreti girin.',
        ),
      );
      return;
    }
    final policyVersion = _transferPolicy.text.trim();
    if (policyVersion.isEmpty) {
      setState(
        () => _transferError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Politika sürümü gerekli.',
        ),
      );
      return;
    }
    setState(() {
      _transferBusy = true;
      _transferError = null;
    });
    try {
      final result = await api.transferQuota(
        quotaId: quota.id,
        toParticipantId: toParticipantId,
        transferFee: Money(
          currency: quota.targetAmount.currency,
          amount: fee,
          scale: scale,
        ),
        feePayer: _transferFeePayer,
        policyVersion: policyVersion,
      );
      if (!mounted) return;
      if (generated) {
        widget.controller.rememberParticipant(
          toParticipantId,
          name.isEmpty ? 'Yeni Katılımcı' : name,
        );
      }
      setState(() {
        _transferBusy = false;
        _transferResult = result;
        _applyQuota(result.quota);
        _transferToId.clear();
      });
      await widget.controller.refreshLists();
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _transferBusy = false;
        _transferError = error;
      });
    }
  }

  Future<void> _runDraw() async {
    final api = widget.controller.api;
    if (api == null) return;
    final poolId = _drawPoolId.text.trim();
    if (poolId.isEmpty) {
      setState(
        () => _drawError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Bir havuz seçin.',
        ),
      );
      return;
    }
    final period = int.tryParse(_drawPeriod.text.trim());
    final drawNo = int.tryParse(_drawNo.text.trim());
    if (period == null || period <= 0 || drawNo == null || drawNo <= 0) {
      setState(
        () => _drawError = _localError(
          'REQUEST_VALIDATION_FAILED',
          'Dönem ve kura numarası pozitif tam sayı olmalıdır.',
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
        poolId: poolId,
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
    final controller = widget.controller;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        _buildPoolCard(),
        const SizedBox(height: 16),
        _buildQuotaCard(),
        if (_quota != null) ...<Widget>[
          const SizedBox(height: 16),
          _buildRevisionCard(),
          const SizedBox(height: 16),
          _buildTransferCard(),
        ],
        const SizedBox(height: 16),
        _buildAllocationCard(),
        const SizedBox(height: 16),
        _buildDrawCard(),
        if (controller.listsError != null) ...<Widget>[
          const SizedBox(height: 12),
          InlineBanner(
            tone: BannerTone.warning,
            message: context.s(
              'Kayıtlı listeler yenilenemedi. Bağlantıyı kontrol edip “Listeyi yenile” düğmesini kullanın.',
              'Saved lists could not be refreshed. Check the connection and use “Refresh list”.',
            ),
          ),
        ],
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

  Widget _buildPoolCard() {
    final controller = widget.controller;
    final selectedPoolId =
        controller.pools.any((pool) => pool.id == _poolLookup.text.trim())
        ? _poolLookup.text.trim()
        : null;
    return SectionCard(
      title: context.s('Havuzlar', 'Pools'),
      subtitle: context.s(
        'Havuz oluşturun, aktive edin veya kapatın; kayıtlı havuzlardan seçin.',
        'Create, activate, or close pools and pick from saved pools.',
      ),
      trailing: _refreshButton(),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (controller.pools.isEmpty)
            InlineBanner(
              icon: Icons.info_outline_rounded,
              message: context.s(
                'Henüz kayıtlı havuz yok. Aşağıdaki formla ilk havuzu oluşturun veya Genel Bakış’tan demo havuzunu başlatın.',
                'No saved pools yet. Create the first pool with the form below or start the demo pool from Overview.',
              ),
            )
          else
            SelectField<String>(
              label: context.s('Kayıtlı havuz', 'Saved pool'),
              value: selectedPoolId,
              options: <SelectOption<String>>[
                for (final pool in controller.pools)
                  SelectOption<String>(
                    value: pool.id,
                    label:
                        '${pool.code} · ${pool.name} · ${enumLabel(pool.status)}',
                  ),
              ],
              enabled: !_poolActionBusy,
              prefixIcon: const Icon(
                Icons.account_balance_wallet_outlined,
                size: 18,
              ),
              onChanged: (value) {
                if (value == null) return;
                _poolLookup.text = value;
                _loadPool(value);
              },
            ),
          const SizedBox(height: 14),
          const Divider(),
          const SizedBox(height: 14),
          Wrap(
            spacing: 12,
            runSpacing: 12,
            children: <Widget>[
              _field(
                170,
                TextField(
                  controller: _poolCode,
                  enabled: !_poolBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Havuz kodu', 'Pool code'),
                    hintText: 'DEMO-HAVUZ-1',
                  ),
                ),
              ),
              _field(
                230,
                TextField(
                  controller: _poolName,
                  enabled: !_poolBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Havuz adı', 'Pool name'),
                    hintText: 'Demo Tasarruf Havuzu',
                  ),
                ),
              ),
              _field(
                160,
                DropdownButtonFormField<String>(
                  isExpanded: true,
                  initialValue: _poolStrategy,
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
                  decoration: InputDecoration(
                    labelText: context.s('Para birimi', 'Currency'),
                  ),
                ),
              ),
              _field(
                95,
                TextField(
                  controller: _poolScale,
                  enabled: !_poolBusy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s('Basamak', 'Decimal places'),
                  ),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _poolPolicy,
                  enabled: !_poolBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Politika sürümü', 'Policy version'),
                  ),
                ),
              ),
              _field(
                170,
                TextField(
                  controller: _startsOn,
                  enabled: !_poolBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Başlangıç tarihi', 'Start date'),
                    hintText: 'YYYY-MM-DD',
                  ),
                ),
              ),
              _field(
                170,
                TextField(
                  controller: _endsOn,
                  enabled: !_poolBusy,
                  decoration: InputDecoration(
                    labelText: context.s(
                      'Bitiş tarihi (isteğe bağlı)',
                      'End date (optional)',
                    ),
                    hintText: 'YYYY-MM-DD',
                  ),
                ),
              ),
              _field(
                230,
                TextField(
                  controller: _poolBranch,
                  enabled: !_poolBusy,
                  decoration: InputDecoration(
                    labelText: context.s(
                      'Şube kimliği (isteğe bağlı)',
                      'Branch id (optional)',
                    ),
                    hintText: context.s('İsteğe bağlı UUID', 'Optional UUID'),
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
            label: Text(
              _poolBusy
                  ? context.s('Oluşturuluyor', 'Creating')
                  : context.s('Havuz oluştur', 'Create pool'),
            ),
          ),
          if (_poolFormError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _poolFormError!),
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
                        controller: _poolLookup,
                        enabled: !_poolActionBusy,
                        decoration: InputDecoration(
                          labelText: context.s(
                            'Havuz kimliği (UUID)',
                            'Pool id (UUID)',
                          ),
                          prefixIcon: Icon(Icons.fingerprint_rounded, size: 18),
                        ),
                        onSubmitted: (_) => _loadPool(),
                      ),
                    ),
                    const SizedBox(width: 10),
                    OutlinedButton.icon(
                      onPressed: _poolActionBusy ? null : () => _loadPool(),
                      icon: const Icon(Icons.search_rounded, size: 17),
                      label: Text(context.s('Havuzu yükle', 'Load pool')),
                    ),
                  ],
                ),
              ],
            ),
          ),
          if (_poolActionError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _poolActionError!),
          ],
          const SizedBox(height: 14),
          if (_pool == null)
            EmptyState(
              icon: Icons.account_balance_wallet_outlined,
              title: context.s('Henüz havuz seçilmedi', 'No pool selected yet'),
              message: context.s(
                'Yeni bir havuz oluşturun veya kayıtlı havuzlardan birini seçin.',
                'Create a new pool or pick one of the saved pools.',
              ),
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
                InfoEntry(
                  context.s('Teslimat yöntemi', 'Delivery method'),
                  enumLabel(_pool!.deliveryStrategy),
                ),
                InfoEntry(
                  context.s('Para birimi', 'Currency'),
                  '${_pool!.currency} · ${_pool!.scale} basamak',
                ),
                InfoEntry(
                  context.s('Başlangıç', 'Start'),
                  formatDateOnly(_pool!.startsOn),
                ),
                InfoEntry(
                  context.s('Bitiş', 'End'),
                  formatDateOnly(_pool!.endsOn),
                ),
                InfoEntry(
                  context.s('Son güncelleme', 'Last updated'),
                  formatTimestamp(_pool!.updatedAt),
                ),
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
                  label: Text(context.s('Havuzu aktive et', 'Activate pool')),
                ),
                OutlinedButton.icon(
                  onPressed: _poolActionBusy
                      ? null
                      : () => _poolAction(activate: false),
                  icon: const Icon(Icons.stop_circle_outlined, size: 17),
                  label: Text(context.s('Havuzu kapat', 'Close pool')),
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
    final controller = widget.controller;
    final selectedQuotaId =
        controller.quotas.any((quota) => quota.id == _quotaLookup.text.trim())
        ? _quotaLookup.text.trim()
        : null;
    final selectedFormPoolId =
        controller.pools.any((pool) => pool.id == _quotaPoolId.text.trim())
        ? _quotaPoolId.text.trim()
        : null;
    return SectionCard(
      title: context.s('Katılımcı Kotaları', 'Member Plans'),
      subtitle: context.s(
        'Aktif bir havuza katılımcı ekleyin, kota durumunu ilerletin veya kayıtlı kotalardan seçin.',
        'Add a member to an active pool, advance the plan state, or pick from saved plans.',
      ),
      trailing: _refreshButton(),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (widget.prefillCampaign != null) ...<Widget>[
            InlineBanner(
              icon: Icons.campaign_outlined,
              message: context.s(
                'Kampanya seçildi: ${widget.prefillCampaign!.name} (${widget.prefillCampaign!.code}). Taksit, vade ve katılım payı otomatik dolduruldu; havuz seçip planı oluşturun.',
                'Campaign selected: ${widget.prefillCampaign!.name} (${widget.prefillCampaign!.code}). Installment, term, and participation fee were filled automatically; pick a pool and create the plan.',
              ),
            ),
            const SizedBox(height: 12),
          ],
          if (controller.quotas.isEmpty)
            InlineBanner(
              icon: Icons.info_outline_rounded,
              message: context.s(
                'Henüz kayıtlı kota yok. Aşağıdaki formla ilk kotayı oluşturun.',
                'No saved plans yet. Create the first plan with the form below.',
              ),
            )
          else
            SelectField<String>(
              label: context.s('Kayıtlı kota', 'Saved plan'),
              value: selectedQuotaId,
              options: <SelectOption<String>>[
                for (final quota in controller.quotas)
                  SelectOption<String>(
                    value: quota.id,
                    label:
                        '${quota.quotaNo} · ${controller.participantLabel(quota.participantId)} · ${enumLabel(quota.state)}',
                  ),
              ],
              enabled: !_quotaBusy,
              prefixIcon: const Icon(Icons.person_outline_rounded, size: 18),
              onChanged: (value) {
                if (value == null) return;
                _quotaLookup.text = value;
                _loadQuota(value);
              },
            ),
          const SizedBox(height: 14),
          const Divider(),
          const SizedBox(height: 14),
          Wrap(
            spacing: 12,
            runSpacing: 12,
            children: <Widget>[
              _field(
                320,
                controller.pools.isEmpty
                    ? TextField(
                        enabled: false,
                        decoration: InputDecoration(
                          labelText: context.s('Havuz', 'Pool'),
                          hintText: context.s(
                            'Önce havuz oluşturun',
                            'Create a pool first',
                          ),
                        ),
                      )
                    : SelectField<String>(
                        label: context.s('Havuz', 'Pool'),
                        value: selectedFormPoolId,
                        options: <SelectOption<String>>[
                          for (final pool in controller.pools)
                            SelectOption<String>(
                              value: pool.id,
                              label:
                                  '${pool.code} · ${pool.name} · ${enumLabel(pool.status)}',
                            ),
                        ],
                        enabled: !_quotaBusy,
                        onChanged: (value) {
                          if (value == null) return;
                          setState(() {
                            _quotaPoolId.text = value;
                            final pool = _findPool(value);
                            if (pool != null) {
                              _quotaCurrency.text = pool.currency;
                              _quotaScale.text = '${pool.scale}';
                              _quotaPolicy.text = pool.policyVersion;
                            }
                          });
                        },
                      ),
              ),
              _field(
                140,
                TextField(
                  controller: _quotaNo,
                  enabled: !_quotaBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Kota no', 'Plan no'),
                  ),
                ),
              ),
              _field(
                220,
                TextField(
                  controller: _participantName,
                  enabled: !_quotaBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Katılımcı adı', 'Member name'),
                    helperText: context.s(
                      'Kimlik otomatik oluşturulur',
                      'Id generated automatically',
                    ),
                  ),
                ),
              ),
              _field(
                105,
                TextField(
                  controller: _quotaCurrency,
                  enabled: !_quotaBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Para birimi', 'Currency'),
                  ),
                ),
              ),
              _field(
                95,
                TextField(
                  controller: _quotaScale,
                  enabled: !_quotaBusy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s('Basamak', 'Decimal places'),
                  ),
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
                  decoration: InputDecoration(
                    labelText: context.s('Hedef tutar', 'Target amount'),
                  ),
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
                  decoration: InputDecoration(
                    labelText: context.s('Aylık taksit', 'Monthly installment'),
                  ),
                ),
              ),
              _field(
                115,
                TextField(
                  controller: _quotaCount,
                  enabled: !_quotaBusy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s('Taksit sayısı', 'Installment count'),
                  ),
                ),
              ),
              _field(
                125,
                TextField(
                  controller: _quotaTargetPeriod,
                  enabled: !_quotaBusy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s('Hedef dönem', 'Target period'),
                  ),
                ),
              ),
              _field(
                185,
                DropdownButtonFormField<String>(
                  isExpanded: true,
                  initialValue: _quotaStrategy,
                  decoration: InputDecoration(
                    labelText: context.s('Kota yöntemi', 'Plan method'),
                  ),
                  items: <DropdownMenuItem<String>>[
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_UNSPECIFIED',
                      child: Text(
                        context.s('Havuzdan devral', 'Inherit from pool'),
                      ),
                    ),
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
                      child: Text(
                        context.s(
                          'Koşullu erken teslimat',
                          'Accelerated delivery',
                        ),
                      ),
                    ),
                    DropdownMenuItem(
                      value: 'DELIVERY_STRATEGY_REVISED',
                      child: Text(context.s('Revizyonlu', 'Revised')),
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
                170,
                TextField(
                  controller: _quotaFeeFixed,
                  enabled: !_quotaBusy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: InputDecoration(
                    labelText: context.s(
                      'Katılım payı (sabit)',
                      'Participation fee (fixed)',
                    ),
                  ),
                  onChanged: (_) => setState(() {}),
                ),
              ),
              _field(
                170,
                TextField(
                  controller: _quotaFeeBps,
                  enabled: !_quotaBusy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: InputDecoration(
                    labelText: context.s(
                      'Katılım payı oranı (%)',
                      'Participation fee rate (%)',
                    ),
                  ),
                  onChanged: (_) => setState(() {}),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _quotaPolicy,
                  enabled: !_quotaBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Politika sürümü', 'Policy version'),
                  ),
                ),
              ),
              _field(
                210,
                TextField(
                  controller: _quotaBranch,
                  enabled: !_quotaBusy,
                  decoration: InputDecoration(
                    labelText: context.s(
                      'Şube kimliği (isteğe bağlı)',
                      'Branch id (optional)',
                    ),
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),
          _buildQuotaFeePreview(),
          const SizedBox(height: 14),
          FilledButton.icon(
            onPressed: _quotaBusy ? null : _createQuota,
            icon: _quotaBusy
                ? const InlineSpinner(size: 16)
                : const Icon(Icons.person_add_alt_1_rounded, size: 18),
            label: Text(
              _quotaBusy
                  ? context.s('Oluşturuluyor', 'Creating')
                  : context.s('Katılımcı planı oluştur', 'Create member plan'),
            ),
          ),
          if (_quotaError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _quotaError!),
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
                  'Gelişmiş: kota kimliği ile yükle',
                  'Advanced: load by plan id',
                ),
                style: TextStyle(fontSize: 13, fontWeight: FontWeight.w600),
              ),
              children: <Widget>[
                Row(
                  crossAxisAlignment: CrossAxisAlignment.end,
                  children: <Widget>[
                    Expanded(
                      child: TextField(
                        controller: _quotaLookup,
                        enabled: !_quotaBusy,
                        decoration: InputDecoration(
                          labelText: context.s(
                            'Kota kimliği (UUID)',
                            'Plan id (UUID)',
                          ),
                          prefixIcon: Icon(Icons.fingerprint_rounded, size: 18),
                        ),
                        onSubmitted: (_) => _loadQuota(),
                      ),
                    ),
                    const SizedBox(width: 10),
                    OutlinedButton.icon(
                      onPressed: _quotaBusy ? null : _loadQuota,
                      icon: const Icon(Icons.search_rounded, size: 17),
                      label: Text(context.s('Kotayı yükle', 'Load plan')),
                    ),
                  ],
                ),
              ],
            ),
          ),
          if (_transitionError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _transitionError!),
          ],
          const SizedBox(height: 14),
          if (_quota == null)
            EmptyState(
              icon: Icons.person_search_rounded,
              title: context.s('Henüz kota seçilmedi', 'No plan selected yet'),
              message: context.s(
                'Yeni bir katılımcı kotası oluşturun veya kayıtlı kotalardan birini seçin. Kota seçtiğinizde revizyon ve devir formları burada açılır.',
                'Create a new member plan or pick one of the saved plans. Revision and transfer forms open here when a plan is selected.',
              ),
            )
          else ...<Widget>[
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    'Kota ${_quota!.quotaNo}',
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                StatusChip(label: _quota!.state),
              ],
            ),
            const SizedBox(height: 12),
            InfoGrid(
              entries: <InfoEntry>[
                InfoEntry(
                  context.s('Hedef tutar', 'Target amount'),
                  formatMoney(_quota!.targetAmount),
                ),
                InfoEntry(
                  context.s('Ödenen', 'Paid'),
                  formatMoney(_quota!.paidAmount),
                ),
                InfoEntry(
                  context.s('Aylık taksit', 'Monthly installment'),
                  formatMoney(_quota!.installmentAmount),
                ),
                InfoEntry(
                  context.s(
                    'Taksit / hedef dönem',
                    'Installments / target period',
                  ),
                  context.s(
                    '${_quota!.installmentCount} taksit · ${_quota!.targetPeriod}. dönem',
                    '${_quota!.installmentCount} installments · target period ${_quota!.targetPeriod}',
                  ),
                ),
                InfoEntry(
                  context.s('Toplam katılım payı', 'Total participation fee'),
                  formatMoney(_quota!.participationFeeTotal),
                ),
                InfoEntry(
                  context.s(
                    'Tahsil edilen katılım payı',
                    'Collected participation fee',
                  ),
                  formatMoney(_quota!.feePaidAmount),
                ),
                InfoEntry(
                  context.s(
                    'Kalan katılım payı',
                    'Outstanding participation fee',
                  ),
                  formatMoney(
                    _quota!.participationFeeTotal.copyWith(
                      amount:
                          _quota!.participationFeeTotal.amount -
                          _quota!.feePaidAmount.amount,
                    ),
                  ),
                ),
                InfoEntry(
                  context.s('Toplam maliyet', 'Total cost'),
                  formatMoney(
                    _quota!.targetAmount.copyWith(
                      amount:
                          _quota!.targetAmount.amount +
                          _quota!.participationFeeTotal.amount,
                    ),
                  ),
                ),
                InfoEntry(
                  context.s('Teslimat yöntemi', 'Delivery method'),
                  enumLabel(_quota!.deliveryStrategy),
                ),
                InfoEntry(
                  context.s('Katılımcı', 'Member'),
                  controller.participantLabel(_quota!.participantId),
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
                    decoration: InputDecoration(
                      labelText: context.s('Hedef durum', 'Target state'),
                    ),
                    items: <DropdownMenuItem<String>>[
                      DropdownMenuItem(
                        value: 'QUOTA_STATE_PENDING',
                        child: Text(
                          context.s('Onay bekliyor', 'Pending approval'),
                        ),
                      ),
                      DropdownMenuItem(
                        value: 'QUOTA_STATE_ACTIVE',
                        child: Text(context.s('Aktif', 'Active')),
                      ),
                      DropdownMenuItem(
                        value: 'QUOTA_STATE_DELINQUENT',
                        child: Text(context.s('Gecikmiş', 'Delinquent')),
                      ),
                      DropdownMenuItem(
                        value: 'QUOTA_STATE_ELIGIBLE',
                        child: Text(
                          context.s('Teslimata uygun', 'Eligible for delivery'),
                        ),
                      ),
                      DropdownMenuItem(
                        value: 'QUOTA_STATE_SCHEDULED',
                        child: Text(
                          context.s('Teslimat planlandı', 'Delivery scheduled'),
                        ),
                      ),
                      DropdownMenuItem(
                        value: 'QUOTA_STATE_DELIVERED',
                        child: Text(context.s('Teslim edildi', 'Delivered')),
                      ),
                      DropdownMenuItem(
                        value: 'QUOTA_STATE_RESCHEDULED',
                        child: Text(context.s('Ertelendi', 'Deferred')),
                      ),
                      DropdownMenuItem(
                        value: 'QUOTA_STATE_EARLY_EXIT_SETTLED',
                        child: Text(
                          context.s(
                            'Erken çıkışla kapandı',
                            'Settled by early exit',
                          ),
                        ),
                      ),
                      DropdownMenuItem(
                        value: 'QUOTA_STATE_TRANSFERRED',
                        child: Text(context.s('Devredildi', 'Transferred')),
                      ),
                      DropdownMenuItem(
                        value: 'QUOTA_STATE_COLLATERAL_DEFAULT',
                        child: Text(
                          context.s('Teminat temerrüdü', 'Collateral default'),
                        ),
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
                  label: Text(context.s('Durumu güncelle', 'Update state')),
                ),
              ],
            ),
            const SizedBox(height: 8),
            Text(
              context.s(
                'Normal akış: Onay bekliyor → Aktif → Teslimata uygun → Teslimat planlandı → Teslim edildi. Sunucu bu akış dışındaki geçişleri reddeder.',
                'Normal flow: Pending approval → Active → Eligible for delivery → Delivery scheduled → Delivered. The server rejects transitions outside this flow.',
              ),
              style: Theme.of(context).textTheme.bodySmall,
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildRevisionCard() {
    final quota = _quota!;
    final result = _revisionResult;
    final currency = quota.targetAmount.currency;
    return SectionCard(
      title: context.s('Kota revizyonu', 'Plan revision'),
      subtitle:
          '${quota.quotaNo} için gelecek taksitleri yeni hedef, taksit ve vadeye göre revize edin. Eski koşullar revizyon kaydında saklanır; vadesi gelmiş veya ödenmiş taksitler revizyonu engeller.',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Wrap(
            spacing: 12,
            runSpacing: 12,
            children: <Widget>[
              _field(
                130,
                TextField(
                  controller: _revEffective,
                  enabled: !_revBusy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s(
                      'Başlangıç dönemi',
                      'Effective period',
                    ),
                  ),
                ),
              ),
              _field(
                170,
                TextField(
                  controller: _revTarget,
                  enabled: !_revBusy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: InputDecoration(
                    labelText: context.s(
                      'Yeni hedef tutar',
                      'New target amount',
                    ),
                    suffixText: currency,
                  ),
                ),
              ),
              _field(
                170,
                TextField(
                  controller: _revInstallment,
                  enabled: !_revBusy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: InputDecoration(
                    labelText: context.s(
                      'Yeni aylık taksit',
                      'New monthly installment',
                    ),
                    suffixText: currency,
                  ),
                ),
              ),
              _field(
                130,
                TextField(
                  controller: _revTermMonths,
                  enabled: !_revBusy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s('Yeni vade (ay)', 'New term (months)'),
                  ),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _revPolicy,
                  enabled: !_revBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Politika sürümü', 'Policy version'),
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 14),
          FilledButton.icon(
            onPressed: _revBusy ? null : _reviseQuota,
            icon: _revBusy
                ? const InlineSpinner(size: 16)
                : const Icon(Icons.edit_calendar_outlined, size: 18),
            label: Text(
              _revBusy
                  ? context.s('Revize ediliyor', 'Revising')
                  : context.s('Planı revize et', 'Revise plan'),
            ),
          ),
          if (_revError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _revError!),
          ],
          if (result != null) ...<Widget>[
            const SizedBox(height: 16),
            const Divider(),
            const SizedBox(height: 12),
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    context.s('Revizyon kaydı', 'Revision record'),
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                ReasonRow(
                  reasonCode: result.revision.reasonCode,
                  policyVersion: result.revision.policyVersion,
                ),
              ],
            ),
            const SizedBox(height: 10),
            InfoGrid(
              entries: <InfoEntry>[
                InfoEntry(
                  context.s('Başlangıç dönemi', 'Effective period'),
                  '${result.revision.effectivePeriod}',
                ),
                InfoEntry(
                  context.s('Hedef tutar', 'Target amount'),
                  '${formatMoney(result.revision.oldTargetAmount)} → ${formatMoney(result.revision.newTargetAmount)}',
                ),
                InfoEntry(
                  context.s('Aylık taksit', 'Monthly installment'),
                  '${formatMoney(result.revision.oldInstallmentAmount)} → ${formatMoney(result.revision.newInstallmentAmount)}',
                ),
                InfoEntry(
                  context.s('Vade', 'Term'),
                  '${result.revision.oldTermMonths} ay → ${result.revision.newTermMonths} ay',
                ),
              ],
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildTransferCard() {
    final quota = _quota!;
    final controller = widget.controller;
    final result = _transferResult;
    final currency = quota.targetAmount.currency;
    return SectionCard(
      title: context.s('Kota devri', 'Plan transfer'),
      subtitle: context.s(
        'Kotayı yeni bir katılımcıya devredin. Alıcı adı verirseniz kimlik otomatik oluşturulur; mevcut bir katılımcıya devretmek için gelişmiş alana UUID girin. Sunucu teminat ve kota durumu kontrollerini uygular.',
        'Transfer the plan to a new member. Enter a receiver name and the id is generated automatically; to transfer to an existing member, use the advanced field. The server applies collateral and plan state checks.',
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Wrap(
            spacing: 12,
            runSpacing: 12,
            children: <Widget>[
              _field(
                230,
                TextField(
                  controller: _transferName,
                  enabled: !_transferBusy,
                  decoration: InputDecoration(
                    labelText: context.s(
                      'Yeni katılımcı adı',
                      'New member name',
                    ),
                    helperText: context.s(
                      'Alıcı kimliği boşsa kullanılır',
                      'Used when receiver id is empty',
                    ),
                  ),
                ),
              ),
              _field(
                170,
                SelectField<String>(
                  label: context.s('Ücret ödeyicisi', 'Fee payer'),
                  value: _transferFeePayer,
                  enabled: !_transferBusy,
                  options: <SelectOption<String>>[
                    SelectOption(
                      value: 'TRANSFER_FEE_PAYER_NONE',
                      label: context.s('Ücret yok', 'No fee'),
                    ),
                    SelectOption(
                      value: 'TRANSFER_FEE_PAYER_TRANSFEROR',
                      label: context.s('Devreden öder', 'Transferor pays'),
                    ),
                    SelectOption(
                      value: 'TRANSFER_FEE_PAYER_TRANSFEREE',
                      label: context.s('Devralan öder', 'Transferee pays'),
                    ),
                    SelectOption(
                      value: 'TRANSFER_FEE_PAYER_SHARED',
                      label: context.s('Paylaşılır', 'Shared'),
                    ),
                  ],
                  onChanged: (value) {
                    if (value == null) return;
                    setState(() => _transferFeePayer = value);
                  },
                ),
              ),
              _field(
                160,
                TextField(
                  controller: _transferFee,
                  enabled: !_transferBusy,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: InputDecoration(
                    labelText: context.s('Devir ücreti', 'Transfer fee'),
                    suffixText: currency,
                  ),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _transferPolicy,
                  enabled: !_transferBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Politika sürümü', 'Policy version'),
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),
          Theme(
            data: Theme.of(context).copyWith(dividerColor: Colors.transparent),
            child: ExpansionTile(
              tilePadding: EdgeInsets.zero,
              childrenPadding: const EdgeInsets.only(top: 8),
              title: Text(
                context.s(
                  'Gelişmiş: mevcut katılımcı kimliği ile devret',
                  'Advanced: transfer to an existing member id',
                ),
                style: TextStyle(fontSize: 13, fontWeight: FontWeight.w600),
              ),
              children: <Widget>[
                TextField(
                  controller: _transferToId,
                  enabled: !_transferBusy,
                  decoration: InputDecoration(
                    labelText: context.s(
                      'Alıcı katılımcı kimliği (isteğe bağlı UUID)',
                      'Receiver member id (optional UUID)',
                    ),
                    helperText: context.s(
                      'Doluysa yeni katılımcı adı yerine bu kimlik kullanılır',
                      'When set, this id is used instead of the new member name',
                    ),
                    prefixIcon: Icon(Icons.fingerprint_rounded, size: 18),
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(height: 12),
          FilledButton.icon(
            onPressed: _transferBusy ? null : _transferQuota,
            icon: _transferBusy
                ? const InlineSpinner(size: 16)
                : const Icon(Icons.swap_horiz_rounded, size: 18),
            label: Text(
              _transferBusy
                  ? context.s('Devrediliyor', 'Transferring')
                  : context.s('Planı devret', 'Transfer plan'),
            ),
          ),
          if (_transferError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _transferError!),
          ],
          if (result != null) ...<Widget>[
            const SizedBox(height: 16),
            const Divider(),
            const SizedBox(height: 12),
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    context.s('Devir kaydı', 'Transfer record'),
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                StatusChip(label: result.transfer.state),
              ],
            ),
            const SizedBox(height: 10),
            ReasonRow(
              reasonCode: result.transfer.reasonCode,
              policyVersion: result.transfer.policyVersion,
            ),
            const SizedBox(height: 12),
            InfoGrid(
              entries: <InfoEntry>[
                InfoEntry(
                  context.s('Devreden', 'Transferor'),
                  controller.participantLabel(
                    result.transfer.fromParticipantId,
                  ),
                ),
                InfoEntry(
                  context.s('Devralan', 'Transferee'),
                  controller.participantLabel(result.transfer.toParticipantId),
                ),
                InfoEntry(
                  context.s('Devir ücreti', 'Transfer fee'),
                  formatMoney(result.transfer.transferFee),
                ),
                InfoEntry(
                  context.s('Ücret ödeyicisi', 'Fee payer'),
                  enumLabel(result.transfer.feePayer),
                ),
                InfoEntry(
                  context.s('Tamamlanma', 'Completed at'),
                  formatTimestamp(result.transfer.completedAt),
                ),
              ],
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildAllocationCard() {
    final controller = widget.controller;
    final selectedAllocQuotaId =
        controller.quotas.any((quota) => quota.id == _allocQuotaId)
        ? _allocQuotaId
        : null;
    final selectedQuota = _allocQuotaId == null
        ? null
        : _findQuota(_allocQuotaId!);
    final currency = selectedQuota?.targetAmount.currency ?? 'TRY';
    return SectionCard(
      title: context.s('Teslimat planları', 'Delivery plans'),
      subtitle: context.s(
        'Kayıtlı teslimat planlarını görün ve seçili kota için taslak plan oluşturun. Plan tutarı hold olarak ayrılır; gerçek fonlama dönem kapanışında belirlenir.',
        'View saved delivery plans and create a draft plan for the selected plan. The amount is held; actual funding is set at period close.',
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Text(
            context.s(
              'Kayıtlı planlar (${controller.allocations.length})',
              'Saved delivery plans (${controller.allocations.length})',
            ),
            style: Theme.of(context).textTheme.titleMedium,
          ),
          const SizedBox(height: 8),
          if (controller.allocations.isEmpty)
            Text(
              context.s('Henüz teslimat planı yok.', 'No delivery plans yet.'),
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
                  DataColumn(label: Text(context.s('Kota', 'Plan'))),
                  DataColumn(label: Text(context.s('Dönem', 'Period'))),
                  DataColumn(label: Text(context.s('Tutar', 'Amount'))),
                  DataColumn(label: Text(context.s('Durum', 'Status'))),
                  DataColumn(label: Text(context.s('Karar', 'Decision'))),
                ],
                rows: <DataRow>[
                  for (final allocation in controller.allocations)
                    DataRow(
                      cells: <DataCell>[
                        DataCell(Text(_quotaLabel(allocation.quotaId))),
                        DataCell(
                          Text(
                            context.s(
                              '${allocation.period}. dönem',
                              'Period ${allocation.period}',
                            ),
                          ),
                        ),
                        DataCell(Text(formatMoney(allocation.amount))),
                        DataCell(StatusChip(label: allocation.state)),
                        DataCell(
                          Text(
                            reasonLabel(allocation.reasonCode),
                            style: const TextStyle(fontSize: 11.5),
                          ),
                        ),
                      ],
                    ),
                ],
              ),
            ),
          const SizedBox(height: 16),
          const Divider(),
          const SizedBox(height: 12),
          if (controller.quotas.isEmpty)
            InlineBanner(
              icon: Icons.info_outline_rounded,
              message: context.s(
                'Teslimat planı oluşturmak için önce bir kota gerekir.',
                'A plan is required before creating a delivery plan.',
              ),
            )
          else ...<Widget>[
            SelectField<String>(
              label: context.s('Plan kotası', 'Plan quota'),
              value: selectedAllocQuotaId,
              enabled: !_allocBusy,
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
                setState(() => _applyAllocQuota(value));
              },
            ),
            const SizedBox(height: 12),
            Wrap(
              spacing: 12,
              runSpacing: 12,
              children: <Widget>[
                _field(
                  120,
                  TextField(
                    controller: _allocPeriod,
                    enabled: !_allocBusy,
                    keyboardType: TextInputType.number,
                    decoration: InputDecoration(
                      labelText: context.s('Dönem', 'Period'),
                    ),
                  ),
                ),
                _field(
                  170,
                  TextField(
                    controller: _allocAmount,
                    enabled: !_allocBusy,
                    keyboardType: const TextInputType.numberWithOptions(
                      decimal: true,
                    ),
                    decoration: InputDecoration(
                      labelText: context.s('Plan tutarı', 'Plan amount'),
                      helperText: context.s(
                        'Hold olarak ayrılır',
                        'Held until period close',
                      ),
                      suffixText: currency,
                    ),
                  ),
                ),
                _field(
                  220,
                  SelectField<String>(
                    label: 'Karar kodu',
                    value: _allocReason,
                    enabled: !_allocBusy,
                    options: <SelectOption<String>>[
                      SelectOption(
                        value: 'REASON_CODE_LOTTERY_DRAW',
                        label: context.s('Kura çekimi', 'Lottery draw'),
                      ),
                      SelectOption(
                        value: 'REASON_CODE_SEQUENTIAL_DELIVERY',
                        label: context.s(
                          'Sıralı teslimat',
                          'Sequential delivery',
                        ),
                      ),
                      SelectOption(
                        value: 'REASON_CODE_SPLIT_DELIVERY',
                        label: context.s('Parçalı teslimat', 'Split delivery'),
                      ),
                      SelectOption(
                        value: 'REASON_CODE_ACCELERATED_DELIVERY',
                        label: context.s(
                          'Koşullu erken teslimat',
                          'Accelerated delivery',
                        ),
                      ),
                      SelectOption(
                        value: 'REASON_CODE_REVISION',
                        label: 'Kota revizyonu',
                      ),
                    ],
                    onChanged: (value) {
                      if (value == null) return;
                      setState(() => _allocReason = value);
                    },
                  ),
                ),
                _field(
                  150,
                  TextField(
                    controller: _allocPolicy,
                    enabled: !_allocBusy,
                    decoration: InputDecoration(
                      labelText: context.s('Politika sürümü', 'Policy version'),
                    ),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 10),
            TextField(
              controller: _allocDrawEntry,
              enabled: !_allocBusy,
              decoration: InputDecoration(
                labelText: context.s(
                  'Kura kaydı kimliği (isteğe bağlı)',
                  'Draw entry id (optional)',
                ),
                helperText: context.s(
                  'Kura ile seçilen kota için ilgili çekiliş kaydı girilebilir',
                  'Optional draw entry id for the lottery-selected plan',
                ),
                prefixIcon: Icon(Icons.fingerprint_rounded, size: 18),
              ),
            ),
            const SizedBox(height: 12),
            FilledButton.icon(
              onPressed: _allocBusy ? null : _createAllocation,
              icon: _allocBusy
                  ? const InlineSpinner(size: 16)
                  : const Icon(Icons.fact_check_outlined, size: 18),
              label: Text(
                _allocBusy
                    ? context.s('Plan oluşturuluyor', 'Creating plan')
                    : context.s(
                        'Teslimat planı oluştur',
                        'Create delivery plan',
                      ),
              ),
            ),
            if (_createdAllocation != null) ...<Widget>[
              const SizedBox(height: 12),
              InlineBanner(
                tone: BannerTone.success,
                icon: Icons.check_circle_outline_rounded,
                message: context.s(
                  'Teslimat planı oluşturuldu: ${formatMoney(_createdAllocation!.amount)} · ${enumLabel(_createdAllocation!.state)}',
                  'Delivery plan created: ${formatMoney(_createdAllocation!.amount)} · ${enumLabel(_createdAllocation!.state)}',
                ),
              ),
            ],
            if (_allocError != null) ...<Widget>[
              const SizedBox(height: 12),
              ApiErrorPanel(error: _allocError!),
            ],
          ],
        ],
      ),
    );
  }

  Widget _buildDrawCard() {
    final controller = widget.controller;
    final selectedDrawPoolId =
        controller.pools.any((pool) => pool.id == _drawPoolId.text.trim())
        ? _drawPoolId.text.trim()
        : null;
    return SectionCard(
      title: context.s('Kura çekimi', 'Lottery draw'),
      subtitle: context.s(
        'Aktif ve kura yöntemli bir havuzda aynı seed ile her zaman aynı sonucu veren kura çekin.',
        'Run a deterministic lottery draw in an active lottery pool; the same seed always gives the same result.',
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (controller.pools.isEmpty)
            InlineBanner(
              icon: Icons.info_outline_rounded,
              message: context.s(
                'Kura çekmek için önce bir havuz oluşturun.',
                'Create a pool before running a lottery draw.',
              ),
            )
          else
            SelectField<String>(
              label: context.s('Havuz', 'Pool'),
              value: selectedDrawPoolId,
              enabled: !_drawBusy,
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
                  _drawPoolId.text = value;
                  final pool = _findPool(value);
                  if (pool != null) _drawPolicy.text = pool.policyVersion;
                });
              },
            ),
          const SizedBox(height: 12),
          Wrap(
            spacing: 12,
            runSpacing: 12,
            children: <Widget>[
              _field(
                105,
                TextField(
                  controller: _drawPeriod,
                  enabled: !_drawBusy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s('Dönem', 'Period'),
                  ),
                ),
              ),
              _field(
                110,
                TextField(
                  controller: _drawNo,
                  enabled: !_drawBusy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: context.s('Kura no', 'Draw no'),
                  ),
                ),
              ),
              _field(
                220,
                TextField(
                  controller: _drawSeed,
                  enabled: !_drawBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Seed metni', 'Seed text'),
                    helperText: context.s(
                      'Sunucuya base64 olarak gönderilir',
                      'Sent to the server as base64',
                    ),
                  ),
                ),
              ),
              _field(
                230,
                TextField(
                  controller: _drawAlgorithm,
                  enabled: !_drawBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Algoritma', 'Algorithm'),
                  ),
                ),
              ),
              _field(
                150,
                TextField(
                  controller: _drawPolicy,
                  enabled: !_drawBusy,
                  decoration: InputDecoration(
                    labelText: context.s('Politika sürümü', 'Policy version'),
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
            label: Text(
              _drawBusy
                  ? context.s('Çekiliyor', 'Drawing')
                  : context.s('Kurayı çek', 'Run draw'),
            ),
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
                    context.s(
                      'Kura ${_draw!.drawNo} · ${_draw!.period}. dönem',
                      'Draw ${_draw!.drawNo} · period ${_draw!.period}',
                    ),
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
                InfoEntry(
                  context.s('Algoritma', 'Algorithm'),
                  _draw!.algorithm,
                ),
                InfoEntry(
                  context.s('Aday sayısı', 'Candidate count'),
                  '${_draw!.entries.length}',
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
                          '#${entry.position}${entry.selected ? ' · kazanan' : ''}',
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
                          _quotaLabel(entry.quotaId),
                          style: const TextStyle(
                            fontSize: 11.5,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                        Text(
                          entry.quotaId,
                          style: const TextStyle(
                            fontFamily: 'monospace',
                            fontSize: 10.5,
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

  String _bpsPercentInput(int bps) {
    final whole = bps ~/ 100;
    final fraction = bps % 100;
    if (fraction == 0) return '$whole';
    if (fraction % 10 == 0) return '$whole.${fraction ~/ 10}';
    return '$whole.${fraction.toString().padLeft(2, '0')}';
  }

  Widget _buildQuotaFeePreview() {
    final scale = int.tryParse(_quotaScale.text.trim());
    final count = int.tryParse(_quotaCount.text.trim());
    if (scale == null ||
        scale < 0 ||
        scale > 9 ||
        count == null ||
        count <= 0) {
      return const SizedBox.shrink();
    }
    try {
      final currency = _quotaCurrency.text.trim().toUpperCase();
      final target = parseMajorToMinor(_quotaTarget.text, scale);
      final fixed = _quotaFeeFixed.text.trim().isEmpty
          ? 0
          : parseMajorToMinor(_quotaFeeFixed.text, scale);
      final bps = parsePercentToBps(
        _quotaFeeBps.text.trim().isEmpty ? '0' : _quotaFeeBps.text,
      );
      final totalFee = calculateParticipationFee(
        targetAmount: target,
        fixedAmount: fixed,
        bps: bps,
      );
      final shares = distributeParticipationFee(totalFee, count);
      String monthlyText;
      if (shares.first == shares.last) {
        monthlyText = formatMoney(
          Money(currency: currency, amount: shares.first, scale: scale),
        );
      } else {
        monthlyText =
            '${formatMoney(Money(currency: currency, amount: shares.first, scale: scale))} – ${formatMoney(Money(currency: currency, amount: shares.last, scale: scale))}';
      }
      return Container(
        width: double.infinity,
        padding: const EdgeInsets.all(12),
        decoration: BoxDecoration(
          color: AppColors.brandSoft,
          borderRadius: BorderRadius.circular(10),
        ),
        child: Text(
          context.s(
            'Toplam katılım payı: ${formatMoney(Money(currency: currency, amount: totalFee, scale: scale))} · Aylık katılım payı: $monthlyText · Müşteri toplam maliyeti: ${formatMoney(Money(currency: currency, amount: target + totalFee, scale: scale))}',
            'Total participation fee: ${formatMoney(Money(currency: currency, amount: totalFee, scale: scale))} · Monthly participation fee: $monthlyText · Total member cost: ${formatMoney(Money(currency: currency, amount: target + totalFee, scale: scale))}',
          ),
          style: const TextStyle(fontWeight: FontWeight.w600, fontSize: 13),
        ),
      );
    } on FormatException {
      return const SizedBox.shrink();
    }
  }

  Widget _field(double width, Widget child) {
    return SizedBox(width: width, child: child);
  }
}
