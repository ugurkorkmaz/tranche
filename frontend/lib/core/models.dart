import 'dart:convert';

import 'money.dart';

Map<String, dynamic> mapFrom(Object? value) {
  if (value is Map<String, dynamic>) return value;
  if (value is Map) return Map<String, dynamic>.from(value);
  return const <String, dynamic>{};
}

List<Map<String, dynamic>> mapListFrom(Object? value) {
  if (value is! List) return const <Map<String, dynamic>>[];
  return value.map(mapFrom).toList(growable: false);
}

List<String> stringListFrom(Object? value) {
  if (value is! List) return const <String>[];
  return value.map((item) => item.toString()).toList(growable: false);
}

String stringFrom(Object? value) => value == null ? '' : value.toString();

int intFrom(Object? value) => parseJsonInt(value);

bool boolFrom(Object? value) => value == true;

DateTime? dateFrom(Object? value) {
  final text = value?.toString().trim() ?? '';
  if (text.isEmpty) return null;
  return DateTime.tryParse(text);
}

class ClientConfig {
  const ClientConfig({
    required this.apiVersion,
    required this.authMode,
    required this.demoMode,
    this.githubOAuthEnabled = false,
    this.githubLoginUrl = '',
  });

  final String apiVersion;
  final String authMode;
  final bool demoMode;
  final bool githubOAuthEnabled;
  final String githubLoginUrl;

  bool get authDisabled => authMode != 'jwt';
  bool get authJwt => authMode == 'jwt';

  factory ClientConfig.fromJson(Map<String, dynamic> json) {
    return ClientConfig(
      apiVersion: stringFrom(json['api_version']),
      authMode: stringFrom(json['auth_mode']),
      demoMode: boolFrom(json['demo_mode']),
      githubOAuthEnabled: boolFrom(json['github_oauth_enabled']),
      githubLoginUrl: stringFrom(json['github_login_url']),
    );
  }
}

class PoolInfo {
  const PoolInfo({
    required this.id,
    required this.code,
    required this.name,
    required this.currency,
    required this.scale,
    required this.deliveryStrategy,
    required this.status,
    required this.branchId,
    required this.policyVersion,
    required this.startsOn,
    required this.endsOn,
    required this.createdAt,
    required this.updatedAt,
  });

  final String id;
  final String code;
  final String name;
  final String currency;
  final int scale;
  final String deliveryStrategy;
  final String status;
  final String branchId;
  final String policyVersion;
  final String startsOn;
  final String endsOn;
  final DateTime? createdAt;
  final DateTime? updatedAt;

  factory PoolInfo.fromJson(Map<String, dynamic> json) {
    final currency = mapFrom(json['currency']);
    return PoolInfo(
      id: stringFrom(json['id']),
      code: stringFrom(json['code']),
      name: stringFrom(json['name']),
      currency: stringFrom(currency['currency']),
      scale: intFrom(currency['scale']),
      deliveryStrategy: stringFrom(json['delivery_strategy']),
      status: stringFrom(json['status']),
      branchId: stringFrom(json['branch_id']),
      policyVersion: stringFrom(json['policy_version']),
      startsOn: stringFrom(json['starts_on']),
      endsOn: stringFrom(json['ends_on']),
      createdAt: dateFrom(json['created_at']),
      updatedAt: dateFrom(json['updated_at']),
    );
  }
}

class QuotaInfo {
  const QuotaInfo({
    required this.id,
    required this.poolId,
    required this.quotaNo,
    required this.participantId,
    required this.state,
    required this.targetAmount,
    required this.paidAmount,
    required this.installmentAmount,
    required this.installmentCount,
    required this.targetPeriod,
    required this.deliveryStrategy,
    required this.branchId,
    required this.policyVersion,
    required this.createdAt,
    required this.updatedAt,
  });

  final String id;
  final String poolId;
  final String quotaNo;
  final String participantId;
  final String state;
  final Money targetAmount;
  final Money paidAmount;
  final Money installmentAmount;
  final int installmentCount;
  final int targetPeriod;
  final String deliveryStrategy;
  final String branchId;
  final String policyVersion;
  final DateTime? createdAt;
  final DateTime? updatedAt;

  factory QuotaInfo.fromJson(Map<String, dynamic> json) {
    return QuotaInfo(
      id: stringFrom(json['id']),
      poolId: stringFrom(json['pool_id']),
      quotaNo: stringFrom(json['quota_no']),
      participantId: stringFrom(json['participant_id']),
      state: stringFrom(json['state']),
      targetAmount: Money.fromJson(mapFrom(json['target_amount'])),
      paidAmount: Money.fromJson(mapFrom(json['paid_amount'])),
      installmentAmount: Money.fromJson(mapFrom(json['installment_amount'])),
      installmentCount: intFrom(json['installment_count']),
      targetPeriod: intFrom(json['target_period']),
      deliveryStrategy: stringFrom(json['delivery_strategy']),
      branchId: stringFrom(json['branch_id']),
      policyVersion: stringFrom(json['policy_version']),
      createdAt: dateFrom(json['created_at']),
      updatedAt: dateFrom(json['updated_at']),
    );
  }
}

class ScheduleInfo {
  const ScheduleInfo({
    required this.id,
    required this.quotaId,
    required this.periodNo,
    required this.dueOn,
    required this.amount,
    required this.status,
    required this.paidAt,
  });

  final String id;
  final String quotaId;
  final int periodNo;
  final String dueOn;
  final Money amount;
  final String status;
  final DateTime? paidAt;

  factory ScheduleInfo.fromJson(Map<String, dynamic> json) {
    return ScheduleInfo(
      id: stringFrom(json['id']),
      quotaId: stringFrom(json['quota_id']),
      periodNo: intFrom(json['period_no']),
      dueOn: stringFrom(json['due_on']),
      amount: Money.fromJson(mapFrom(json['amount'])),
      status: stringFrom(json['status']),
      paidAt: dateFrom(json['paid_at']),
    );
  }
}

class ExitInstallmentInfo {
  const ExitInstallmentInfo({
    required this.id,
    required this.exitId,
    required this.installmentNo,
    required this.amount,
    required this.dueOn,
    required this.status,
    required this.paidAt,
  });

  final String id;
  final String exitId;
  final int installmentNo;
  final Money amount;
  final String dueOn;
  final String status;
  final DateTime? paidAt;

