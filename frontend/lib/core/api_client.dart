import 'dart:async';
import 'dart:convert';
import 'dart:math';

import 'package:http/http.dart' as http;

import 'api_exception.dart';
import 'models.dart';
import 'money.dart';

/// Small typed REST client for the Tranche gRPC-Gateway contract.
///
/// Field names follow the generated OpenAPI document: snake_case, scaled
/// integer money, enum names, and protobuf JSON timestamps and durations.
class ApiClient {
  ApiClient({
    required String baseUrl,
    String? token,
    http.Client? httpClient,
    Random? random,
  }) : baseUrl = normalizeBaseUrl(baseUrl),
       token = token == null || token.trim().isEmpty ? null : token.trim(),
       _http = httpClient ?? http.Client(),
       _random = random ?? Random();

  final String baseUrl;
  final String? token;
  final http.Client _http;
  final Random _random;
  int _requestCounter = 0;

  static String normalizeBaseUrl(String value) {
    final trimmed = value.trim().replaceAll(RegExp(r'/+$'), '');
    final uri = Uri.tryParse(trimmed);
    if (trimmed.isEmpty ||
        uri == null ||
        !uri.hasScheme ||
        uri.host.isEmpty ||
        (uri.scheme != 'http' && uri.scheme != 'https')) {
      throw const FormatException(
        'API URL must start with http:// or https:// and include a host.',
      );
    }
    return trimmed;
  }

  String idempotencyKey(String scope) {
    final now = DateTime.now().microsecondsSinceEpoch;
    final nonce = _random.nextInt(1 << 30);
    return 'web-$scope-$now-$nonce-${++_requestCounter}';
  }

  Map<String, String> _headers({bool jsonBody = false}) {
    final headers = <String, String>{
      'Accept': 'application/json',
      'X-Request-Id':
          'web-${DateTime.now().microsecondsSinceEpoch}-${++_requestCounter}',
    };
    if (jsonBody) {
      headers['Content-Type'] = 'application/json';
    }
    final bearer = token;
    if (bearer != null) {
      headers['Authorization'] = 'Bearer $bearer';
    }
    return headers;
  }

  Future<Map<String, dynamic>> _request(
    String method,
    String path, {
    Map<String, dynamic>? body,
  }) async {
    final uri = Uri.parse('$baseUrl$path');
    http.Response response;
    try {
      switch (method) {
        case 'GET':
          response = await _http
              .get(uri, headers: _headers())
              .timeout(const Duration(seconds: 20));
        case 'POST':
          response = await _http
              .post(
                uri,
                headers: _headers(jsonBody: true),
                body: jsonEncode(body ?? const <String, dynamic>{}),
              )
              .timeout(const Duration(seconds: 20));
        default:
          throw UnsupportedError('Unsupported HTTP method $method');
      }
    } on ApiException {
      rethrow;
    } on TimeoutException {
      throw ApiException.network(baseUrl, 'timeout');
    } on Exception catch (error) {
      throw ApiException.network(baseUrl, error);
    }
    final text = utf8.decode(response.bodyBytes);
    if (response.statusCode < 200 || response.statusCode >= 300) {
      throw ApiException.fromResponse(response.statusCode, text);
    }
    if (text.trim().isEmpty) {
      return const <String, dynamic>{};
    }
    try {
      final decoded = jsonDecode(text);
      if (decoded is Map<String, dynamic>) {
        return decoded;
      }
      throw ApiException(
        statusCode: response.statusCode,
        code: 'INVALID_RESPONSE',
        message: 'API beklenmeyen bir yanıt biçimi döndürdü.',
      );
    } on FormatException {
      throw ApiException(
        statusCode: response.statusCode,
        code: 'INVALID_RESPONSE',
        message: 'API geçerli JSON olmayan bir yanıt döndürdü.',
      );
    }
  }

  Future<Map<String, dynamic>> _get(String path) => _request('GET', path);

  Future<Map<String, dynamic>> _post(String path, Map<String, dynamic> body) =>
      _request('POST', path, body: body);

  String _query(Map<String, String> params) {
    final filtered = <String, String>{};
    params.forEach((key, value) {
      final trimmed = value.trim();
      if (trimmed.isNotEmpty) filtered[key] = trimmed;
    });
    if (filtered.isEmpty) return '';
    return '?${Uri(queryParameters: filtered).query}';
  }

  // ---------------------------------------------------------------------------
  // Bootstrap and runtime

  Future<ClientConfig> fetchClientConfig() async {
    return ClientConfig.fromJson(await _get('/v1/client-config'));
  }

