import 'dart:convert';

class FieldViolation {
  const FieldViolation({required this.field, required this.description});

  final String field;
  final String description;

  factory FieldViolation.fromJson(Map<String, dynamic> json) {
    return FieldViolation(
      field: (json['field'] ?? '').toString(),
      description: (json['description'] ?? '').toString(),
    );
  }
}

/// Error returned by the Tranche Gateway or raised by the HTTP layer.
class ApiException implements Exception {
  const ApiException({
    required this.statusCode,
    required this.code,
    required this.message,
    this.reasonCode,
    this.fieldViolations = const <FieldViolation>[],
    this.requestId,
    this.idempotencyKey,
  });

  final int? statusCode;
  final String code;
  final String message;
  final String? reasonCode;
  final List<FieldViolation> fieldViolations;
  final String? requestId;
  final String? idempotencyKey;

  factory ApiException.fromResponse(int statusCode, String body) {
    try {
      final decoded = jsonDecode(body);
      if (decoded is Map<String, dynamic>) {
        final reason = (decoded['reason_code'] ?? '').toString();
        final violations = decoded['field_violations'];
        return ApiException(
          statusCode: statusCode,
          code: _nonEmpty(decoded['code'], 'HTTP_$statusCode'),
          message: _nonEmpty(
            decoded['message'],
            body.trim().isEmpty
                ? 'İstek HTTP $statusCode ile başarısız oldu.'
                : body.trim(),
          ),
          reasonCode: reason.isEmpty || reason == 'REASON_CODE_UNSPECIFIED'
              ? null
              : reason,
          fieldViolations: violations is List
              ? violations
                    .whereType<Map>()
                    .map(
                      (item) => FieldViolation.fromJson(
                        Map<String, dynamic>.from(item),
                      ),
                    )
                    .toList(growable: false)
              : const <FieldViolation>[],
          requestId: _optional(decoded['request_id']),
          idempotencyKey: _optional(decoded['idempotency_key']),
        );
      }
    } on FormatException {
      // Fall through to the plain-text fallback below.
    }
    final trimmed = body.trim();
    return ApiException(
      statusCode: statusCode,
      code: 'HTTP_$statusCode',
      message: trimmed.isEmpty
          ? 'İstek HTTP $statusCode ile başarısız oldu.'
          : trimmed,
    );
  }

  factory ApiException.network(String baseUrl, Object cause) {
    return ApiException(
      statusCode: null,
      code: 'NETWORK_ERROR',
      message:
          '$baseUrl adresine ulaşılamadı. Sunucunun çalıştığından ve CORS ayarının bu web adresine izin verdiğinden emin olun.',
    );
  }

  bool get isUnauthenticated => statusCode == 401;
  bool get isPermissionDenied => statusCode == 403;

  String get title {
    final reason = reasonCode;
    if (reason == null || reason.isEmpty) return code;
    return '$code · $reason';
  }

  @override
  String toString() => title;
}

String _nonEmpty(Object? value, String fallback) {
  final text = value?.toString().trim() ?? '';
  return text.isEmpty ? fallback : text;
}

String? _optional(Object? value) {
  final text = value?.toString().trim() ?? '';
  return text.isEmpty ? null : text;
}