  factory ExitInstallmentInfo.fromJson(Map<String, dynamic> json) {
    return ExitInstallmentInfo(
      id: stringFrom(json['id']),
      exitId: stringFrom(json['exit_id']),
      installmentNo: intFrom(json['installment_no']),
      amount: Money.fromJson(mapFrom(json['amount'])),
      dueOn: stringFrom(json['due_on']),
      status: stringFrom(json['status']),
      paidAt: dateFrom(json['paid_at']),
    );
  }
}

class QuotaExitInfo {
  const QuotaExitInfo({
    required this.id,
    required this.quotaId,
    required this.settlementMode,
    required this.installmentTrigger,
    required this.maxMonths,
    required this.principalBase,
    required this.withheldAmount,
    required this.settlementAmount,
    required this.paidAmount,
    required this.state,
    required this.policyVersion,
    required this.reasonCode,
    required this.installments,
    required this.createdAt,
    required this.updatedAt,
  });

  final String id;
  final String quotaId;
  final String settlementMode;
  final String installmentTrigger;
  final int maxMonths;
  final Money principalBase;
  final Money withheldAmount;
  final Money settlementAmount;
  final Money paidAmount;
  final String state;
  final String policyVersion;
  final String reasonCode;
  final List<ExitInstallmentInfo> installments;
  final DateTime? createdAt;
  final DateTime? updatedAt;

  factory QuotaExitInfo.fromJson(Map<String, dynamic> json) {
    return QuotaExitInfo(
      id: stringFrom(json['id']),
      quotaId: stringFrom(json['quota_id']),
      settlementMode: stringFrom(json['settlement_mode']),
      installmentTrigger: stringFrom(json['installment_trigger']),
      maxMonths: intFrom(json['max_months']),
      principalBase: Money.fromJson(mapFrom(json['principal_base'])),
      withheldAmount: Money.fromJson(mapFrom(json['withheld_amount'])),
      settlementAmount: Money.fromJson(mapFrom(json['settlement_amount'])),
      paidAmount: Money.fromJson(mapFrom(json['paid_amount'])),
      state: stringFrom(json['state']),
      policyVersion: stringFrom(json['policy_version']),
      reasonCode: stringFrom(json['reason_code']),
      installments: mapListFrom(json['installments'])
          .map(ExitInstallmentInfo.fromJson)
          .toList(growable: false),
      createdAt: dateFrom(json['created_at']),
      updatedAt: dateFrom(json['updated_at']),
    );
  }
}

class LotteryDrawEntryInfo {
  const LotteryDrawEntryInfo({
    required this.id,
    required this.quotaId,
    required this.position,
    required this.selected,
    required this.selectedRank,
  });

  final String id;
  final String quotaId;
  final int position;
  final bool selected;
  final int selectedRank;

  factory LotteryDrawEntryInfo.fromJson(Map<String, dynamic> json) {
    return LotteryDrawEntryInfo(
      id: stringFrom(json['id']),
      quotaId: stringFrom(json['quota_id']),
      position: intFrom(json['position']),
      selected: boolFrom(json['selected']),
      selectedRank: intFrom(json['selected_rank']),
    );
  }
}

class LotteryDrawInfo {
  const LotteryDrawInfo({
    required this.id,
    required this.poolId,
    required this.period,
    required this.drawNo,
    required this.algorithm,
    required this.policyVersion,
    required this.reasonCode,
    required this.drawnAt,
    required this.entries,
  });

  final String id;
  final String poolId;
  final int period;
  final int drawNo;
  final String algorithm;
  final String policyVersion;
  final String reasonCode;
  final DateTime? drawnAt;
  final List<LotteryDrawEntryInfo> entries;

  factory LotteryDrawInfo.fromJson(Map<String, dynamic> json) {
    return LotteryDrawInfo(
      id: stringFrom(json['id']),
      poolId: stringFrom(json['pool_id']),
      period: intFrom(json['period']),
      drawNo: intFrom(json['draw_no']),
      algorithm: stringFrom(json['algorithm']),
      policyVersion: stringFrom(json['policy_version']),
      reasonCode: stringFrom(json['reason_code']),
      drawnAt: dateFrom(json['drawn_at']),
      entries: mapListFrom(json['entries'])
          .map(LotteryDrawEntryInfo.fromJson)
          .toList(growable: false),
    );
  }
}

class ReserveInfo {
  const ReserveInfo({
    required this.id,
    required this.poolId,
    required this.currency,
    required this.scale,
    required this.targetAmount,
    required this.availableAmount,
    required this.policyVersion,
    required this.createdAt,
    required this.updatedAt,
  });

  final String id;
  final String poolId;
  final String currency;
  final int scale;
  final Money targetAmount;
  final Money availableAmount;
  final String policyVersion;
  final DateTime? createdAt;
  final DateTime? updatedAt;

  factory ReserveInfo.fromJson(Map<String, dynamic> json) {
    final currency = mapFrom(json['currency']);
    return ReserveInfo(
      id: stringFrom(json['id']),
      poolId: stringFrom(json['pool_id']),
      currency: stringFrom(currency['currency']),
      scale: intFrom(currency['scale']),
      targetAmount: Money.fromJson(mapFrom(json['target_amount'])),
      availableAmount: Money.fromJson(mapFrom(json['available_amount'])),
      policyVersion: stringFrom(json['policy_version']),
      createdAt: dateFrom(json['created_at']),
      updatedAt: dateFrom(json['updated_at']),
    );
  }
}

class BridgeTrancheInfo {
  const BridgeTrancheInfo({
    required this.id,
    required this.facilityId,
    required this.poolId,
    required this.principalAmount,
    required this.outstandingAmount,
    required this.state,
    required this.dueOn,
    required this.policyVersion,
    required this.reasonCode,
    required this.createdAt,
    required this.updatedAt,
  });

  final String id;
  final String facilityId;
  final String poolId;
  final Money principalAmount;
  final Money outstandingAmount;
  final String state;
  final String dueOn;
  final String policyVersion;
  final String reasonCode;
  final DateTime? createdAt;
  final DateTime? updatedAt;

  factory BridgeTrancheInfo.fromJson(Map<String, dynamic> json) {
    return BridgeTrancheInfo(
      id: stringFrom(json['id']),
      facilityId: stringFrom(json['facility_id']),
      poolId: stringFrom(json['pool_id']),
      principalAmount: Money.fromJson(mapFrom(json['principal_amount'])),
      outstandingAmount: Money.fromJson(mapFrom(json['outstanding_amount'])),
      state: stringFrom(json['state']),
      dueOn: stringFrom(json['due_on']),
      policyVersion: stringFrom(json['policy_version']),
      reasonCode: stringFrom(json['reason_code']),
      createdAt: dateFrom(json['created_at']),
      updatedAt: dateFrom(json['updated_at']),
    );
  }
}