  Future<ClockInfo> getVirtualClock() async {
    final json = await _get('/v1/runtime/clock');
    return ClockInfo.fromJson(mapFrom(json['clock']));
  }

  Future<ClockInfo> advanceVirtualClock(Duration advanceBy) async {
    final json = await _post('/v1/runtime/clock/advance', <String, dynamic>{
      'idempotency_key': idempotencyKey('clock-advance'),
      'advance_by': _protoDuration(advanceBy),
    });
    return ClockInfo.fromJson(mapFrom(json['clock']));
  }

  // ---------------------------------------------------------------------------
  // Pools and quotas

  Future<PoolInfo> createPool({
    required String code,
    required String name,
    required String currency,
    required int scale,
    required String deliveryStrategy,
    required String policyVersion,
    String branchId = '',
    String startsOn = '',
    String endsOn = '',
  }) async {
    final body = <String, dynamic>{
      'idempotency_key': idempotencyKey('create-pool'),
      'code': code,
      'name': name,
      'currency': <String, dynamic>{'currency': currency, 'scale': scale},
      'delivery_strategy': deliveryStrategy,
      'policy_version': policyVersion,
    };
    if (branchId.trim().isNotEmpty) body['branch_id'] = branchId.trim();
    if (startsOn.trim().isNotEmpty) body['starts_on'] = startsOn.trim();
    if (endsOn.trim().isNotEmpty) body['ends_on'] = endsOn.trim();
    final json = await _post('/v1/pools', body);
    return PoolInfo.fromJson(mapFrom(json['pool']));
  }

  Future<PoolInfo> getPool(String poolId) async {
    final json = await _get('/v1/pools/${Uri.encodeComponent(poolId)}');
    return PoolInfo.fromJson(mapFrom(json['pool']));
  }

  Future<List<PoolInfo>> listPools({String status = ''}) async {
    final json = await _get(
      '/v1/pools${_query(<String, String>{'status': status})}',
    );
    return mapListFrom(json['pools'])
        .map(PoolInfo.fromJson)
        .toList(growable: false);
  }

  Future<PoolInfo> activatePool(String poolId) async {
    final json = await _post(
      '/v1/pools/${Uri.encodeComponent(poolId)}/activate',
      <String, dynamic>{'idempotency_key': idempotencyKey('activate-pool')},
    );
    return PoolInfo.fromJson(mapFrom(json['pool']));
  }

  Future<PoolInfo> closePool(String poolId) async {
    final json = await _post(
      '/v1/pools/${Uri.encodeComponent(poolId)}/close',
      <String, dynamic>{'idempotency_key': idempotencyKey('close-pool')},
    );
    return PoolInfo.fromJson(mapFrom(json['pool']));
  }

  Future<QuotaInfo> createQuota({
    required String poolId,
    required String quotaNo,
    required String participantId,
    required Money targetAmount,
    required Money installmentAmount,
    required int installmentCount,
    required int targetPeriod,
    required String deliveryStrategy,
    required String policyVersion,
    String branchId = '',
  }) async {
    final body = <String, dynamic>{
      'idempotency_key': idempotencyKey('create-quota'),
      'quota_no': quotaNo,
      'participant_id': participantId,
      'target_amount': targetAmount.toJson(),
      'installment_amount': installmentAmount.toJson(),
      'installment_count': installmentCount,
      'target_period': targetPeriod,
      'delivery_strategy': deliveryStrategy,
      'policy_version': policyVersion,
    };
    if (branchId.trim().isNotEmpty) body['branch_id'] = branchId.trim();
    final json = await _post(
      '/v1/pools/${Uri.encodeComponent(poolId)}/quotas',
      body,
    );
    return QuotaInfo.fromJson(mapFrom(json['quota']));
  }

  Future<QuotaInfo> getQuota(String quotaId) async {
    final json = await _get('/v1/quotas/${Uri.encodeComponent(quotaId)}');
    return QuotaInfo.fromJson(mapFrom(json['quota']));
  }

  Future<List<QuotaInfo>> listQuotas({
    String poolId = '',
    String participantId = '',
    String state = '',
  }) async {
    final json = await _get(
      '/v1/quotas${_query(<String, String>{'pool_id': poolId, 'participant_id': participantId, 'state': state})}',
    );
    return mapListFrom(json['quotas'])
        .map(QuotaInfo.fromJson)
        .toList(growable: false);
  }

