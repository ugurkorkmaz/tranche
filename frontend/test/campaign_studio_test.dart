import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:tranche_frontend/app.dart';
import 'package:tranche_frontend/core/api_client.dart';
import 'package:tranche_frontend/core/jwt.dart';
import 'package:tranche_frontend/state/app_controller.dart';

http.Response jsonResponse(Object body, {int status = 200}) {
  return http.Response(
    jsonEncode(body),
    status,
    headers: <String, String>{'content-type': 'application/json'},
  );
}

Map<String, dynamic> mapMoney(Object? value) {
  return value is Map ? Map<String, dynamic>.from(value) : <String, dynamic>{};
}

ApiClientFactory catalogStudioApiFactory() {
  final campaigns = <String, Map<String, dynamic>>{};
  var nextId = 1;

  Map<String, dynamic> reportFor(
    Map<String, dynamic> campaign,
    String scenario,
    String seed,
    int periods,
  ) {
    final currencySpec = mapMoney(campaign['currency']);
    final currency = '${currencySpec['currency'] ?? 'TRY'}';
    final scale = currencySpec['scale'] as int? ?? 2;
    final target =
        int.tryParse(
          '${mapMoney(campaign['target_amount'])['amount'] ?? '0'}',
        ) ??
        0;
    final installment =
        int.tryParse(
          '${mapMoney(campaign['installment_amount'])['amount'] ?? '0'}',
        ) ??
        0;
    final periodCount = periods < 2 ? periods : 2;
    final periodResults = <Map<String, dynamic>>[
      for (var p = 1; p <= periodCount; p++)
        <String, dynamic>{
          'period': p,
          'payments': 3,
          'delayed_payments': p == 2 ? 1 : 0,
          'opening_cash': 0,
          'cash_in': installment * 2,
          'exits_paid': 0,
          'reserve_used': p == 2 ? 500000 : 0,
          'reserve_refilled': p == 1 ? 300000 : 0,
          'bridge_drawn': p == 2 ? target - 700000 : 0,
          'bridge_repaid': 0,
          'bridge_fees_paid': 0,
          'payouts': p == 2 ? target : 0,
          'closing_cash': 0,
          'funded_allocations': p == 2 ? 1 : 0,
          'slipped_allocations': 0,
          'held_allocations': 0,
          'conservation_balanced': true,
          'ledger_balanced': true,
          'idempotency_verified': true,
        },
    ];
    final fingerprint = 'fp-${campaign['id']}-$scenario-$seed';
    return <String, dynamic>{
      'scenario': scenario,
      'campaign_code': campaign['code'],
      'campaign_name': campaign['name'],
      'product_type': campaign['product_type'],
      'currency': currency,
      'scale': scale,
      'seed': int.tryParse(seed) ?? 0,
      'periods': periodCount,
      'participants': <Map<String, dynamic>>[],
      'period_results': periodResults,
      'totals': <String, dynamic>{
        'payments': 5,
        'delayed_payments': 1,
        'early_exits': 0,
        'transfers': 0,
        'revisions': 0,
        'draws': 1,
        'allocations': 1,
        'cash_in': installment * 4,
        'exits_paid': 0,
        'reserve_used': 500000,
        'reserve_refilled': 300000,
        'bridge_drawn': target > 700000 ? target - 700000 : 0,
        'bridge_repaid': 0,
        'bridge_fees_paid': 0,
        'payouts': target,
      },
      'fingerprint': fingerprint,
    };
  }

  return (baseUrl, token) {
    return ApiClient(
      baseUrl: baseUrl,
      token: token,
      httpClient: MockClient((request) async {
        final path = request.url.path;
        final method = request.method;
        Map<String, dynamic>? body;
        if (method == 'POST') {
          body = jsonDecode(request.body) as Map<String, dynamic>;
        }
        if (path == '/v1/client-config') {
          return jsonResponse(<String, dynamic>{
            'api_version': 'v1',
            'auth_mode': 'disabled',
            'demo_mode': true,
          });
        }
        if (path == '/v1/runtime/clock') {
          return jsonResponse(<String, dynamic>{
            'clock': <String, dynamic>{
              'now_at': '2030-01-31T10:00:00Z',
              'tick': '1',
              'updated_at': '2030-01-31T10:00:00Z',
            },
          });
        }
        if (path == '/v1/pools' ||
            path == '/v1/quotas' ||
            path == '/v1/allocations' ||
            path == '/v1/bridge-facilities' ||
            path == '/v1/collaterals' ||
            path == '/v1/defaults') {
          final key = switch (path) {
            '/v1/pools' => 'pools',
            '/v1/quotas' => 'quotas',
            '/v1/allocations' => 'allocations',
            '/v1/bridge-facilities' => 'facilities',
            '/v1/collaterals' => 'collaterals',
            _ => 'defaults',
          };
          return jsonResponse(<String, dynamic>{key: <Map<String, dynamic>>[]});
        }
        if (path == '/v1/campaigns' && method == 'GET') {
          final status = request.url.queryParameters['status'];
          final items = campaigns.values
              .where((item) {
                return status == null ||
                    status.isEmpty ||
                    item['status'] == status;
              })
              .toList()
              .reversed
              .toList();
          return jsonResponse(<String, dynamic>{'campaigns': items});
        }
        if (path == '/v1/campaigns' && method == 'POST') {
          final id = 'campaign-${nextId++}';
          final campaign = <String, dynamic>{
            'id': id,
            'code': body!['code'],
            'name': body['name'],
            'description': body['description'] ?? '',
            'product_type': body['product_type'],
            'status': 'CAMPAIGN_STATUS_DRAFT',
            'currency': body['currency'],
            'term_months': body['term_months'],
            'installment_amount': body['installment_amount'],
            'target_amount': body['target_amount'],
            'target_period': body['target_period'],
            'delivery_strategy': body['delivery_strategy'],
            'split_count': body['split_count'],
            'early_exit_allowed': body['early_exit_allowed'],
            'transfer_allowed': body['transfer_allowed'],
            'revision_allowed': body['revision_allowed'],
            'reserve_target': body['reserve_target'],
            'bridge_cap': body['bridge_cap'],
            'bridge_fee_bps': body['bridge_fee_bps'],
            'policy_version': body['policy_version'],
          };
          campaigns[id] = campaign;
          return jsonResponse(<String, dynamic>{
            'campaign': campaign,
          }, status: 201);
        }
        final updateMatch = RegExp(r'^/v1/campaigns/([^/]+)/update$')
            .firstMatch(path);
        if (updateMatch != null && method == 'POST') {
          final id = updateMatch.group(1)!;
          final campaign = Map<String, dynamic>.from(campaigns[id]!);
          for (final key in <String>[
            'code',
            'name',
            'description',
            'product_type',
            'currency',
            'term_months',
            'installment_amount',
            'target_amount',
            'target_period',
            'delivery_strategy',
            'split_count',
            'early_exit_allowed',
            'transfer_allowed',
            'revision_allowed',
            'reserve_target',
            'bridge_cap',
            'bridge_fee_bps',
            'policy_version',
          ]) {
            if (body!.containsKey(key)) campaign[key] = body[key];
          }
          campaigns[id] = campaign;
          return jsonResponse(<String, dynamic>{'campaign': campaign});
        }
        final actionMatch = RegExp(
          r'^/v1/campaigns/([^/]+)/(activate|archive)$',
        ).firstMatch(path);
        if (actionMatch != null && method == 'POST') {
          final id = actionMatch.group(1)!;
          final action = actionMatch.group(2)!;
          final campaign = Map<String, dynamic>.from(campaigns[id]!);
          campaign['status'] = action == 'activate'
              ? 'CAMPAIGN_STATUS_ACTIVE'
              : 'CAMPAIGN_STATUS_ARCHIVED';
          campaigns[id] = campaign;
          return jsonResponse(<String, dynamic>{'campaign': campaign});
        }
        if (path == '/v1/simulation-studio/runs' && method == 'POST') {
          final scenario = (body!['scenarios'] as List<dynamic>).first
              .toString();
          final seed = body['seed'].toString();
          final periods = body['periods'] as int? ?? 6;
          final results = <Map<String, dynamic>>[];
          for (final rawId in body['campaign_ids'] as List<dynamic>) {
            final campaign = campaigns[rawId.toString()]!;
            final report = reportFor(campaign, scenario, seed, periods);
            results.add(<String, dynamic>{
              'campaign_id': campaign['id'],
              'campaign_code': campaign['code'],
              'campaign_name': campaign['name'],
              'scenario': scenario,
              'passed': true,
              'fingerprint': report['fingerprint'],
              'report_json': jsonEncode(report),
              'error': '',
            });
          }
          return jsonResponse(<String, dynamic>{'results': results});
        }
        return jsonResponse(<String, dynamic>{
          'code': 'NOT_FOUND',
          'message': 'missing $method $path',
        }, status: 404);
      }),
    );
  };
}

