import 'dart:convert';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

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

/// Makes an API enum name easier to read while keeping its meaning intact.
String enumLabel(String? raw) {
  final value = raw?.trim() ?? '';
  if (value.isEmpty) return '—';
  var label = value;
  for (final prefix in _enumPrefixes) {
    if (label.startsWith(prefix)) {
      label = label.substring(prefix.length);
      break;
    }
  }
  return label.replaceAll('_', ' ');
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

String formatTimestamp(DateTime? value) {
  if (value == null) return '—';
  final local = value.toLocal();
  return '${local.year}-${_two(local.month)}-${_two(local.day)} '
      '${_two(local.hour)}:${_two(local.minute)}:${_two(local.second)}';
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
  String label = 'Value',
}) async {
  await Clipboard.setData(ClipboardData(text: value));
  if (!context.mounted) return;
  ScaffoldMessenger.of(context)
    ..hideCurrentSnackBar()
    ..showSnackBar(SnackBar(content: Text('$label copied.')));
}

void showMessage(BuildContext context, String message) {
  ScaffoldMessenger.of(context)
    ..hideCurrentSnackBar()
    ..showSnackBar(SnackBar(content: Text(message)));
}