  Future<QuotaInfo> transitionQuotaState(
    String quotaId,
    String targetState,
  ) async {
    final json = await _post(
      '/v1/quotas/${Uri.encodeComponent(quotaId)}/state',
      <String, dynamic>{
        'idempotency_key': idempotencyKey('transition-quota'),
        'target_state': targetState,
      },
    );
    return QuotaInfo.fromJson(mapFrom(json['quota']));
  }

  Future<List<ScheduleInfo>> listSchedules(String quotaId) async {
    final json = await _get(
      '/v1/quotas/${Uri.encodeComponent(quotaId)}/schedules',
    );
    return mapListFrom(json['schedules'])
        .map(ScheduleInfo.fromJson)
        .toList(growable: false);
  }

  Future<QuotaPaymentResult> recordQuotaPayment({
    required String quotaId,
    required int periodNo,
    DateTime? paidAt,
    String policyVersion = '',
    String reference = '',
  }) async {
    final body = <String, dynamic>{
      'idempotency_key': idempotencyKey('quota-payment'),
      'period_no': periodNo,
    };
    if (paidAt != null) body['paid_at'] = _protoTimestamp(paidAt);
    if (policyVersion.trim().isNotEmpty) {
      body['policy_version'] = policyVersion.trim();
    }
    if (reference.trim().isNotEmpty) body['reference'] = reference.trim();
    final json = await _post(
      '/v1/quotas/${Uri.encodeComponent(quotaId)}/payments',
      body,
    );
    return QuotaPaymentResult.fromJson(json);
  }

  Future<QuotaRevisionResult> reviseQuota({
    required String quotaId,
    required int effectivePeriod,
    required Money newTargetAmount,
    required Money newInstallmentAmount,
    required int newTermMonths,
    required String policyVersion,
  }) async {
    final json = await _post(
      '/v1/quotas/${Uri.encodeComponent(quotaId)}/revisions',
      <String, dynamic>{
        'idempotency_key': idempotencyKey('revise-quota'),
        'effective_period': effectivePeriod,
        'new_target_amount': newTargetAmount.toJson(),
        'new_installment_amount': newInstallmentAmount.toJson(),
        'new_term_months': newTermMonths,
        'policy_version': policyVersion,
      },
    );
    return QuotaRevisionResult.fromJson(json);
  }

  Future<QuotaExitInfo> settleExitInstallment({
    required String exitId,
    required int installmentNo,
  }) async {
    final json = await _post(
      '/v1/exits/${Uri.encodeComponent(exitId)}/installments/$installmentNo/settle',
      <String, dynamic>{
        'idempotency_key': idempotencyKey('settle-exit-installment'),
      },
    );
    return QuotaExitInfo.fromJson(mapFrom(json['exit']));
  }

  Future<QuotaTransferResult> transferQuota({
    required String quotaId,
    required String toParticipantId,
    required Money transferFee,
    required String feePayer,
    required String policyVersion,
  }) async {
    final json = await _post(
      '/v1/quotas/${Uri.encodeComponent(quotaId)}/transfers',
      <String, dynamic>{
        'idempotency_key': idempotencyKey('transfer-quota'),
        'to_participant_id': toParticipantId,
        'transfer_fee': transferFee.toJson(),
        'fee_payer': feePayer,
        'policy_version': policyVersion,
      },
    );
    return QuotaTransferResult.fromJson(json);
  }

  Future<List<PoolAllocationInfo>> listAllocations({
    String poolId = '',
    String quotaId = '',
  }) async {
    final json = await _get(
      '/v1/allocations${_query(<String, String>{'pool_id': poolId, 'quota_id': quotaId})}',
    );
    return mapListFrom(json['allocations'])
        .map(PoolAllocationInfo.fromJson)
        .toList(growable: false);
  }

  Future<LotteryDrawInfo> runDraw({
    required String poolId,
    required int period,
    required int drawNo,
    required String seed,
    String algorithm = 'sha256-fisher-yates-v1',
    required String policyVersion,
  }) async {
    final json = await _post(
      '/v1/pools/${Uri.encodeComponent(poolId)}/draws',
      <String, dynamic>{
        'idempotency_key': idempotencyKey('run-draw'),
        'period': period,
        'draw_no': drawNo,
        'seed': base64Encode(utf8.encode(seed)),
        'algorithm': algorithm,
        'policy_version': policyVersion,
      },
    );
    return LotteryDrawInfo.fromJson(mapFrom(json['draw']));
  }