class LiquidityPosition {
  const LiquidityPosition({
    required this.reserve,
    required this.bridgeTranches,
  });

  final ReserveInfo? reserve;
  final List<BridgeTrancheInfo> bridgeTranches;

  factory LiquidityPosition.fromJson(Map<String, dynamic> json) {
    final rawReserve = json['reserve'];
    return LiquidityPosition(
      reserve: rawReserve == null || rawReserve is! Map
          ? null
          : ReserveInfo.fromJson(mapFrom(rawReserve)),
      bridgeTranches: mapListFrom(json['bridge_tranches'])
          .map(BridgeTrancheInfo.fromJson)
          .toList(growable: false),
    );
  }
}

class ConservationReport {
  const ConservationReport({
    required this.poolId,
    required this.period,
    required this.currency,
    required this.scale,
    required this.openingCash,
    required this.cashIn,
    required this.reserveUsed,
    required this.bridgeDrawn,
    required this.exitsPaid,
    required this.payouts,
    required this.bridgeRepaid,
    required this.bridgeFeesPaid,
    required this.reserveRefilled,
    required this.closingCash,
    required this.difference,
    required this.balanced,
  });

  final String poolId;
  final int period;
  final String currency;
  final int scale;
  final int openingCash;
  final int cashIn;
  final int reserveUsed;
  final int bridgeDrawn;
  final int exitsPaid;
  final int payouts;
  final int bridgeRepaid;
  final int bridgeFeesPaid;
  final int reserveRefilled;
  final int closingCash;
  final int difference;
  final bool balanced;

  factory ConservationReport.fromJson(Map<String, dynamic> json) {
    final currency = mapFrom(json['currency']);
    return ConservationReport(
      poolId: stringFrom(json['pool_id']),
      period: intFrom(json['period']),
      currency: stringFrom(currency['currency']),
      scale: intFrom(currency['scale']),
      openingCash: intFrom(json['opening_cash']),
      cashIn: intFrom(json['cash_in']),
      reserveUsed: intFrom(json['reserve_used']),
      bridgeDrawn: intFrom(json['bridge_drawn']),
      exitsPaid: intFrom(json['exits_paid']),
      payouts: intFrom(json['payouts']),
      bridgeRepaid: intFrom(json['bridge_repaid']),
      bridgeFeesPaid: intFrom(json['bridge_fees_paid']),
      reserveRefilled: intFrom(json['reserve_refilled']),
      closingCash: intFrom(json['closing_cash']),
      difference: intFrom(json['difference']),
      balanced: boolFrom(json['balanced']),
    );
  }
}

class ClosePeriodResult {
  const ClosePeriodResult({
    required this.poolId,
    required this.period,
    required this.currency,
    required this.scale,
    required this.policyVersion,
    required this.reserveUsed,
    required this.reserveRefilled,
    required this.bridgeDrawn,
    required this.bridgeRepaid,
    required this.bridgeFeesPaid,
    required this.payouts,
    required this.closingCash,
    required this.fundedAllocationIds,
    required this.rebalancedAllocationIds,
    required this.slippedAllocationIds,
    required this.heldAllocationIds,
    required this.slipEventIds,
    required this.bridgeTrancheIds,
    required this.conservation,
  });

  final String poolId;
  final int period;
  final String currency;
  final int scale;
  final String policyVersion;
  final int reserveUsed;
  final int reserveRefilled;
  final int bridgeDrawn;
  final int bridgeRepaid;
  final int bridgeFeesPaid;
  final int payouts;
  final int closingCash;
  final List<String> fundedAllocationIds;
  final List<String> rebalancedAllocationIds;
  final List<String> slippedAllocationIds;
  final List<String> heldAllocationIds;
  final List<String> slipEventIds;
  final List<String> bridgeTrancheIds;
  final ConservationReport? conservation;

  factory ClosePeriodResult.fromJson(Map<String, dynamic> json) {
    final currency = mapFrom(json['currency']);
    final rawConservation = json['conservation'];
    return ClosePeriodResult(
      poolId: stringFrom(json['pool_id']),
      period: intFrom(json['period']),
      currency: stringFrom(currency['currency']),
      scale: intFrom(currency['scale']),
      policyVersion: stringFrom(json['policy_version']),
      reserveUsed: intFrom(json['reserve_used']),
      reserveRefilled: intFrom(json['reserve_refilled']),
      bridgeDrawn: intFrom(json['bridge_drawn']),
      bridgeRepaid: intFrom(json['bridge_repaid']),
      bridgeFeesPaid: intFrom(json['bridge_fees_paid']),
      payouts: intFrom(json['payouts']),
      closingCash: intFrom(json['closing_cash']),
      fundedAllocationIds: stringListFrom(json['funded_allocation_ids']),
      rebalancedAllocationIds: stringListFrom(
        json['rebalanced_allocation_ids'],
      ),
      slippedAllocationIds: stringListFrom(json['slipped_allocation_ids']),
      heldAllocationIds: stringListFrom(json['held_allocation_ids']),
      slipEventIds: stringListFrom(json['slip_event_ids']),
      bridgeTrancheIds: stringListFrom(json['bridge_tranche_ids']),
      conservation: rawConservation == null || rawConservation is! Map
          ? null
          : ConservationReport.fromJson(mapFrom(rawConservation)),
    );
  }
}

class CollateralInfo {
  const CollateralInfo({
    required this.id,
    required this.quotaId,
    required this.participantId,
    required this.collateralType,
    required this.description,
    required this.appraisedValue,
    required this.state,
    required this.policyVersion,
    required this.branchId,
    required this.createdAt,
    required this.updatedAt,
  });

  final String id;
  final String quotaId;
  final String participantId;
  final String collateralType;
  final String description;
  final Money appraisedValue;
  final String state;
  final String policyVersion;
  final String branchId;
  final DateTime? createdAt;
  final DateTime? updatedAt;

