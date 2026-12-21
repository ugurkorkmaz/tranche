import 'dart:convert';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

const Map<String, String> _enumLabels = <String, String>{
  // Pool
  'POOL_STATUS_DRAFT': 'Taslak',
  'POOL_STATUS_ACTIVE': 'Aktif',
  'POOL_STATUS_CLOSED': 'Kapalı',
  // Campaigns
  'CAMPAIGN_STATUS_DRAFT': 'Taslak',
  'CAMPAIGN_STATUS_ACTIVE': 'Aktif',
  'CAMPAIGN_STATUS_ARCHIVED': 'Arşivlendi',
  // Delivery strategies
  'DELIVERY_STRATEGY_LOTTERY': 'Kura',
  'DELIVERY_STRATEGY_SEQUENTIAL': 'Sıralı',
  'DELIVERY_STRATEGY_ACCELERATED': 'Koşullu erken teslimat',
  'DELIVERY_STRATEGY_SPLIT': 'Parçalı teslimat',
  'DELIVERY_STRATEGY_REVISED': 'Revizyonlu',
  // Quota states
  'QUOTA_STATE_PENDING': 'Onay bekliyor',
  'QUOTA_STATE_ACTIVE': 'Aktif',
  'QUOTA_STATE_DELINQUENT': 'Gecikmiş',
  'QUOTA_STATE_ELIGIBLE': 'Teslimata uygun',
  'QUOTA_STATE_SCHEDULED': 'Teslimat planlandı',
  'QUOTA_STATE_DELIVERED': 'Teslim edildi',
  'QUOTA_STATE_RESCHEDULED': 'Ertelendi',
  'QUOTA_STATE_EARLY_EXIT_SETTLED': 'Erken çıkışla kapandı',
  'QUOTA_STATE_TRANSFERRED': 'Devredildi',
  'QUOTA_STATE_COLLATERAL_DEFAULT': 'Teminat temerrüdü',
  // Allocation states
  'ALLOCATION_STATE_DRAFT': 'Taslak plan',
  'ALLOCATION_STATE_FUNDABILITY_CHECKED': 'Uygunluk kontrolü yapıldı',
  'ALLOCATION_STATE_FUNDED_BY_RESERVE': 'Havuzdan fonlandı',
  'ALLOCATION_STATE_FUNDED_BY_HYBRID_BRIDGE': 'Köprüyle fonlandı',
  'ALLOCATION_STATE_SLIPPED_RESCHEDULED': 'Sonraki döneme ertelendi',
  'ALLOCATION_STATE_ON_HOLD': 'Beklemede',
  'ALLOCATION_STATE_SETTLEMENT_PENDING': 'Ödeme bekliyor',
  'ALLOCATION_STATE_SETTLED': 'Tamamlandı',
  'ALLOCATION_STATE_COMPENSATED': 'Düzeltildi',
  // Early exit
  'SETTLEMENT_MODE_LUMP_SUM': 'Tek seferde',
  'SETTLEMENT_MODE_INSTALLMENTS': 'Taksitle',
  'INSTALLMENT_TRIGGER_FIXED_DATE': 'Takvim tarihi',
  'INSTALLMENT_TRIGGER_LIQUIDITY_TRIGGERED': 'Likiditeye bağlı',
  'INSTALLMENT_TRIGGER_HYBRID': 'Karma',
  'EXIT_STATE_REQUESTED': 'Talep edildi',
  'EXIT_STATE_APPROVED': 'Onaylandı',
  'EXIT_STATE_SETTLING': 'Ödeniyor',
  'EXIT_STATE_SETTLED': 'Kapandı',
  'EXIT_STATE_CANCELLED': 'İptal edildi',
  // Installments and schedules
  'INSTALLMENT_STATUS_PLANNED': 'Planlandı',
  'INSTALLMENT_STATUS_DUE': 'Vadesi geldi',
  'INSTALLMENT_STATUS_PAID': 'Ödendi',
  'INSTALLMENT_STATUS_CANCELLED': 'İptal edildi',
  'PLANNED': 'Planlandı',
  'DUE': 'Vadesi geldi',
  'PAID': 'Ödendi',
  'WAIVED': 'Muaf',
  'CANCELLED': 'İptal edildi',
  // Transfers
  'TRANSFER_STATE_REQUESTED': 'Talep edildi',
  'TRANSFER_STATE_COLLATERAL_VERIFIED': 'Teminat doğrulandı',
  'TRANSFER_STATE_APPROVED': 'Onaylandı',
  'TRANSFER_STATE_COMPLETED': 'Tamamlandı',
  'TRANSFER_STATE_CANCELLED': 'İptal edildi',
  'TRANSFER_FEE_PAYER_NONE': 'Ücret yok',
  'TRANSFER_FEE_PAYER_TRANSFEROR': 'Devreden öder',
  'TRANSFER_FEE_PAYER_TRANSFEREE': 'Devralan öder',
  'TRANSFER_FEE_PAYER_SHARED': 'Paylaşılır',
  // Liquidity
  'BRIDGE_FACILITY_STATUS_ACTIVE': 'Aktif',
  'BRIDGE_FACILITY_STATUS_SUSPENDED': 'Duraklatıldı',
  'BRIDGE_FACILITY_STATUS_CLOSED': 'Kapalı',
  'BRIDGE_TRANCHE_STATE_AVAILABLE': 'Kullanıma hazır',
  'BRIDGE_TRANCHE_STATE_DRAWN': 'Kullanıldı',
  'BRIDGE_TRANCHE_STATE_PARTIALLY_REPAID': 'Kısmen geri ödendi',
  'BRIDGE_TRANCHE_STATE_REPAID': 'Geri ödendi',
  'BRIDGE_TRANCHE_STATE_CAPPED_REJECTED': 'Limit nedeniyle reddedildi',
  'BRIDGE_TRANCHE_STATE_OVERDUE_ESCALATED': 'Gecikmeye düştü',
  // Collateral
  'COLLATERAL_STATE_NONE': 'Yok',
  'COLLATERAL_STATE_PENDING_APPRAISAL': 'Değerleme bekliyor',
  'COLLATERAL_STATE_PLEDGED': 'Teminat olarak bağlı',
  'COLLATERAL_STATE_RELEASED': 'Serbest bırakıldı',
  'COLLATERAL_STATE_DEFAULT_TRIGGERED': 'Temerrüt başladı',
  'COLLATERAL_STATE_ENFORCEMENT': 'Takip altında',
  'COLLATERAL_STATE_LIQUIDATED': 'Tasfiye edildi',
  'DEFAULT_STATE_OPEN': 'Açık',
  'DEFAULT_STATE_NOTICE': 'İhtar gönderildi',
  'DEFAULT_STATE_RESTRUCTURED': 'Yeniden yapılandırıldı',
  'DEFAULT_STATE_ENFORCEMENT': 'Takip başlatıldı',
  'DEFAULT_STATE_LIQUIDATED': 'Tasfiye edildi',
  'DEFAULT_STATE_RESOLVED': 'Çözüldü',
  'DEFAULT_ACTION_TYPE_NOTICE': 'İhtar',
  'DEFAULT_ACTION_TYPE_RESTRUCTURE': 'Yeniden yapılandır',
  'DEFAULT_ACTION_TYPE_REVALUATION': 'Yeniden değerleme',
  'DEFAULT_ACTION_TYPE_LIEN_HARDENING': 'Teminat güçlendirme',
  'DEFAULT_ACTION_TYPE_ENFORCEMENT': 'Takip başlat',
  'DEFAULT_ACTION_TYPE_LIQUIDATION': 'Tasfiye et',
  'DEFAULT_ACTION_TYPE_RESOLUTION': 'Çözüme kavuştur',
  'ACTION_STATUS_PLANNED': 'Planlandı',
  'ACTION_STATUS_DONE': 'Tamamlandı',
  'ACTION_STATUS_CANCELLED': 'İptal edildi',
  'LIEN_STATUS_ACTIVE': 'Aktif',
  'LIEN_STATUS_RELEASED': 'Serbest bırakıldı',
  'LIEN_STATUS_ENFORCED': 'Takip altında',
  // Simulation and outbox
  'SIM_RUN_STATUS_PENDING': 'Sırada',
  'SIM_RUN_STATUS_RUNNING': 'Çalışıyor',
  'SIM_RUN_STATUS_COMPLETED': 'Tamamlandı',
  'SIM_RUN_STATUS_FAILED': 'Başarısız',
  'OUTBOX_STATUS_PENDING': 'Bekliyor',
  'OUTBOX_STATUS_PUBLISHED': 'Yayınlandı',
  'OUTBOX_STATUS_FAILED': 'Başarısız',
  // Ledger and policy
  'ACCOUNT_TYPE_ASSET': 'Varlık',
  'ACCOUNT_TYPE_LIABILITY': 'Borç',
  'ACCOUNT_TYPE_EQUITY': 'Özkaynak',
  'ACCOUNT_TYPE_REVENUE': 'Gelir',
  'ACCOUNT_TYPE_EXPENSE': 'Gider',
  'NORMAL_BALANCE_DEBIT': 'Borç tarafı',
  'NORMAL_BALANCE_CREDIT': 'Alacak tarafı',
  'POLICY_STATUS_DRAFT': 'Taslak',
  'POLICY_STATUS_ACTIVE': 'Aktif',
  'POLICY_STATUS_RETIRED': 'Kullanımdan kaldırıldı',
  'POLICY_VERSION_STATUS_DRAFT': 'Taslak',
  'POLICY_VERSION_STATUS_ACTIVE': 'Aktif',
  'POLICY_VERSION_STATUS_SUPERSEDED': 'Yerine yenisi geçti',
  'POLICY_VERSION_STATUS_RETIRED': 'Kullanımdan kaldırıldı',
  'SIGNING_KEY_STATUS_ACTIVE': 'Aktif',
  'SIGNING_KEY_STATUS_RETIRED': 'Kullanımdan kaldırıldı',
};