  Future<QuotaExitInfo> requestExit({
    required String quotaId,
    required String settlementMode,
    required String installmentTrigger,
    required int maxMonths,
    required Money principalBase,
    required Money withheldAmount,
    required Money settlementAmount,
    required String policyVersion,
  }) async {
    final body = <String, dynamic>{
      'idempotency_key': idempotencyKey('request-exit'),
      'settlement_mode': settlementMode,
      'principal_base': principalBase.toJson(),
      'withheld_amount': withheldAmount.toJson(),
      'settlement_amount': settlementAmount.toJson(),
      'policy_version': policyVersion,
    };
    if (installmentTrigger.isNotEmpty &&
        installmentTrigger != 'INSTALLMENT_TRIGGER_UNSPECIFIED') {
      body['installment_trigger'] = installmentTrigger;
    }
    if (maxMonths > 0) body['max_months'] = maxMonths;
    final json = await _post(
      '/v1/quotas/${Uri.encodeComponent(quotaId)}/exits',
      body,
    );
    return QuotaExitInfo.fromJson(mapFrom(json['exit']));
  }

  // ---------------------------------------------------------------------------
  // Liquidity

  Future<LiquidityPosition> getLiquidityPosition(String poolId) async {
    final json = await _get(
      '/v1/pools/${Uri.encodeComponent(poolId)}/liquidity',
    );
    return LiquidityPosition.fromJson(json);
  }

  Future<ReserveInfo> configureReserve({
    required String poolId,
    required Money targetAmount,
    required String policyVersion,
  }) async {
    final json = await _post(
      '/v1/pools/${Uri.encodeComponent(poolId)}/reserve',
      <String, dynamic>{
        'idempotency_key': idempotencyKey('configure-reserve'),
        'target_amount': targetAmount.toJson(),
        'policy_version': policyVersion,
      },
    );
    return ReserveInfo.fromJson(mapFrom(json['reserve']));
  }

  Future<List<BridgeFacilityInfo>> listBridgeFacilities() async {
    final json = await _get('/v1/bridge-facilities');
    return mapListFrom(json['facilities'])
        .map(BridgeFacilityInfo.fromJson)
        .toList(growable: false);
  }

  Future<BridgeTrancheInfo> openBridgeTranche({
    required String facilityId,
    required String poolId,
    required Money principalAmount,
    required String policyVersion,
    String dueOn = '',
  }) async {
    final body = <String, dynamic>{
      'idempotency_key': idempotencyKey('open-bridge-tranche'),
      'facility_id': facilityId,
      'pool_id': poolId,
      'principal_amount': principalAmount.toJson(),
      'policy_version': policyVersion,
    };
    if (dueOn.trim().isNotEmpty) body['due_on'] = dueOn.trim();
    final json = await _post('/v1/bridge-tranches', body);
    return BridgeTrancheInfo.fromJson(mapFrom(json['tranche']));
  }

  Future<BridgeTrancheInfo> drawBridgeTranche(String trancheId) async {
    final json = await _post(
      '/v1/bridge-tranches/${Uri.encodeComponent(trancheId)}/draw',
      <String, dynamic>{
        'idempotency_key': idempotencyKey('draw-bridge-tranche'),
      },
    );
    return BridgeTrancheInfo.fromJson(mapFrom(json['tranche']));
  }

  Future<BridgeTrancheInfo> repayBridgeTranche({
    required String trancheId,
    required Money amount,
    required String policyVersion,
  }) async {
    final json = await _post(
      '/v1/bridge-tranches/${Uri.encodeComponent(trancheId)}/repayments',
      <String, dynamic>{
        'idempotency_key': idempotencyKey('repay-bridge-tranche'),
        'amount': amount.toJson(),
        'policy_version': policyVersion,
      },
    );
    return BridgeTrancheInfo.fromJson(mapFrom(json['tranche']));
  }

  Future<ClosePeriodResult> closePeriod({
    required String poolId,
    required int period,
    required String currency,
    required int scale,
    required String policyVersion,
    required int openingCash,
    required int cashIn,
    required int exitsPaid,
    required int slipDeltaPeriods,
    required int maxSlipCount,
    required int maxBridgeFeeBps,
    String facilityId = '',
    String bridgeDueOn = '',
  }) async {
    final body = <String, dynamic>{
      'idempotency_key': idempotencyKey('close-period'),
      'period': period,
      'currency': <String, dynamic>{'currency': currency, 'scale': scale},
      'policy_version': policyVersion,
      'opening_cash': openingCash.toString(),
      'cash_in': cashIn.toString(),
      'exits_paid': exitsPaid.toString(),
      'slip_delta_periods': slipDeltaPeriods,
      'max_slip_count': maxSlipCount,
      'max_bridge_fee_bps': maxBridgeFeeBps,
    };
    if (facilityId.trim().isNotEmpty) body['facility_id'] = facilityId.trim();
    if (bridgeDueOn.trim().isNotEmpty) {
      body['bridge_due_on'] = bridgeDueOn.trim();
    }
    final json = await _post(
      '/v1/pools/${Uri.encodeComponent(poolId)}/period-closes',
      body,
    );
    return ClosePeriodResult.fromJson(json);
  }

