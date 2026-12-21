/// Scaled-integer money helpers. No floating-point math is used anywhere.
///
/// Display follows Turkish conventions: `12.345,67 TRY`. Input parsing accepts
/// both Turkish (`12.345,67`) and dot-decimal (`12345.67`) forms.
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
      buffer.write('.');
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
      : ',${fraction.toString().padLeft(safeScale, '0')}';
  final sign = negative ? '-' : '';
  final number = '$sign$wholeText$fractionText';
  if (currency.isEmpty) return number;
  return '$number $currency';
}

/// Formats scaled integer minor units as `12.345,67 TRY`.
String formatMinorUnits(
  int amount,
  String currency,
  int scale, {
  bool withCurrency = true,
}) {
  return _formatMinorParts(amount, withCurrency ? currency : '', scale);
}

/// Formats a [Money] value as `12.345,67 TRY`.
String formatMoney(Money? money) {
  if (money == null) return '—';
  return _formatMinorParts(money.amount, money.currency, money.scale);
}

/// Returns a plain major-unit input string for a form field, such as
/// "1200.50" for 120000 minor units at scale 2. Dot-decimal keeps form input
/// unambiguous with Turkish thousands grouping.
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

/// Parses a major-unit amount into integer minor units without floating point.
///
/// Accepts Turkish style (`12.345,67`), dot-decimal style (`12345.67`), plain
/// integers, and grouping separators. Throws [FormatException] for invalid or
/// negative input.
int parseMajorToMinor(String input, int scale) {
  var text = input
      .trim()
      .replaceAll(' ', '')
      .replaceAll('\u00A0', '')
      .replaceAll('₺', '')
      .replaceAll('TL', '')
      .replaceAll('TRY', '');
  if (text.isEmpty) {
    throw const FormatException('Tutar gerekli.');
  }
  if (text.startsWith('-')) {
    throw const FormatException('Tutar negatif olamaz.');
  }
  if (text.startsWith('+')) {
    text = text.substring(1);
  }
  final safeScale = scale.clamp(0, 9);
  final hasComma = text.contains(',');
  final hasDot = text.contains('.');
  var normalized = text;
  if (hasComma && hasDot) {
    final decimalIsComma = text.lastIndexOf(',') > text.lastIndexOf('.');
    final grouping = decimalIsComma ? '.' : ',';
    normalized = text.replaceAll(grouping, '');
    if (decimalIsComma) {
      normalized = normalized.replaceAll(',', '.');
    }
  } else if (hasComma) {
    final parts = text.split(',');
    if (parts.length > 2) {
      if (parts.skip(1).every((part) => part.length == 3)) {
        normalized = parts.join();
      }
    } else if (safeScale == 0) {
      if (parts[1].length == 3) {
        normalized = parts.join();
      }
    } else {
      normalized = '${parts[0]}.${parts[1]}';
    }
  } else if (hasDot) {
    final parts = text.split('.');
    if (parts.length > 2) {
      if (parts.skip(1).every((part) => part.length == 3)) {
        normalized = parts.join();
      }
    } else {
      final fraction = parts[1];
      if (fraction.length > safeScale && fraction.length == 3) {
        normalized = parts.join();
      }
    }
  }
  final parts = normalized.split('.');
  if (parts.length > 2) {
    throw const FormatException('Tek bir ondalık ayırıcı kullanın.');
  }
  final wholeText = parts[0].isEmpty ? '0' : parts[0];
  final fractionText = parts.length == 2 ? parts[1] : '';
  final digitsOnly = RegExp(r'^\d+$');
  if (!digitsOnly.hasMatch(wholeText) ||
      (fractionText.isNotEmpty && !digitsOnly.hasMatch(fractionText))) {
    throw const FormatException('Tutar yalnızca rakamlardan oluşmalıdır.');
  }
  if (safeScale == 0) {
    if (fractionText.isNotEmpty) {
      throw const FormatException('Bu para birimi ondalık basamak kullanmaz.');
    }
  } else if (fractionText.length > safeScale) {
    throw FormatException(
      'Bu para birimi için en fazla $safeScale ondalık basamak kullanın.',
    );
  }
  final whole = int.tryParse(wholeText);
  if (whole == null) {
    throw const FormatException('Tutar çok büyük.');
  }
  final factor = pow10(safeScale);
  final fraction = fractionText.isEmpty
      ? 0
      : int.parse(fractionText.padRight(safeScale, '0'));
  final total = whole * factor + fraction;
  if (total < 0) {
    throw const FormatException('Tutar çok büyük.');
  }
  return total;
}

/// Calculates a participation fee in minor units using the same integer rule
/// as the server: fixed amount plus target x bps / 10000 rounded half up.
int calculateParticipationFee({
  required int targetAmount,
  int fixedAmount = 0,
  int bps = 0,
}) {
  if (targetAmount <= 0) {
    throw const FormatException('Hedef tutar pozitif olmalıdır.');
  }
  if (fixedAmount < 0) {
    throw const FormatException('Katılım payı sabit tutarı negatif olamaz.');
  }
  if (bps < 0 || bps > 10000) {
    throw const FormatException(
      'Katılım payı oranı %0 ile %100 arasında olmalıdır.',
    );
  }
  var percent = 0;
  if (bps > 0) {
    percent = (targetAmount * bps + 5000) ~/ 10000;
  }
  return fixedAmount + percent;
}

/// Parses a percentage input such as `2`, `1,5`, or `2.25` into basis points.
int parsePercentToBps(String input) {
  final text = input.trim().replaceAll('%', '').replaceAll(',', '.');
  if (text.isEmpty) {
    throw const FormatException('Oran gerekli.');
  }
  if (text.startsWith('-')) {
    throw const FormatException('Oran negatif olamaz.');
  }
  final parts = text.split('.');
  if (parts.length > 2) {
    throw const FormatException('Oran geçersiz.');
  }
  final whole = int.tryParse(parts[0].isEmpty ? '0' : parts[0]);
  if (whole == null) {
    throw const FormatException('Oran geçersiz.');
  }
  final fractionText = parts.length == 2 ? parts[1] : '';
  if (fractionText.length > 2) {
    throw const FormatException(
      'Oran en fazla iki ondalık basamak içerebilir.',
    );
  }
  final fraction = fractionText.isEmpty
      ? 0
      : int.tryParse(fractionText.padRight(2, '0'));
  if (fraction == null) {
    throw const FormatException('Oran geçersiz.');
  }
  final bps = whole * 100 + fraction;
  if (bps > 10000) {
    throw const FormatException('Oran %100 değerini aşamaz.');
  }
  return bps;
}

/// Splits a total fee across installment periods, putting remainder minor
/// units on earlier periods so the sum is exact.
List<int> distributeParticipationFee(int total, int count) {
  if (total < 0 || count <= 0) {
    throw const FormatException('Geçersiz katılım payı dağıtımı.');
  }
  final base = total ~/ count;
  final remainder = total % count;
  return <int>[for (var i = 0; i < count; i++) base + (i < remainder ? 1 : 0)];
}
