/// Scaled-integer money helpers. No floating-point math is used anywhere.
library;

class Money {
  const Money({
    required this.currency,
    required this.amount,
    required this.scale,
  });

  final String currency;
  final int amount;
  final int scale;

  factory Money.fromJson(Map<String, dynamic> json) {
    return Money(
      currency: (json['currency'] ?? '').toString(),
      amount: parseJsonInt(json['amount']),
      scale: parseJsonInt(json['scale']),
    );
  }

  Map<String, dynamic> toJson() {
    return <String, dynamic>{
      'currency': currency,
      'amount': amount.toString(),
      'scale': scale,
    };
  }

  Money copyWith({String? currency, int? amount, int? scale}) {
    return Money(
      currency: currency ?? this.currency,
      amount: amount ?? this.amount,
      scale: scale ?? this.scale,
    );
  }

  @override
  String toString() => formatMoney(this);
}

/// Parses a protojson int64 or int32 value. Protojson encodes int64 as a string.
int parseJsonInt(Object? value) {
  if (value is int) return value;
  if (value is num) return value.toInt();
  if (value is String) return int.tryParse(value) ?? 0;
  return 0;
}

int pow10(int exponent) {
  var result = 1;
  for (var i = 0; i < exponent; i++) {
    result *= 10;
  }
  return result;
}

String groupThousands(String digits) {
  final buffer = StringBuffer();
  for (var i = 0; i < digits.length; i++) {
    if (i > 0 && (digits.length - i) % 3 == 0) {
      buffer.write(',');
    }
    buffer.write(digits[i]);
  }
  return buffer.toString();
}

String _formatMinorParts(int amount, String currency, int scale) {
  final safeScale = scale.clamp(0, 9);
  final negative = amount < 0;
  final absolute = amount.abs();
  final factor = pow10(safeScale);
  final whole = absolute ~/ factor;
  final fraction = absolute % factor;
  final wholeText = groupThousands(whole.toString());
  final fractionText = safeScale == 0
      ? ''
      : '.${fraction.toString().padLeft(safeScale, '0')}';
  final sign = negative ? '-' : '';
  final prefix = currency.isEmpty ? '' : '$currency ';
  return '$prefix$sign$wholeText$fractionText';
}

/// Formats scaled integer minor units with thousands separators.
String formatMinorUnits(
  int amount,
  String currency,
  int scale, {
  bool withCurrency = true,
}) {
  return _formatMinorParts(amount, withCurrency ? currency : '', scale);
}

/// Formats a [Money] value.
String formatMoney(Money? money) {
  if (money == null) return '—';
  return _formatMinorParts(money.amount, money.currency, money.scale);
}

/// Returns a plain major-unit input string for a form field, such as
/// "1200.00" for 120000 minor units at scale 2.
String majorInputFromMoney(Money money) {
  final safeScale = money.scale.clamp(0, 9);
  final factor = pow10(safeScale);
  final negative = money.amount < 0;
  final absolute = money.amount.abs();
  final whole = absolute ~/ factor;
  final fraction = absolute % factor;
  final sign = negative ? '-' : '';
  if (safeScale == 0) {
    return '$sign$whole';
  }
  return '$sign$whole.${fraction.toString().padLeft(safeScale, '0')}';
}

/// Parses a decimal major-unit input into integer minor units without using
/// floating-point conversion. Throws [FormatException] for invalid input.
int parseMajorToMinor(String input, int scale) {
  var text = input.trim().replaceAll(',', '').replaceAll(' ', '');
  if (text.isEmpty) {
    throw const FormatException('Amount is required.');
  }
  if (text.startsWith('-')) {
    throw const FormatException('Amount cannot be negative.');
  }
  if (text.startsWith('+')) {
    text = text.substring(1);
  }
  final safeScale = scale.clamp(0, 9);
  final parts = text.split('.');
  if (parts.length > 2) {
    throw const FormatException('Use a single decimal point.');
  }
  final wholeText = parts[0].isEmpty ? '0' : parts[0];
  final fractionText = parts.length == 2 ? parts[1] : '';
  final digitsOnly = RegExp(r'^\d+$');
  if (!digitsOnly.hasMatch(wholeText) ||
      (fractionText.isNotEmpty && !digitsOnly.hasMatch(fractionText))) {
    throw const FormatException('Amount must contain digits only.');
  }
  if (safeScale == 0) {
    if (fractionText.isNotEmpty) {
      throw const FormatException('This currency does not use decimal places.');
    }
  } else if (fractionText.length > safeScale) {
    throw FormatException(
      'Use at most $safeScale decimal places for this currency.',
    );
  }
  final whole = int.tryParse(wholeText);
  if (whole == null) {
    throw const FormatException('Amount is too large.');
  }
  final factor = pow10(safeScale);
  final fraction = fractionText.isEmpty
      ? 0
      : int.parse(fractionText.padRight(safeScale, '0'));
  final total = whole * factor + fraction;
  if (total < 0) {
    throw const FormatException('Amount is too large.');
  }
  return total;
}