const List<String> _enumPrefixes = <String>[
  'REASON_CODE_',
  'DELIVERY_STRATEGY_',
  'ALLOCATION_STATE_',
  'POOL_STATUS_',
  'QUOTA_STATE_',
  'SETTLEMENT_MODE_',
  'INSTALLMENT_TRIGGER_',
  'EXIT_STATE_',
  'INSTALLMENT_STATUS_',
  'TRANSFER_FEE_PAYER_',
  'TRANSFER_STATE_',
  'BRIDGE_FACILITY_STATUS_',
  'BRIDGE_TRANCHE_STATE_',
  'COLLATERAL_STATE_',
  'DEFAULT_ACTION_TYPE_',
  'DEFAULT_STATE_',
  'ACTION_STATUS_',
  'LIEN_STATUS_',
  'SIM_RUN_STATUS_',
  'OUTBOX_STATUS_',
  'SIGNING_KEY_STATUS_',
  'POLICY_VERSION_STATUS_',
  'POLICY_STATUS_',
  'ACCOUNT_TYPE_',
  'NORMAL_BALANCE_',
];

const Map<String, String> _reasonLabels = <String, String>{
  'EARLY_EXIT': 'Erken çıkış',
  'LOTTERY_DRAW': 'Kura çekimi',
  'FUNDED_BY_RESERVE': 'Havuz nakdi veya rezerv ile karşılandı',
  'FUNDED_BY_HYBRID_BRIDGE': 'Köprü finansmanı kullanıldı',
  'SLIPPED_RESCHEDULED': 'Sonraki döneme ertelendi',
  'ON_HOLD': 'Beklemeye alındı',
  'POLICY_APPROVED': 'Politika kuralı onayladı',
  'POLICY_REJECTED': 'Politika kuralı reddetti',
  'REQUEST_VALIDATION_FAILED': 'İstek doğrulanamadı',
  'IDEMPOTENCY_CONFLICT': 'İşlem anahtarı farklı bir istekle kullanıldı',
  'IDEMPOTENCY_REPLAY': 'İşlem tekrarı',
  'SEQUENTIAL_DELIVERY': 'Sıralı teslimat',
  'SPLIT_DELIVERY': 'Parçalı teslimat',
  'ACCELERATED_DELIVERY': 'Koşullu erken teslimat',
  'TRANSFER': 'Kota devri',
  'TRANSFER_FEE': 'Devir ücreti',
  'REVISION': 'Kota revizyonu',
  'QUOTA_PAYMENT': 'Kota taksit tahsilatı',
  'DEFAULT_ESCALATION': 'Temerrüt takibi',
  'COLLATERAL_DEFAULT': 'Teminat temerrüdü',
  'ENFORCEMENT': 'Takip veya haciz',
  'LIQUIDATED': 'Tasfiye',
  'SETTLEMENT_PENDING': 'Ödeme bekliyor',
  'SETTLED': 'Kapandı',
  'BRIDGE_REPAYMENT': 'Köprü geri ödemesi',
  'ROUNDING_DRIFT': 'Yuvarlama farkı',
  'RECONCILIATION_DRIFT': 'Mutabakat farkı',
  'OUTBOX_EVENT': 'Olay kuyruğu kaydı',
};