  factory CollateralInfo.fromJson(Map<String, dynamic> json) {
    return CollateralInfo(
      id: stringFrom(json['id']),
      quotaId: stringFrom(json['quota_id']),
      participantId: stringFrom(json['participant_id']),
      collateralType: stringFrom(json['collateral_type']),
      description: stringFrom(json['description']),
      appraisedValue: Money.fromJson(mapFrom(json['appraised_value'])),
      state: stringFrom(json['state']),
      policyVersion: stringFrom(json['policy_version']),
      branchId: stringFrom(json['branch_id']),
      createdAt: dateFrom(json['created_at']),
      updatedAt: dateFrom(json['updated_at']),
    );
  }
}

class CollateralValuationInfo {
  const CollateralValuationInfo({
    required this.id,
    required this.collateralId,
    required this.appraisedValue,
    required this.source,
    required this.valuedAt,
    required this.createdAt,
  });

  final String id;
  final String collateralId;
  final Money appraisedValue;
  final String source;
  final DateTime? valuedAt;
  final DateTime? createdAt;

  factory CollateralValuationInfo.fromJson(Map<String, dynamic> json) {
    return CollateralValuationInfo(
      id: stringFrom(json['id']),
      collateralId: stringFrom(json['collateral_id']),
      appraisedValue: Money.fromJson(mapFrom(json['appraised_value'])),
      source: stringFrom(json['source']),
      valuedAt: dateFrom(json['valued_at']),
      createdAt: dateFrom(json['created_at']),
    );
  }
}

class CollateralDetail {
  const CollateralDetail({required this.collateral, required this.valuations});

  final CollateralInfo collateral;
  final List<CollateralValuationInfo> valuations;

  factory CollateralDetail.fromJson(Map<String, dynamic> json) {
    return CollateralDetail(
      collateral: CollateralInfo.fromJson(mapFrom(json['collateral'])),
      valuations: mapListFrom(json['valuations'])
          .map(CollateralValuationInfo.fromJson)
          .toList(growable: false),
    );
  }
}

class LienInfo {
  const LienInfo({
    required this.id,
    required this.collateralId,
    required this.poolId,
    required this.priority,
    required this.amount,
    required this.status,
    required this.createdAt,
    required this.releasedAt,
  });

  final String id;
  final String collateralId;
  final String poolId;
  final int priority;
  final Money amount;
  final String status;
  final DateTime? createdAt;
  final DateTime? releasedAt;

  factory LienInfo.fromJson(Map<String, dynamic> json) {
    return LienInfo(
      id: stringFrom(json['id']),
      collateralId: stringFrom(json['collateral_id']),
      poolId: stringFrom(json['pool_id']),
      priority: intFrom(json['priority']),
      amount: Money.fromJson(mapFrom(json['amount'])),
      status: stringFrom(json['status']),
      createdAt: dateFrom(json['created_at']),
      releasedAt: dateFrom(json['released_at']),
    );
  }
}

class CollateralActionInfo {
  const CollateralActionInfo({
    required this.id,
    required this.defaultId,
    required this.actionType,
    required this.status,
    required this.note,
    required this.actorRef,
    required this.policyVersion,
    required this.reasonCode,
    required this.createdAt,
    required this.performedAt,
  });

  final String id;
  final String defaultId;
  final String actionType;
  final String status;
  final String note;
  final String actorRef;
  final String policyVersion;
  final String reasonCode;
  final DateTime? createdAt;
  final DateTime? performedAt;

  factory CollateralActionInfo.fromJson(Map<String, dynamic> json) {
    return CollateralActionInfo(
      id: stringFrom(json['id']),
      defaultId: stringFrom(json['default_id']),
      actionType: stringFrom(json['action_type']),
      status: stringFrom(json['status']),
      note: stringFrom(json['note']),
      actorRef: stringFrom(json['actor_ref']),
      policyVersion: stringFrom(json['policy_version']),
      reasonCode: stringFrom(json['reason_code']),
      createdAt: dateFrom(json['created_at']),
      performedAt: dateFrom(json['performed_at']),
    );
  }
}

class CollateralDefaultInfo {
  const CollateralDefaultInfo({
    required this.id,
    required this.quotaId,
    required this.collateralId,
    required this.state,
    required this.missedAmount,
    required this.policyVersion,
    required this.reasonCode,
    required this.openedAt,
    required this.resolvedAt,
    required this.actions,
  });

  final String id;
  final String quotaId;
  final String collateralId;
  final String state;
  final Money missedAmount;
  final String policyVersion;
  final String reasonCode;
  final DateTime? openedAt;
  final DateTime? resolvedAt;
  final List<CollateralActionInfo> actions;

  factory CollateralDefaultInfo.fromJson(Map<String, dynamic> json) {
    return CollateralDefaultInfo(
      id: stringFrom(json['id']),
      quotaId: stringFrom(json['quota_id']),
      collateralId: stringFrom(json['collateral_id']),
      state: stringFrom(json['state']),
      missedAmount: Money.fromJson(mapFrom(json['missed_amount'])),
      policyVersion: stringFrom(json['policy_version']),
      reasonCode: stringFrom(json['reason_code']),
      openedAt: dateFrom(json['opened_at']),
      resolvedAt: dateFrom(json['resolved_at']),
      actions: mapListFrom(json['actions'])
          .map(CollateralActionInfo.fromJson)
          .toList(growable: false),
    );
  }
}

class ClockInfo {
  const ClockInfo({
    required this.nowAt,
    required this.tick,
    required this.updatedAt,
  });

  final DateTime? nowAt;
  final int tick;
  final DateTime? updatedAt;

  factory ClockInfo.fromJson(Map<String, dynamic> json) {
    return ClockInfo(
      nowAt: dateFrom(json['now_at']),
      tick: intFrom(json['tick']),
      updatedAt: dateFrom(json['updated_at']),
    );
  }
}

class SimRunInfo {
  const SimRunInfo({
    required this.id,
    required this.name,
    required this.seed,
    required this.scenario,
    required this.status,
    required this.clockAt,
    required this.invariantReport,
    required this.startedAt,
    required this.finishedAt,
    required this.createdAt,
    required this.updatedAt,
  });

  final String id;
  final String name;
  final int seed;
  final String scenario;
  final String status;
  final DateTime? clockAt;
  final String invariantReport;
  final DateTime? startedAt;
  final DateTime? finishedAt;
  final DateTime? createdAt;
  final DateTime? updatedAt;

