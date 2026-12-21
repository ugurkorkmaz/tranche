import 'package:flutter_test/flutter_test.dart';
import 'package:tranche_frontend/core/money.dart';

void main() {
  group('money formatting', () {
    test('formats scaled integer minor units', () {
      expect(formatMinorUnits(123456, 'TRY', 2), 'TRY 1,234.56');
      expect(
        formatMinorUnits(123456, 'TRY', 2, withCurrency: false),
        '1,234.56',
      );
      expect(formatMinorUnits(5, 'TRY', 2), 'TRY 0.05');
      expect(formatMinorUnits(100000, 'JPY', 0), 'JPY 100,000');
      expect(formatMinorUnits(0, 'TRY', 2), 'TRY 0.00');
      expect(
        formatMoney(const Money(currency: 'TRY', amount: 1200000, scale: 2)),
        'TRY 12,000.00',
      );
      expect(formatMoney(null), '—');
    });

    test('handles negative values for defensive display', () {
      expect(formatMinorUnits(-123456, 'TRY', 2), 'TRY -1,234.56');
    });

    test('builds major-unit form input without separators', () {
      expect(
        majorInputFromMoney(
          const Money(currency: 'TRY', amount: 120050, scale: 2),
        ),
        '1200.50',
      );
      expect(
        majorInputFromMoney(
          const Money(currency: 'JPY', amount: 500, scale: 0),
        ),
        '500',
      );
    });
  });

  group('money parsing', () {
    test('parses decimal strings to integer minor units', () {
      expect(parseMajorToMinor('1234.56', 2), 123456);
      expect(parseMajorToMinor('1,234.5', 2), 123450);
      expect(parseMajorToMinor('12', 2), 1200);
      expect(parseMajorToMinor('.5', 2), 50);
      expect(parseMajorToMinor(' 42 ', 0), 42);
      expect(parseMajorToMinor('0', 2), 0);
    });

    test('rejects invalid and negative amounts', () {
      for (final input in <String>[
        '',
        '-1',
        'abc',
        '1.234',
        '12.3.4',
        '1,2,3x',
      ]) {
        expect(
          () => parseMajorToMinor(input, 2),
          throwsFormatException,
          reason: input,
        );
      }
      expect(() => parseMajorToMinor('1.5', 0), throwsFormatException);
    });

    test('json money accepts protojson int64 strings and numbers', () {
      final fromString = Money.fromJson(<String, dynamic>{
        'currency': 'TRY',
        'amount': '120000',
        'scale': '2',
      });
      expect(fromString.amount, 120000);
      expect(fromString.scale, 2);
      final fromNumber = Money.fromJson(<String, dynamic>{
        'currency': 'TRY',
        'amount': 120000,
        'scale': 2,
      });
      expect(fromNumber.amount, 120000);
    });
  });
}