/// Human-friendly Turkish label for an API enum value.
String enumLabel(String? raw) {
  final value = raw?.trim() ?? '';
  if (value.isEmpty || value.endsWith('_UNSPECIFIED')) return '—';
  final known = _enumLabels[value];
  if (known != null) return known;
  var label = value;
  for (final prefix in _enumPrefixes) {
    if (label.startsWith(prefix)) {
      label = label.substring(prefix.length);
      break;
    }
  }
  return label.replaceAll('_', ' ');
}

/// Turkish explanation for a stable API reason code.
String reasonLabel(String? raw) {
  final value = raw?.trim() ?? '';
  if (value.isEmpty || value == 'REASON_CODE_UNSPECIFIED') {
    return 'Belirtilmedi';
  }
  if (value == 'REVERSAL') return 'Ters kayıt';
  final key = value.startsWith('REASON_CODE_')
      ? value.substring('REASON_CODE_'.length)
      : value;
  return _reasonLabels[key] ?? enumLabel(value);
}

const Map<String, String> _scenarioLabels = <String, String>{
  'baseline': 'Düzenli ödeme',
  'delay_wave': 'Gecikme dalgası',
  'early_exit': 'Erken çıkış',
  'transfer_revision': 'Devir ve revizyon',
  'stress': 'Stres senaryosu',
};