  factory SimRunInfo.fromJson(Map<String, dynamic> json) {
    return SimRunInfo(
      id: stringFrom(json['id']),
      name: stringFrom(json['name']),
      seed: intFrom(json['seed']),
      scenario: stringFrom(json['scenario']),
      status: stringFrom(json['status']),
      clockAt: dateFrom(json['clock_at']),
      invariantReport: stringFrom(json['invariant_report']),
      startedAt: dateFrom(json['started_at']),
      finishedAt: dateFrom(json['finished_at']),
      createdAt: dateFrom(json['created_at']),
      updatedAt: dateFrom(json['updated_at']),
    );
  }
}

class LedgerAccountInfo {
  const LedgerAccountInfo({
    required this.id,
    required this.code,
    required this.name,
    required this.accountType,
    required this.normalBalance,
    required this.isSystem,
    required this.createdAt,
  });

  final String id;
  final String code;
  final String name;
  final String accountType;
  final String normalBalance;
  final bool isSystem;
  final DateTime? createdAt;

  factory LedgerAccountInfo.fromJson(Map<String, dynamic> json) {
    return LedgerAccountInfo(
      id: stringFrom(json['id']),
      code: stringFrom(json['code']),
      name: stringFrom(json['name']),
      accountType: stringFrom(json['account_type']),
      normalBalance: stringFrom(json['normal_balance']),
      isSystem: boolFrom(json['is_system']),
      createdAt: dateFrom(json['created_at']),
    );
  }
}

class LedgerEntryInfo {
  const LedgerEntryInfo({
    required this.id,
    required this.accountId,
    required this.accountCode,
    required this.entryNo,
    required this.debit,
    required this.credit,
  });

  final String id;
  final String accountId;
  final String accountCode;
  final int entryNo;
  final int debit;
  final int credit;

  factory LedgerEntryInfo.fromJson(Map<String, dynamic> json) {
    return LedgerEntryInfo(
      id: stringFrom(json['id']),
      accountId: stringFrom(json['account_id']),
      accountCode: stringFrom(json['account_code']),
      entryNo: intFrom(json['entry_no']),
      debit: intFrom(json['debit']),
      credit: intFrom(json['credit']),
    );
  }
}

class LedgerTransactionInfo {
  const LedgerTransactionInfo({
    required this.id,
    required this.reference,
    required this.description,
    required this.currency,
    required this.scale,
    required this.reasonCode,
    required this.policyVersion,
    required this.occurredAt,
    required this.createdAt,
    required this.entries,
  });

  final String id;
  final String reference;
  final String description;
  final String currency;
  final int scale;
  final String reasonCode;
  final String policyVersion;
  final DateTime? occurredAt;
  final DateTime? createdAt;
  final List<LedgerEntryInfo> entries;

  factory LedgerTransactionInfo.fromJson(Map<String, dynamic> json) {
    final currency = mapFrom(json['currency']);
    return LedgerTransactionInfo(
      id: stringFrom(json['id']),
      reference: stringFrom(json['reference']),
      description: stringFrom(json['description']),
      currency: stringFrom(currency['currency']),
      scale: intFrom(currency['scale']),
      reasonCode: stringFrom(json['reason_code']),
      policyVersion: stringFrom(json['policy_version']),
      occurredAt: dateFrom(json['occurred_at']),
      createdAt: dateFrom(json['created_at']),
      entries: mapListFrom(json['entries'])
          .map(LedgerEntryInfo.fromJson)
          .toList(growable: false),
    );
  }
}

class OutboxEventInfo {
  const OutboxEventInfo({
    required this.id,
    required this.eventId,
    required this.aggregateType,
    required this.aggregateId,
    required this.eventType,
    required this.dedupeKey,
    required this.payload,
    required this.status,
    required this.attempts,
    required this.availableAt,
    required this.claimedBy,
    required this.claimedUntil,
    required this.lastAttemptAt,
    required this.publishedAt,
    required this.lastError,
    required this.createdAt,
  });

  final int id;
  final String eventId;
  final String aggregateType;
  final String aggregateId;
  final String eventType;
  final String dedupeKey;
  final String payload;
  final String status;
  final int attempts;
  final DateTime? availableAt;
  final String claimedBy;
  final DateTime? claimedUntil;
  final DateTime? lastAttemptAt;
  final DateTime? publishedAt;
  final String lastError;
  final DateTime? createdAt;

  factory OutboxEventInfo.fromJson(Map<String, dynamic> json) {
    return OutboxEventInfo(
      id: intFrom(json['id']),
      eventId: stringFrom(json['event_id']),
      aggregateType: stringFrom(json['aggregate_type']),
      aggregateId: stringFrom(json['aggregate_id']),
      eventType: stringFrom(json['event_type']),
      dedupeKey: stringFrom(json['dedupe_key']),
      payload: stringFrom(json['payload']),
      status: stringFrom(json['status']),
      attempts: intFrom(json['attempts']),
      availableAt: dateFrom(json['available_at']),
      claimedBy: stringFrom(json['claimed_by']),
      claimedUntil: dateFrom(json['claimed_until']),
      lastAttemptAt: dateFrom(json['last_attempt_at']),
      publishedAt: dateFrom(json['published_at']),
      lastError: stringFrom(json['last_error']),
      createdAt: dateFrom(json['created_at']),
    );
  }
}

class BridgeFacilityInfo {
  const BridgeFacilityInfo({
    required this.id,
    required this.code,
    required this.providerName,
    required this.capAmount,
    required this.feeBps,
    required this.status,
    required this.policyVersion,
  });

  final String id;
  final String code;
  final String providerName;
  final Money capAmount;
  final int feeBps;
  final String status;
  final String policyVersion;

  factory BridgeFacilityInfo.fromJson(Map<String, dynamic> json) {
    return BridgeFacilityInfo(
      id: stringFrom(json['id']),
      code: stringFrom(json['code']),
      providerName: stringFrom(json['provider_name']),
      capAmount: Money.fromJson(mapFrom(json['cap_amount'])),
      feeBps: intFrom(json['fee_bps']),
      status: stringFrom(json['status']),
      policyVersion: stringFrom(json['policy_version']),
    );
  }
}

class PoolAllocationInfo {
  const PoolAllocationInfo({
    required this.id,
    required this.quotaId,
    required this.poolId,
    required this.period,
    required this.amount,
    required this.state,
    required this.policyVersion,
    required this.reasonCode,
    required this.drawEntryId,
  });

  final String id;
  final String quotaId;
  final String poolId;
  final int period;
  final Money amount;
  final String state;
  final String policyVersion;
  final String reasonCode;
  final String drawEntryId;