  // ---------------------------------------------------------------------------
  // Collateral and defaults

  Future<CollateralInfo> createCollateral({
    required String quotaId,
    required String participantId,
    required String collateralType,
    required Money appraisedValue,
    required String policyVersion,
    String description = '',
    String branchId = '',
  }) async {
    final body = <String, dynamic>{
      'idempotency_key': idempotencyKey('create-collateral'),
      'quota_id': quotaId,
      'participant_id': participantId,
      'collateral_type': collateralType,
      'appraised_value': appraisedValue.toJson(),
      'policy_version': policyVersion,
    };
    if (description.trim().isNotEmpty) body['description'] = description.trim();
    if (branchId.trim().isNotEmpty) body['branch_id'] = branchId.trim();
    final json = await _post('/v1/collaterals', body);
    return CollateralInfo.fromJson(mapFrom(json['collateral']));
  }

  Future<CollateralDetail> getCollateral(String collateralId) async {
    final json = await _get(
      '/v1/collaterals/${Uri.encodeComponent(collateralId)}',
    );
    return CollateralDetail.fromJson(json);
  }

  Future<List<CollateralInfo>> listCollaterals({String quotaId = ''}) async {
    final json = await _get(
      '/v1/collaterals${_query(<String, String>{'quota_id': quotaId})}',
    );
    return mapListFrom(json['collaterals'])
        .map(CollateralInfo.fromJson)
        .toList(growable: false);
  }

  Future<List<CollateralDefaultInfo>> listDefaults({
    String quotaId = '',
  }) async {
    final json = await _get(
      '/v1/defaults${_query(<String, String>{'quota_id': quotaId})}',
    );
    return mapListFrom(json['defaults'])
        .map(CollateralDefaultInfo.fromJson)
        .toList(growable: false);
  }

  Future<CollateralValuationInfo> recordValuation({
    required String collateralId,
    required Money appraisedValue,
    required String source,
    DateTime? valuedAt,
  }) async {
    final json = await _post(
      '/v1/collaterals/${Uri.encodeComponent(collateralId)}/valuations',
      <String, dynamic>{
        'idempotency_key': idempotencyKey('record-valuation'),
        'appraised_value': appraisedValue.toJson(),
        'source': source,
        'valued_at': _protoTimestamp(valuedAt ?? DateTime.now()),
      },
    );
    return CollateralValuationInfo.fromJson(mapFrom(json['valuation']));
  }

  Future<LienInfo> createLien({
    required String collateralId,
    required String poolId,
    required int priority,
    required Money amount,
  }) async {
    final json = await _post(
      '/v1/collaterals/${Uri.encodeComponent(collateralId)}/liens',
      <String, dynamic>{
        'idempotency_key': idempotencyKey('create-lien'),
        'pool_id': poolId,
        'priority': priority,
        'amount': amount.toJson(),
      },
    );
    return LienInfo.fromJson(mapFrom(json['lien']));
  }

  Future<List<LienInfo>> listLiens(String collateralId) async {
    final json = await _get(
      '/v1/collaterals/${Uri.encodeComponent(collateralId)}/liens',
    );
    return mapListFrom(json['liens'])
        .map(LienInfo.fromJson)
        .toList(growable: false);
  }

  Future<LienInfo> releaseLien(String lienId) async {
    final json = await _post(
      '/v1/liens/${Uri.encodeComponent(lienId)}/release',
      <String, dynamic>{'idempotency_key': idempotencyKey('release-lien')},
    );
    return LienInfo.fromJson(mapFrom(json['lien']));
  }

  Future<CollateralInfo> releaseCollateral(String collateralId) async {
    final json = await _post(
      '/v1/collaterals/${Uri.encodeComponent(collateralId)}/release',
      <String, dynamic>{
        'idempotency_key': idempotencyKey('release-collateral'),
      },
    );
    return CollateralInfo.fromJson(mapFrom(json['collateral']));
  }