/// Turkish label for a built-in simulator scenario name.
String scenarioLabel(String? raw) {
  final value = raw?.trim() ?? '';
  if (value.isEmpty) return '—';
  return _scenarioLabels[value] ?? value;
}

/// Keeps reason codes verbatim so decisions match API responses.
String formatReason(String? raw) {
  final value = raw?.trim() ?? '';
  return value.isEmpty ? '—' : value;
}

String _two(int value) => value.toString().padLeft(2, '0');

String dateInput(DateTime value) {
  return '${value.year}-${_two(value.month)}-${_two(value.day)}';
}

/// Formats a calendar date string (YYYY-MM-DD) as DD.MM.YYYY for display.
String formatDateOnly(String? isoDate) {
  final value = isoDate?.trim() ?? '';
  if (value.isEmpty) return '—';
  final parts = value.split('-');
  if (parts.length != 3) return value;
  return '${parts[2]}.${parts[1]}.${parts[0]}';
}

String formatTimestamp(DateTime? value) {
  if (value == null) return '—';
  final local = value.toLocal();
  return '${_two(local.day)}.${_two(local.month)}.${local.year} '
      '${_two(local.hour)}:${_two(local.minute)}';
}

String formatTimestampText(String? iso) {
  final value = iso?.trim() ?? '';
  if (value.isEmpty) return '—';
  return formatTimestamp(DateTime.tryParse(value));
}

String prettyJson(String raw) {
  final text = raw.trim();
  if (text.isEmpty) return '';
  try {
    return const JsonEncoder.withIndent('  ').convert(jsonDecode(text));
  } on FormatException {
    return text;
  }
}

String errorText(Object error) => error.toString();

Future<void> copyWithFeedback(
  BuildContext context,
  String value, {
  String label = 'Değer',
}) async {
  await Clipboard.setData(ClipboardData(text: value));
  if (!context.mounted) return;
  ScaffoldMessenger.of(context)
    ..hideCurrentSnackBar()
    ..showSnackBar(SnackBar(content: Text('$label kopyalandı.')));
}

void showMessage(BuildContext context, String message) {
  ScaffoldMessenger.of(context)
    ..hideCurrentSnackBar()
    ..showSnackBar(SnackBar(content: Text(message)));
}