  factory PoolAllocationInfo.fromJson(Map<String, dynamic> json) {
    final plan = mapFrom(json['plan']);
    return PoolAllocationInfo(
      id: stringFrom(json['id']),
      quotaId: stringFrom(json['quota_id']),
      poolId: stringFrom(json['pool_id']),
      period: intFrom(plan['period']),
      amount: Money.fromJson(mapFrom(plan['amount'])),
      state: stringFrom(json['state']),
      policyVersion: stringFrom(plan['policy_version']),
      reasonCode: stringFrom(json['reason_code']),
      drawEntryId: stringFrom(json['draw_entry_id']),
    );
  }
}

class QuotaPaymentInfo {
  const QuotaPaymentInfo({
    required this.id,
    required this.quotaId,
    required this.scheduleId,
    required this.periodNo,
    required this.amount,
    required this.paidAt,
    required this.policyVersion,
    required this.reasonCode,
    required this.reference,
    required this.ledgerTransactionId,
    required this.createdAt,
  });

  final String id;
  final String quotaId;
  final String scheduleId;
  final int periodNo;
  final Money amount;
  final DateTime? paidAt;
  final String policyVersion;
  final String reasonCode;
  final String reference;
  final String ledgerTransactionId;
  final DateTime? createdAt;

  factory QuotaPaymentInfo.fromJson(Map<String, dynamic> json) {
    return QuotaPaymentInfo(
      id: stringFrom(json['id']),
      quotaId: stringFrom(json['quota_id']),
      scheduleId: stringFrom(json['schedule_id']),
      periodNo: intFrom(json['period_no']),
      amount: Money.fromJson(mapFrom(json['amount'])),
      paidAt: dateFrom(json['paid_at']),
      policyVersion: stringFrom(json['policy_version']),
      reasonCode: stringFrom(json['reason_code']),
      reference: stringFrom(json['reference']),
      ledgerTransactionId: stringFrom(json['ledger_transaction_id']),
      createdAt: dateFrom(json['created_at']),
    );
  }
}

class QuotaPaymentResult {
  const QuotaPaymentResult({
    required this.payment,
    required this.quota,
    required this.schedule,
  });

  final QuotaPaymentInfo payment;
  final QuotaInfo quota;
  final ScheduleInfo schedule;

  factory QuotaPaymentResult.fromJson(Map<String, dynamic> json) {
    return QuotaPaymentResult(
      payment: QuotaPaymentInfo.fromJson(mapFrom(json['payment'])),
      quota: QuotaInfo.fromJson(mapFrom(json['quota'])),
      schedule: ScheduleInfo.fromJson(mapFrom(json['schedule'])),
    );
  }
}

class QuotaRevisionInfo {
  const QuotaRevisionInfo({
    required this.id,
    required this.quotaId,
    required this.effectivePeriod,
    required this.oldTargetAmount,
    required this.newTargetAmount,
    required this.oldInstallmentAmount,
    required this.newInstallmentAmount,
    required this.oldTermMonths,
    required this.newTermMonths,
    required this.policyVersion,
    required this.reasonCode,
    required this.createdAt,
  });

  final String id;
  final String quotaId;
  final int effectivePeriod;
  final Money oldTargetAmount;
  final Money newTargetAmount;
  final Money oldInstallmentAmount;
  final Money newInstallmentAmount;
  final int oldTermMonths;
  final int newTermMonths;
  final String policyVersion;
  final String reasonCode;
  final DateTime? createdAt;

  factory QuotaRevisionInfo.fromJson(Map<String, dynamic> json) {
    return QuotaRevisionInfo(
      id: stringFrom(json['id']),
      quotaId: stringFrom(json['quota_id']),
      effectivePeriod: intFrom(json['effective_period']),
      oldTargetAmount: Money.fromJson(mapFrom(json['old_target_amount'])),
      newTargetAmount: Money.fromJson(mapFrom(json['new_target_amount'])),
      oldInstallmentAmount: Money.fromJson(
        mapFrom(json['old_installment_amount']),
      ),
      newInstallmentAmount: Money.fromJson(
        mapFrom(json['new_installment_amount']),
      ),
      oldTermMonths: intFrom(json['old_term_months']),
      newTermMonths: intFrom(json['new_term_months']),
      policyVersion: stringFrom(json['policy_version']),
      reasonCode: stringFrom(json['reason_code']),
      createdAt: dateFrom(json['created_at']),
    );
  }
}

class QuotaRevisionResult {
  const QuotaRevisionResult({required this.revision, required this.quota});

  final QuotaRevisionInfo revision;
  final QuotaInfo quota;

  factory QuotaRevisionResult.fromJson(Map<String, dynamic> json) {
    return QuotaRevisionResult(
      revision: QuotaRevisionInfo.fromJson(mapFrom(json['revision'])),
      quota: QuotaInfo.fromJson(mapFrom(json['quota'])),
    );
  }
}

class QuotaTransferInfo {
  const QuotaTransferInfo({
    required this.id,
    required this.quotaId,
    required this.fromParticipantId,
    required this.toParticipantId,
    required this.transferFee,
    required this.feePayer,
    required this.state,
    required this.policyVersion,
    required this.reasonCode,
    required this.createdAt,
    required this.completedAt,
  });

  final String id;
  final String quotaId;
  final String fromParticipantId;
  final String toParticipantId;
  final Money transferFee;
  final String feePayer;
  final String state;
  final String policyVersion;
  final String reasonCode;
  final DateTime? createdAt;
  final DateTime? completedAt;

  factory QuotaTransferInfo.fromJson(Map<String, dynamic> json) {
    return QuotaTransferInfo(
      id: stringFrom(json['id']),
      quotaId: stringFrom(json['quota_id']),
      fromParticipantId: stringFrom(json['from_participant_id']),
      toParticipantId: stringFrom(json['to_participant_id']),
      transferFee: Money.fromJson(mapFrom(json['transfer_fee'])),
      feePayer: stringFrom(json['fee_payer']),
      state: stringFrom(json['state']),
      policyVersion: stringFrom(json['policy_version']),
      reasonCode: stringFrom(json['reason_code']),
      createdAt: dateFrom(json['created_at']),
      completedAt: dateFrom(json['completed_at']),
    );
  }
}

class QuotaTransferResult {
  const QuotaTransferResult({required this.transfer, required this.quota});