  Future<CollateralDefaultInfo> openDefault({
    required String quotaId,
    required Money missedAmount,
    required String policyVersion,
    required String reasonCode,
    String collateralId = '',
  }) async {
    final body = <String, dynamic>{
      'idempotency_key': idempotencyKey('open-default'),
      'quota_id': quotaId,
      'missed_amount': missedAmount.toJson(),
      'policy_version': policyVersion,
      'reason_code': reasonCode,
    };
    if (collateralId.trim().isNotEmpty) {
      body['collateral_id'] = collateralId.trim();
    }
    final json = await _post('/v1/defaults', body);
    return CollateralDefaultInfo.fromJson(mapFrom(json['default_record']));
  }

  Future<CollateralDefaultInfo> getDefault(String defaultId) async {
    final json = await _get('/v1/defaults/${Uri.encodeComponent(defaultId)}');
    return CollateralDefaultInfo.fromJson(mapFrom(json['default_record']));
  }

  Future<CollateralActionInfo> recordDefaultAction({
    required String defaultId,
    required String actionType,
    required String actorRef,
    required String policyVersion,
    String note = '',
    DateTime? performedAt,
  }) async {
    final body = <String, dynamic>{
      'idempotency_key': idempotencyKey('default-action'),
      'action_type': actionType,
      'actor_ref': actorRef,
      'policy_version': policyVersion,
    };
    if (note.trim().isNotEmpty) body['note'] = note.trim();
    if (performedAt != null) {
      body['performed_at'] = _protoTimestamp(performedAt);
    }
    final json = await _post(
      '/v1/defaults/${Uri.encodeComponent(defaultId)}/actions',
      body,
    );
    return CollateralActionInfo.fromJson(mapFrom(json['action']));
  }

  Future<BridgeFacilityInfo> createBridgeFacility({
    required String code,
    required String providerName,
    required Money capAmount,
    required int feeBps,
    required String policyVersion,
  }) async {
    final json = await _post('/v1/bridge-facilities', <String, dynamic>{
      'idempotency_key': idempotencyKey('create-bridge-facility'),
      'code': code,
      'provider_name': providerName,
      'cap_amount': capAmount.toJson(),
      'fee_bps': feeBps,
      'policy_version': policyVersion,
    });
    return BridgeFacilityInfo.fromJson(mapFrom(json['facility']));
  }

  Future<PoolAllocationInfo> createAllocation({
    required String quotaId,
    required int period,
    required Money amount,
    required Money holdAmount,
    required String policyVersion,
    required String reasonCode,
    String drawEntryId = '',
  }) async {
    final body = <String, dynamic>{
      'idempotency_key': idempotencyKey('create-allocation'),
      'plan': <String, dynamic>{
        'quota_id': quotaId,
        'period': period,
        'amount': amount.toJson(),
        'funding_mix': <String, dynamic>{'hold': holdAmount.toJson()},
        'policy_version': policyVersion,
        'reason_code': reasonCode,
      },
    };
    if (drawEntryId.trim().isNotEmpty) {
      body['draw_entry_id'] = drawEntryId.trim();
    }
    final json = await _post('/v1/allocations', body);
    return PoolAllocationInfo.fromJson(mapFrom(json['allocation']));
  }

  // ---------------------------------------------------------------------------
  // Campaign catalog and simulation studio

  Future<List<CampaignInfo>> listCampaigns({String status = ''}) async {
    final json = await _get(
      '/v1/campaigns${_query(<String, String>{'status': status})}',
    );
    return mapListFrom(json['campaigns'])
        .map(CampaignInfo.fromJson)
        .toList(growable: false);
  }

  Future<CampaignInfo> getCampaign(String campaignId) async {
    final json = await _get('/v1/campaigns/${Uri.encodeComponent(campaignId)}');
    return CampaignInfo.fromJson(mapFrom(json['campaign']));
  }

  Map<String, dynamic> _campaignBody({
    required String idempotencyKey,
    required String code,
    required String name,
    required String description,
    required String productType,
    required Money installmentAmount,
    required Money targetAmount,
    required Money reserveTarget,
    required Money bridgeCap,
    required int termMonths,
    required int targetPeriod,
    required String deliveryStrategy,
    required int splitCount,
    required bool earlyExitAllowed,
    required bool transferAllowed,
    required bool revisionAllowed,
    required int bridgeFeeBps,
    required String policyVersion,
  }) {
    return <String, dynamic>{
      'idempotency_key': idempotencyKey,
      'code': code,
      'name': name,
      'description': description,
      'product_type': productType,
      'currency': <String, dynamic>{
        'currency': targetAmount.currency,
        'scale': targetAmount.scale,
      },
      'term_months': termMonths,
      'installment_amount': installmentAmount.toJson(),
      'target_amount': targetAmount.toJson(),
      'target_period': targetPeriod,
      'delivery_strategy': deliveryStrategy,
      'split_count': splitCount,
      'early_exit_allowed': earlyExitAllowed,
      'transfer_allowed': transferAllowed,
      'revision_allowed': revisionAllowed,
      'reserve_target': reserveTarget.toJson(),
      'bridge_cap': bridgeCap.toJson(),
      'bridge_fee_bps': bridgeFeeBps,
      'policy_version': policyVersion,
    };
  }