Future<void> _selectOperatorTab(WidgetTester tester, String label) async {
  await tester.ensureVisible(find.text(label).first);
  await tester.pumpAndSettle();
  await tester.tap(find.text(label).first);
  await tester.pumpAndSettle();
}

void main() {
  testWidgets(
    'Operators manage campaigns and compare them in Simulation Studio',
    (tester) async {
      await tester.binding.setSurfaceSize(const Size(1400, 3600));
      addTearDown(() => tester.binding.setSurfaceSize(null));
      final controller = AppController(
        initialBaseUrl: 'http://localhost:8080',
        clientFactory: catalogStudioApiFactory(),
      );
      await controller.connect(previewRole: Role.operator);
      await tester.pumpWidget(TrancheApp(controller: controller));
      await tester.pumpAndSettle();

      await tester.tap(find.text('Operatör'));
      await tester.pumpAndSettle();
      await _selectOperatorTab(tester, 'Kampanyalar');
      expect(find.text('Kampanya kataloğu'), findsOneWidget);
      expect(find.text('Henüz kampanya yok'), findsOneWidget);

      // Manual create, edit, activate, and archive through the UI.
      final codeField = find.byWidgetPredicate(
        (widget) =>
            widget is TextField &&
            widget.decoration?.labelText == 'Kampanya kodu',
      );
      final nameField = find.byWidgetPredicate(
        (widget) =>
            widget is TextField &&
            widget.decoration?.labelText == 'Kampanya adı',
      );
      await tester.ensureVisible(codeField);
      await tester.enterText(codeField, 'UI-CAM-1');
      await tester.enterText(nameField, 'UI Kampanyası');
      await tester.ensureVisible(find.text('Kampanya oluştur'));
      await tester.tap(find.text('Kampanya oluştur'));
      await tester.pumpAndSettle();
      expect(
        controller.campaigns.any((item) => item.code == 'UI-CAM-1'),
        isTrue,
      );
      final draft = controller.campaigns.firstWhere(
        (item) => item.code == 'UI-CAM-1',
      );
      expect(draft.status, 'CAMPAIGN_STATUS_DRAFT');

      await tester.ensureVisible(find.text('Düzenle'));
      await tester.tap(find.text('Düzenle'));
      await tester.pumpAndSettle();
      expect(find.text('Taslak kampanyayı düzenle'), findsOneWidget);
      await tester.enterText(nameField, 'UI Kampanyası Güncel');
      await tester.ensureVisible(find.text('Kampanyayı güncelle'));
      await tester.tap(find.text('Kampanyayı güncelle'));
      await tester.pumpAndSettle();
      expect(
        controller.campaigns.firstWhere((item) => item.code == 'UI-CAM-1').name,
        'UI Kampanyası Güncel',
      );

      await tester.ensureVisible(find.text('Aktifleştir'));
      await tester.tap(find.text('Aktifleştir'));
      await tester.pumpAndSettle();
      expect(
        controller.campaigns
            .firstWhere((item) => item.code == 'UI-CAM-1')
            .status,
        'CAMPAIGN_STATUS_ACTIVE',
      );
      await tester.ensureVisible(find.text('Arşivle'));
      await tester.tap(find.text('Arşivle'));
      await tester.pumpAndSettle();
      expect(
        controller.campaigns
            .firstWhere((item) => item.code == 'UI-CAM-1')
            .status,
        'CAMPAIGN_STATUS_ARCHIVED',
      );

      // One-click sample campaigns create three ACTIVE campaigns.
      await tester.ensureVisible(find.text('Örnek kampanyalar'));
      await tester.tap(find.text('Örnek kampanyalar'));
      await tester.pumpAndSettle();
      expect(controller.campaigns.length, 4);
      final active = controller.campaigns
          .where((item) => item.status == 'CAMPAIGN_STATUS_ACTIVE')
          .toList();
      expect(active.length, 3);
      expect(active.map((item) => item.code).toSet(), <String>{
        'KONUT-24',
        'TASIT-60',
        'GENEL-120',
      });
      expect(find.text('KONUT-24'), findsOneWidget);
      expect(find.text('TASIT-60'), findsOneWidget);
      expect(find.text('GENEL-120'), findsOneWidget);

      // Simulation Studio compares selected active campaigns.
      await tester.ensureVisible(find.text('Simülasyon').first);
      await tester.tap(find.text('Simülasyon').first);
      await tester.pumpAndSettle();
      expect(find.text('Kampanya Simülasyon Stüdyosu'), findsOneWidget);
      expect(find.text('Karşılaştırılacak kampanyalar (3/3)'), findsOneWidget);
      await tester.ensureVisible(find.text('Simülasyonu çalıştır'));
      await tester.tap(find.text('Simülasyonu çalıştır'));
      await tester.pumpAndSettle();
      expect(find.text('Karşılaştırma sonuçları (3)'), findsOneWidget);
      expect(find.text('Koruma tamam'), findsNWidgets(3));
      expect(find.textContaining('Konut Tasarrufu 24 Ay'), findsWidgets);
      expect(find.textContaining('24.000,00 TRY'), findsWidgets);
    },
  );
}