  final QuotaTransferInfo transfer;
  final QuotaInfo quota;

  factory QuotaTransferResult.fromJson(Map<String, dynamic> json) {
    return QuotaTransferResult(
      transfer: QuotaTransferInfo.fromJson(mapFrom(json['transfer'])),
      quota: QuotaInfo.fromJson(mapFrom(json['quota'])),
    );
  }
}

class AuditLogInfo {
  const AuditLogInfo({
    required this.id,
    required this.actorRef,
    required this.action,
    required this.entityType,
    required this.entityId,
    required this.policyVersion,
    required this.reasonCode,
    required this.metadata,
    required this.createdAt,
  });

  final int id;
  final String actorRef;
  final String action;
  final String entityType;
  final String entityId;
  final String policyVersion;
  final String reasonCode;
  final String metadata;
  final DateTime? createdAt;

  factory AuditLogInfo.fromJson(Map<String, dynamic> json) {
    return AuditLogInfo(
      id: intFrom(json['id']),
      actorRef: stringFrom(json['actor_ref']),
      action: stringFrom(json['action']),
      entityType: stringFrom(json['entity_type']),
      entityId: stringFrom(json['entity_id']),
      policyVersion: stringFrom(json['policy_version']),
      reasonCode: stringFrom(json['reason_code']),
      metadata: stringFrom(json['metadata']),
      createdAt: dateFrom(json['created_at']),
    );
  }
}

class EvalTraceInfo {
  const EvalTraceInfo({
    required this.id,
    required this.policyKey,
    required this.policyVersion,
    required this.reasonCode,
    required this.inputDigest,
    required this.inputSummary,
    required this.result,
    required this.durationUs,
    required this.snapshotId,
    required this.createdAt,
  });

  final String id;
  final String policyKey;
  final int policyVersion;
  final String reasonCode;
  final String inputDigest;
  final String inputSummary;
  final String result;
  final int durationUs;
  final String snapshotId;
  final DateTime? createdAt;

  String get policyLabel => '$policyKey@$policyVersion';

  factory EvalTraceInfo.fromJson(Map<String, dynamic> json) {
    return EvalTraceInfo(
      id: stringFrom(json['id']),
      policyKey: stringFrom(json['policy_key']),
      policyVersion: intFrom(json['policy_version']),
      reasonCode: stringFrom(json['reason_code']),
      inputDigest: stringFrom(json['input_digest']),
      inputSummary: stringFrom(json['input_summary']),
      result: stringFrom(json['result']),
      durationUs: intFrom(json['duration_us']),
      snapshotId: stringFrom(json['snapshot_id']),
      createdAt: dateFrom(json['created_at']),
    );
  }
}

class CampaignInfo {
  const CampaignInfo({
    required this.id,
    required this.code,
    required this.name,
    required this.description,
    required this.productType,
    required this.status,
    required this.currency,
    required this.scale,
    required this.termMonths,
    required this.installmentAmount,
    required this.targetAmount,
    required this.targetPeriod,
    required this.deliveryStrategy,
    required this.splitCount,
    required this.earlyExitAllowed,
    required this.transferAllowed,
    required this.revisionAllowed,
    required this.reserveTarget,
    required this.bridgeCap,
    required this.bridgeFeeBps,
    required this.policyVersion,
    required this.createdAt,
    required this.updatedAt,
  });

  final String id;
  final String code;
  final String name;
  final String description;
  final String productType;
  final String status;
  final String currency;
  final int scale;
  final int termMonths;
  final Money installmentAmount;
  final Money targetAmount;
  final int targetPeriod;
  final String deliveryStrategy;
  final int splitCount;
  final bool earlyExitAllowed;
  final bool transferAllowed;
  final bool revisionAllowed;
  final Money reserveTarget;
  final Money bridgeCap;
  final int bridgeFeeBps;
  final String policyVersion;
  final DateTime? createdAt;
  final DateTime? updatedAt;

  factory CampaignInfo.fromJson(Map<String, dynamic> json) {
    final currency = mapFrom(json['currency']);
    return CampaignInfo(
      id: stringFrom(json['id']),
      code: stringFrom(json['code']),
      name: stringFrom(json['name']),
      description: stringFrom(json['description']),
      productType: stringFrom(json['product_type']),
      status: stringFrom(json['status']),
      currency: stringFrom(currency['currency']),
      scale: intFrom(currency['scale']),
      termMonths: intFrom(json['term_months']),
      installmentAmount: Money.fromJson(mapFrom(json['installment_amount'])),
      targetAmount: Money.fromJson(mapFrom(json['target_amount'])),
      targetPeriod: intFrom(json['target_period']),
      deliveryStrategy: stringFrom(json['delivery_strategy']),
      splitCount: intFrom(json['split_count']),
      earlyExitAllowed: boolFrom(json['early_exit_allowed']),
      transferAllowed: boolFrom(json['transfer_allowed']),
      revisionAllowed: boolFrom(json['revision_allowed']),
      reserveTarget: Money.fromJson(mapFrom(json['reserve_target'])),
      bridgeCap: Money.fromJson(mapFrom(json['bridge_cap'])),
      bridgeFeeBps: intFrom(json['bridge_fee_bps']),
      policyVersion: stringFrom(json['policy_version']),
      createdAt: dateFrom(json['created_at']),
      updatedAt: dateFrom(json['updated_at']),
    );
  }
}

class CampaignStudioPeriodInfo {
  const CampaignStudioPeriodInfo({
    required this.period,
    required this.payments,
    required this.delayedPayments,
    required this.openingCash,
    required this.cashIn,
    required this.exitsPaid,
    required this.reserveUsed,
    required this.reserveRefilled,
    required this.bridgeDrawn,
    required this.bridgeRepaid,
    required this.bridgeFeesPaid,
    required this.payouts,
    required this.closingCash,
    required this.fundedAllocations,
    required this.slippedAllocations,
    required this.heldAllocations,
    required this.conservationBalanced,
    required this.ledgerBalanced,
    required this.idempotencyVerified,
  });

  final int period;
  final int payments;
  final int delayedPayments;
  final int openingCash;
  final int cashIn;
  final int exitsPaid;
  final int reserveUsed;
  final int reserveRefilled;
  final int bridgeDrawn;
  final int bridgeRepaid;
  final int bridgeFeesPaid;
  final int payouts;
  final int closingCash;
  final int fundedAllocations;
  final int slippedAllocations;
  final int heldAllocations;
  final bool conservationBalanced;
  final bool ledgerBalanced;
  final bool idempotencyVerified;