  Future<CampaignInfo> createCampaign({
    required String code,
    required String name,
    String description = '',
    String productType = 'SAVINGS_POOL',
    required Money installmentAmount,
    required Money targetAmount,
    required Money reserveTarget,
    required Money bridgeCap,
    required int termMonths,
    required int targetPeriod,
    required String deliveryStrategy,
    int splitCount = 2,
    bool earlyExitAllowed = true,
    bool transferAllowed = true,
    bool revisionAllowed = true,
    int bridgeFeeBps = 0,
    String policyVersion = 'v1',
  }) async {
    final json = await _post(
      '/v1/campaigns',
      _campaignBody(
        idempotencyKey: idempotencyKey('create-campaign'),
        code: code,
        name: name,
        description: description,
        productType: productType,
        installmentAmount: installmentAmount,
        targetAmount: targetAmount,
        reserveTarget: reserveTarget,
        bridgeCap: bridgeCap,
        termMonths: termMonths,
        targetPeriod: targetPeriod,
        deliveryStrategy: deliveryStrategy,
        splitCount: splitCount,
        earlyExitAllowed: earlyExitAllowed,
        transferAllowed: transferAllowed,
        revisionAllowed: revisionAllowed,
        bridgeFeeBps: bridgeFeeBps,
        policyVersion: policyVersion,
      ),
    );
    return CampaignInfo.fromJson(mapFrom(json['campaign']));
  }

  Future<CampaignInfo> updateCampaign({
    required String campaignId,
    required String code,
    required String name,
    String description = '',
    String productType = 'SAVINGS_POOL',
    required Money installmentAmount,
    required Money targetAmount,
    required Money reserveTarget,
    required Money bridgeCap,
    required int termMonths,
    required int targetPeriod,
    required String deliveryStrategy,
    int splitCount = 2,
    bool earlyExitAllowed = true,
    bool transferAllowed = true,
    bool revisionAllowed = true,
    int bridgeFeeBps = 0,
    String policyVersion = 'v1',
  }) async {
    final json = await _post(
      '/v1/campaigns/${Uri.encodeComponent(campaignId)}/update',
      _campaignBody(
        idempotencyKey: idempotencyKey('update-campaign'),
        code: code,
        name: name,
        description: description,
        productType: productType,
        installmentAmount: installmentAmount,
        targetAmount: targetAmount,
        reserveTarget: reserveTarget,
        bridgeCap: bridgeCap,
        termMonths: termMonths,
        targetPeriod: targetPeriod,
        deliveryStrategy: deliveryStrategy,
        splitCount: splitCount,
        earlyExitAllowed: earlyExitAllowed,
        transferAllowed: transferAllowed,
        revisionAllowed: revisionAllowed,
        bridgeFeeBps: bridgeFeeBps,
        policyVersion: policyVersion,
      ),
    );
    return CampaignInfo.fromJson(mapFrom(json['campaign']));
  }

  Future<CampaignInfo> activateCampaign(String campaignId) async {
    final json = await _post(
      '/v1/campaigns/${Uri.encodeComponent(campaignId)}/activate',
      <String, dynamic>{'idempotency_key': idempotencyKey('activate-campaign')},
    );
    return CampaignInfo.fromJson(mapFrom(json['campaign']));
  }

  Future<CampaignInfo> archiveCampaign(String campaignId) async {
    final json = await _post(
      '/v1/campaigns/${Uri.encodeComponent(campaignId)}/archive',
      <String, dynamic>{'idempotency_key': idempotencyKey('archive-campaign')},
    );
    return CampaignInfo.fromJson(mapFrom(json['campaign']));
  }

  Future<List<CampaignStudioResultInfo>> runCampaignStudio({
    required List<String> campaignIds,
    required List<String> scenarios,
    required int seed,
    required int periods,
    required int participants,
  }) async {
    final json = await _post('/v1/simulation-studio/runs', <String, dynamic>{
      'idempotency_key': idempotencyKey('campaign-studio'),
      'campaign_ids': campaignIds,
      'scenarios': scenarios,
      'seed': seed.toString(),
      'periods': periods,
      'participants': participants,
    });
    return mapListFrom(json['results'])
        .map(CampaignStudioResultInfo.fromJson)
        .toList(growable: false);
  }

