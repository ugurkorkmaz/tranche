import 'package:flutter_test/flutter_test.dart';
import 'package:tranche_frontend/core/formatting.dart';
import 'package:tranche_frontend/core/ids.dart';

void main() {
  test('translates API enum values to Turkish labels', () {
    expect(enumLabel('QUOTA_STATE_ACTIVE'), 'Aktif');
    expect(enumLabel('QUOTA_STATE_PENDING'), 'Onay bekliyor');
    expect(enumLabel('POOL_STATUS_DRAFT'), 'Taslak');
    expect(enumLabel('DELIVERY_STRATEGY_LOTTERY'), 'Kura');
    expect(enumLabel('COLLATERAL_STATE_PLEDGED'), 'Teminat olarak bağlı');
    expect(enumLabel('SIM_RUN_STATUS_COMPLETED'), 'Tamamlandı');
    expect(enumLabel('CAMPAIGN_STATUS_ACTIVE'), 'Aktif');
    expect(scenarioLabel('delay_wave'), 'Gecikme dalgası');
    expect(scenarioLabel('unknown'), 'unknown');
    expect(enumLabel('REASON_CODE_UNSPECIFIED'), '—');
    expect(enumLabel('UNKNOWN_VALUE'), 'UNKNOWN VALUE');
  });

  test('translates API reason codes to Turkish explanations', () {
    expect(reasonLabel('REASON_CODE_EARLY_EXIT'), 'Erken çıkış');
    expect(reasonLabel('REASON_CODE_LOTTERY_DRAW'), 'Kura çekimi');
    expect(
      reasonLabel('REASON_CODE_POLICY_REJECTED'),
      'Politika kuralı reddetti',
    );
    expect(
      reasonLabel('FUNDED_BY_HYBRID_BRIDGE'),
      'Köprü finansmanı kullanıldı',
    );
    expect(reasonLabel('REVERSAL'), 'Ters kayıt');
    expect(reasonLabel(''), 'Belirtilmedi');
  });

  test('formats API dates for display', () {
    expect(formatDateOnly('2030-01-31'), '31.01.2030');
    expect(formatDateOnly(''), '—');
    expect(
      formatTimestamp(DateTime.utc(2030, 1, 31, 12, 5)).contains('2030'),
      isTrue,
    );
  });

  test('generates UUID v4 values and short ids', () {
    final id = newUuidV4();
    expect(
      RegExp(
        r'^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$',
      ).hasMatch(id),
      isTrue,
    );
    expect(newUuidV4(), isNot(id));
    expect(shortId('1234567890', length: 6), '123456…');
    expect(shortId('abc', length: 6), 'abc');
  });

  test('switches enum, reason, and percent labels to English', () {
    addTearDown(() => setFormattingLanguage('tr'));
    setFormattingLanguage('en');
    expect(enumLabel('QUOTA_STATE_ACTIVE'), 'Active');
    expect(enumLabel('DELIVERY_STRATEGY_LOTTERY'), 'Lottery');
    expect(reasonLabel('REASON_CODE_EARLY_EXIT'), 'Early exit');
    expect(reasonLabel('REASON_CODE_POLICY_REJECTED'), 'Policy rule rejected');
    expect(formatBpsPercent(200), '2%');
    expect(formatBpsPercent(150), '1.5%');
    setFormattingLanguage('tr');
    expect(formatBpsPercent(150), '%1,5');
  });
}
