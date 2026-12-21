import 'package:flutter_test/flutter_test.dart';
import 'package:tranche_frontend/core/money.dart';

void main() {
  group('money formatting', () {
    test('formats scaled integer minor units in Turkish style', () {
      expect(formatMinorUnits(123456, 'TRY', 2), '1.234,56 TRY');
      expect(
        formatMinorUnits(123456, 'TRY', 2, withCurrency: false),
        '1.234,56',
      );
      expect(formatMinorUnits(5, 'TRY', 2), '0,05 TRY');
      expect(formatMinorUnits(100000, 'JPY', 0), '100.000 JPY');
      expect(formatMinorUnits(0, 'TRY', 2), '0,00 TRY');
      expect(
        formatMoney(const Money(currency: 'TRY', amount: 1200000, scale: 2)),
        '12.000,00 TRY',
      );
      expect(formatMoney(null), '—');
    });

    test('handles negative values for defensive display', () {
      expect(formatMinorUnits(-123456, 'TRY', 2), '-1.234,56 TRY');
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
    test('parses dot-decimal and Turkish decimal strings to minor units', () {
      expect(parseMajorToMinor('1234.56', 2), 123456);
      expect(parseMajorToMinor('1,234.5', 2), 123450);
      expect(parseMajorToMinor('12.345,67', 2), 1234567);
      expect(parseMajorToMinor('1.234,56 TRY', 2), 123456);
      expect(parseMajorToMinor('12.000', 2), 1200000);
      expect(parseMajorToMinor('12.000', 3), 12000);
      expect(parseMajorToMinor('12,5', 2), 1250);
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
        '1.2345',
        '12.3.4',
        '1,2,3x',
        '1,234',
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

  test('participation fee helpers match the server integer rules', () {
    expect(calculateParticipationFee(targetAmount: 1200000, bps: 200), 24000);
    expect(
      calculateParticipationFee(
        targetAmount: 1200000,
        fixedAmount: 5000,
        bps: 200,
      ),
      29000,
    );
    expect(calculateParticipationFee(targetAmount: 101, bps: 50), 1);
    expect(calculateParticipationFee(targetAmount: 99, bps: 50), 0);
    expect(parsePercentToBps('2'), 200);
    expect(parsePercentToBps('1,5'), 150);
    expect(parsePercentToBps('2.25'), 225);
    expect(() => parsePercentToBps('1.234'), throwsFormatException);
    expect(() => parsePercentToBps('101'), throwsFormatException);
    expect(distributeParticipationFee(29000, 12), <int>[
      2417,
      2417,
      2417,
      2417,
      2417,
      2417,
      2417,
      2417,
      2416,
      2416,
      2416,
      2416,
    ]);
  });
}