  // ---------------------------------------------------------------------------
  // Ledger and outbox

  Future<List<LedgerAccountInfo>> listAccounts() async {
    final json = await _get('/v1/ledger/accounts');
    return mapListFrom(json['accounts'])
        .map(LedgerAccountInfo.fromJson)
        .toList(growable: false);
  }

  Future<LedgerTransactionInfo> getTransaction(String transactionId) async {
    final json = await _get(
      '/v1/ledger/transactions/${Uri.encodeComponent(transactionId)}',
    );
    return LedgerTransactionInfo.fromJson(mapFrom(json['transaction']));
  }

  Future<List<AuditLogInfo>> listAuditLogs({
    String actorRef = '',
    String action = '',
    String entityType = '',
    String entityId = '',
  }) async {
    final json = await _get(
      '/v1/audit-logs${_query(<String, String>{'actor_ref': actorRef, 'action': action, 'entity_type': entityType, 'entity_id': entityId})}',
    );
    return mapListFrom(json['audit_logs'])
        .map(AuditLogInfo.fromJson)
        .toList(growable: false);
  }

  Future<List<EvalTraceInfo>> listEvalTraces({
    String policyKey = '',
    int policyVersion = 0,
    String reasonCode = '',
  }) async {
    final json = await _get(
      '/v1/policy-eval-traces${_query(<String, String>{'policy_key': policyKey, 'policy_version': policyVersion > 0 ? '$policyVersion' : '', 'reason_code': reasonCode})}',
    );
    return mapListFrom(json['traces'])
        .map(EvalTraceInfo.fromJson)
        .toList(growable: false);
  }

  Future<OutboxEventInfo> getOutboxEvent(String eventId) async {
    final json = await _get(
      '/v1/outbox-events/${Uri.encodeComponent(eventId)}',
    );
    return OutboxEventInfo.fromJson(mapFrom(json['event']));
  }

  Future<OutboxEventInfo> replayOutboxEvent(String eventId) async {
    final json = await _post(
      '/v1/outbox-events/${Uri.encodeComponent(eventId)}/replay',
      <String, dynamic>{'idempotency_key': idempotencyKey('replay-outbox')},
    );
    return OutboxEventInfo.fromJson(mapFrom(json['event']));
  }

  // ---------------------------------------------------------------------------
  // Simulation runs

  Future<SimRunInfo> createSimRun({
    required String name,
    required int seed,
    required String scenario,
  }) async {
    final json = await _post('/v1/sim-runs', <String, dynamic>{
      'idempotency_key': idempotencyKey('create-sim-run'),
      'name': name,
      'seed': seed.toString(),
      'scenario': scenario,
    });
    return SimRunInfo.fromJson(mapFrom(json['sim_run']));
  }

  Future<SimRunInfo> startSimRun(String simRunId) async {
    final json = await _post(
      '/v1/sim-runs/${Uri.encodeComponent(simRunId)}/start',
      <String, dynamic>{'idempotency_key': idempotencyKey('start-sim-run')},
    );
    return SimRunInfo.fromJson(mapFrom(json['sim_run']));
  }

  Future<SimRunInfo> finishSimRun({
    required String simRunId,
    required String status,
    required String invariantReport,
  }) async {
    final json = await _post(
      '/v1/sim-runs/${Uri.encodeComponent(simRunId)}/finish',
      <String, dynamic>{
        'idempotency_key': idempotencyKey('finish-sim-run'),
        'status': status,
        'invariant_report': invariantReport,
      },
    );
    return SimRunInfo.fromJson(mapFrom(json['sim_run']));
  }

  Future<SimRunInfo> getSimRun(String simRunId) async {
    final json = await _get('/v1/sim-runs/${Uri.encodeComponent(simRunId)}');
    return SimRunInfo.fromJson(mapFrom(json['sim_run']));
  }
}

String _protoTimestamp(DateTime value) => value.toUtc().toIso8601String();

String _protoDuration(Duration value) {
  final totalMicros = value.inMicroseconds;
  final seconds = totalMicros ~/ Duration.microsecondsPerSecond;
  final micros = totalMicros.remainder(Duration.microsecondsPerSecond);
  if (micros == 0) return '${seconds}s';
  final nanos = micros * 1000;
  return '$seconds.${nanos.toString().padLeft(9, '0')}s';
}