  bool get allInvariantsPassed =>
      conservationBalanced && ledgerBalanced && idempotencyVerified;

  factory CampaignStudioPeriodInfo.fromJson(Map<String, dynamic> json) {
    return CampaignStudioPeriodInfo(
      period: intFrom(json['period']),
      payments: intFrom(json['payments']),
      delayedPayments: intFrom(json['delayed_payments']),
      openingCash: intFrom(json['opening_cash']),
      cashIn: intFrom(json['cash_in']),
      exitsPaid: intFrom(json['exits_paid']),
      reserveUsed: intFrom(json['reserve_used']),
      reserveRefilled: intFrom(json['reserve_refilled']),
      bridgeDrawn: intFrom(json['bridge_drawn']),
      bridgeRepaid: intFrom(json['bridge_repaid']),
      bridgeFeesPaid: intFrom(json['bridge_fees_paid']),
      payouts: intFrom(json['payouts']),
      closingCash: intFrom(json['closing_cash']),
      fundedAllocations: intFrom(json['funded_allocations']),
      slippedAllocations: intFrom(json['slipped_allocations']),
      heldAllocations: intFrom(json['held_allocations']),
      conservationBalanced: boolFrom(json['conservation_balanced']),
      ledgerBalanced: boolFrom(json['ledger_balanced']),
      idempotencyVerified: boolFrom(json['idempotency_verified']),
    );
  }
}

class CampaignStudioTotalsInfo {
  const CampaignStudioTotalsInfo({
    required this.payments,
    required this.delayedPayments,
    required this.earlyExits,
    required this.transfers,
    required this.revisions,
    required this.draws,
    required this.allocations,
    required this.cashIn,
    required this.exitsPaid,
    required this.reserveUsed,
    required this.reserveRefilled,
    required this.bridgeDrawn,
    required this.bridgeRepaid,
    required this.bridgeFeesPaid,
    required this.payouts,
  });

  final int payments;
  final int delayedPayments;
  final int earlyExits;
  final int transfers;
  final int revisions;
  final int draws;
  final int allocations;
  final int cashIn;
  final int exitsPaid;
  final int reserveUsed;
  final int reserveRefilled;
  final int bridgeDrawn;
  final int bridgeRepaid;
  final int bridgeFeesPaid;
  final int payouts;

  factory CampaignStudioTotalsInfo.fromJson(Map<String, dynamic> json) {
    return CampaignStudioTotalsInfo(
      payments: intFrom(json['payments']),
      delayedPayments: intFrom(json['delayed_payments']),
      earlyExits: intFrom(json['early_exits']),
      transfers: intFrom(json['transfers']),
      revisions: intFrom(json['revisions']),
      draws: intFrom(json['draws']),
      allocations: intFrom(json['allocations']),
      cashIn: intFrom(json['cash_in']),
      exitsPaid: intFrom(json['exits_paid']),
      reserveUsed: intFrom(json['reserve_used']),
      reserveRefilled: intFrom(json['reserve_refilled']),
      bridgeDrawn: intFrom(json['bridge_drawn']),
      bridgeRepaid: intFrom(json['bridge_repaid']),
      bridgeFeesPaid: intFrom(json['bridge_fees_paid']),
      payouts: intFrom(json['payouts']),
    );
  }
}

class CampaignStudioReportInfo {
  const CampaignStudioReportInfo({
    required this.scenario,
    required this.campaignCode,
    required this.campaignName,
    required this.productType,
    required this.currency,
    required this.scale,
    required this.seed,
    required this.periods,
    required this.periodResults,
    required this.totals,
    required this.fingerprint,
    required this.simRunId,
  });

  final String scenario;
  final String campaignCode;
  final String campaignName;
  final String productType;
  final String currency;
  final int scale;
  final int seed;
  final int periods;
  final List<CampaignStudioPeriodInfo> periodResults;
  final CampaignStudioTotalsInfo totals;
  final String fingerprint;
  final String simRunId;

  factory CampaignStudioReportInfo.fromJson(Map<String, dynamic> json) {
    final totals = mapFrom(json['totals']);
    final currencyText = stringFrom(json['currency']);
    final currency = currencyText.isEmpty ? 'TRY' : currencyText;
    final scale = json['scale'] == null ? 2 : intFrom(json['scale']);
    return CampaignStudioReportInfo(
      scenario: stringFrom(json['scenario']),
      campaignCode: stringFrom(json['campaign_code']),
      campaignName: stringFrom(json['campaign_name']),
      productType: stringFrom(json['product_type']),
      currency: currency,
      scale: scale,
      seed: intFrom(json['seed']),
      periods: intFrom(json['periods']),
      periodResults: mapListFrom(json['period_results'])
          .map(CampaignStudioPeriodInfo.fromJson)
          .toList(growable: false),
      totals: CampaignStudioTotalsInfo.fromJson(totals),
      fingerprint: stringFrom(json['fingerprint']),
      simRunId: stringFrom(json['sim_run_id']),
    );
  }
}

class CampaignStudioResultInfo {
  const CampaignStudioResultInfo({
    required this.campaignId,
    required this.campaignCode,
    required this.campaignName,
    required this.scenario,
    required this.passed,
    required this.fingerprint,
    required this.reportJson,
    required this.error,
  });

  final String campaignId;
  final String campaignCode;
  final String campaignName;
  final String scenario;
  final bool passed;
  final String fingerprint;
  final String reportJson;
  final String error;

  CampaignStudioReportInfo? get report {
    if (reportJson.trim().isEmpty) return null;
    try {
      final decoded = mapFrom(jsonDecode(reportJson));
      if (decoded.isEmpty) return null;
      return CampaignStudioReportInfo.fromJson(decoded);
    } on FormatException {
      return null;
    }
  }

  factory CampaignStudioResultInfo.fromJson(Map<String, dynamic> json) {
    return CampaignStudioResultInfo(
      campaignId: stringFrom(json['campaign_id']),
      campaignCode: stringFrom(json['campaign_code']),
      campaignName: stringFrom(json['campaign_name']),
      scenario: stringFrom(json['scenario']),
      passed: boolFrom(json['passed']),
      fingerprint: stringFrom(json['fingerprint']),
      reportJson: stringFrom(json['report_json']),
      error: stringFrom(json['error']),
    );
  }
}
