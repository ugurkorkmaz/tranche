import 'dart:math';

final Random _idRandom = Random();

/// Generates a random UUID v4 string for client-side participant ids.
String newUuidV4() {
  final bytes = List<int>.generate(16, (_) => _idRandom.nextInt(256));
  bytes[6] = (bytes[6] & 0x0f) | 0x40;
  bytes[8] = (bytes[8] & 0x3f) | 0x80;
  final hex = bytes
      .map((byte) => byte.toRadixString(16).padLeft(2, '0'))
      .join();
  return '${hex.substring(0, 8)}-${hex.substring(8, 12)}-'
      '${hex.substring(12, 16)}-${hex.substring(16, 20)}-${hex.substring(20)}';
}

/// Shortens an id for compact labels while keeping enough characters to
/// distinguish recent session records.
String shortId(String id, {int length = 8}) {
  final value = id.trim();
  if (value.length <= length) return value;
  return '${value.substring(0, length)}…';
}
