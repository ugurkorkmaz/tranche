import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:tranche_frontend/app.dart';
import 'package:tranche_frontend/core/api_client.dart';
import 'package:tranche_frontend/core/jwt.dart';
import 'package:tranche_frontend/state/app_controller.dart';
import 'package:tranche_frontend/theme/app_theme.dart';
import 'package:tranche_frontend/widgets/role_gate.dart';

http.Response jsonResponse(Object body, {int status = 200}) {
  return http.Response(
    jsonEncode(body),
    status,
    headers: <String, String>{'content-type': 'application/json'},
  );
}

ApiClientFactory shellApiFactory({required bool demoMode}) {
  return (baseUrl, token) {
    return ApiClient(
      baseUrl: baseUrl,
      token: token,
      httpClient: MockClient((request) async {
        if (request.url.path == '/v1/client-config') {
          return jsonResponse(<String, dynamic>{
            'api_version': 'v1',
            'auth_mode': 'disabled',
            'demo_mode': demoMode,
          });
        }
        if (request.url.path == '/v1/runtime/clock') {
          return jsonResponse(<String, dynamic>{
            'clock': <String, dynamic>{
              'now_at': '2030-01-01T00:00:00Z',
              'tick': '1',
              'updated_at': '2030-01-01T00:00:00Z',
            },
          });
        }
        return jsonResponse(<String, dynamic>{
          'code': 'NOT_FOUND',
          'message': 'missing',
        }, status: 404);
      }),
    );
  };
}

Map<String, dynamic> moneyJson(String currency, String amount) {
  return <String, dynamic>{'currency': currency, 'amount': amount, 'scale': 2};
}

Map<String, dynamic> poolJson(String status) {
  return <String, dynamic>{
    'id': 'pool-1',
    'code': 'DEMO-TEST',
    'name': 'Demo Tasarruf Havuzu',
    'currency': <String, dynamic>{'currency': 'TRY', 'scale': 2},
    'delivery_strategy': 'DELIVERY_STRATEGY_LOTTERY',
    'status': status,
    'policy_version': 'v1',
    'starts_on': '2030-01-31',
  };
}

ApiClientFactory demoApiFactory() {
  final quotas = <String, Map<String, dynamic>>{};
  final quotaOrder = <String>[];
  return (baseUrl, token) {
    return ApiClient(
      baseUrl: baseUrl,
      token: token,
      httpClient: MockClient((request) async {
        final path = request.url.path;
        if (path == '/v1/client-config') {
          return jsonResponse(<String, dynamic>{
            'api_version': 'v1',
            'auth_mode': 'disabled',
            'demo_mode': false,
          });
        }
        if (path == '/v1/pools' && request.method == 'POST') {
          return jsonResponse(<String, dynamic>{
            'pool': poolJson('POOL_STATUS_DRAFT'),
          }, status: 201);
        }
        if (path == '/v1/pools/pool-1/activate') {
          return jsonResponse(<String, dynamic>{
            'pool': poolJson('POOL_STATUS_ACTIVE'),
          });
        }
        if (path == '/v1/pools/pool-1' && request.method == 'GET') {
          return jsonResponse(<String, dynamic>{
            'pool': poolJson('POOL_STATUS_ACTIVE'),
          });
        }
        if (path == '/v1/pools/pool-1/quotas' && request.method == 'POST') {
          final body = jsonDecode(request.body) as Map<String, dynamic>;
          final id = 'quota-${body['quota_no']}';
          final quota = <String, dynamic>{
            'id': id,
            'pool_id': 'pool-1',
            'quota_no': body['quota_no'],
            'participant_id': body['participant_id'],
            'state': 'QUOTA_STATE_PENDING',
            'target_amount': body['target_amount'],
            'paid_amount': moneyJson('TRY', '0'),
            'installment_amount': body['installment_amount'],
            'installment_count': body['installment_count'],
            'target_period': body['target_period'],
            'delivery_strategy': 'DELIVERY_STRATEGY_LOTTERY',
            'policy_version': 'v1',
          };
          quotas[id] = quota;
          quotaOrder.add(id);
          return jsonResponse(<String, dynamic>{'quota': quota}, status: 201);
        }
        final stateMatch = RegExp(r'^/v1/quotas/([^/]+)/state$')
            .firstMatch(path);
        if (stateMatch != null) {
          final id = stateMatch.group(1)!;
          final quota = Map<String, dynamic>.from(quotas[id]!);
          quota['state'] = 'QUOTA_STATE_ACTIVE';
          quotas[id] = quota;
          return jsonResponse(<String, dynamic>{'quota': quota});
        }
        if (path.startsWith('/v1/quotas/') && path.endsWith('/schedules')) {
          return jsonResponse(<String, dynamic>{
            'schedules': <Map<String, dynamic>>[
              <String, dynamic>{
                'id': 'schedule-1',
                'quota_id': 'quota-K-101',
                'period_no': 1,
                'due_on': '2030-01-31',
                'amount': moneyJson('TRY', '100000'),
                'status': 'PLANNED',
              },
            ],
          });
        }
        final quotaMatch = RegExp(r'^/v1/quotas/([^/]+)$').firstMatch(path);
        if (quotaMatch != null && request.method == 'GET') {
          return jsonResponse(<String, dynamic>{
            'quota': quotas[quotaMatch.group(1)!],
          });
        }
        if (path == '/v1/pools/pool-1/draws') {
          final drawBody = jsonDecode(request.body) as Map<String, dynamic>;
          final entries = <Map<String, dynamic>>[];
          for (var i = 0; i < quotaOrder.length; i++) {
            entries.add(<String, dynamic>{
              'id': 'entry-${i + 1}',
              'quota_id': quotaOrder[i],
              'position': i + 1,
              'selected': i == 0,
              'selected_rank': i == 0 ? 1 : 0,
            });
          }
          return jsonResponse(<String, dynamic>{
            'draw': <String, dynamic>{
              'id': 'draw-1',
              'pool_id': 'pool-1',
              'period': drawBody['period'],
              'draw_no': drawBody['draw_no'],
              'algorithm': 'sha256-fisher-yates-v1',
              'policy_version': 'v1',
              'reason_code': 'REASON_CODE_LOTTERY_DRAW',
              'drawn_at': '2030-01-31T10:00:00Z',
              'entries': entries,
            },
          });
        }
        if (path == '/v1/pools/pool-1/reserve') {
          final body = jsonDecode(request.body) as Map<String, dynamic>;
          return jsonResponse(<String, dynamic>{
            'reserve': <String, dynamic>{
              'id': 'reserve-1',
              'pool_id': 'pool-1',
              'currency': <String, dynamic>{'currency': 'TRY', 'scale': 2},
              'target_amount': body['target_amount'],
              'available_amount': moneyJson('TRY', '0'),
              'policy_version': 'v1',
            },
          });
        }
        if (path == '/v1/bridge-facilities') {
          final body = jsonDecode(request.body) as Map<String, dynamic>;
          return jsonResponse(<String, dynamic>{
            'facility': <String, dynamic>{
              'id': 'facility-1',
              'code': body['code'],
              'provider_name': body['provider_name'],
              'cap_amount': body['cap_amount'],
              'fee_bps': body['fee_bps'],
              'status': 'BRIDGE_FACILITY_STATUS_ACTIVE',
              'policy_version': 'v1',
            },
          }, status: 201);
        }
        if (path == '/v1/allocations') {
          final body = jsonDecode(request.body) as Map<String, dynamic>;
          final plan = body['plan'] as Map<String, dynamic>;
          return jsonResponse(<String, dynamic>{
            'allocation': <String, dynamic>{
              'id': 'alloc-1',
              'quota_id': plan['quota_id'],
              'pool_id': 'pool-1',
              'plan': plan,
              'state': 'ALLOCATION_STATE_DRAFT',
              'reason_code': plan['reason_code'],
              'draw_entry_id': body['draw_entry_id'],
            },
          }, status: 201);
        }
        if (path == '/v1/pools/pool-1/period-closes') {
          final body = jsonDecode(request.body) as Map<String, dynamic>;
          final period = body['period'] as int;
          if (period == 1) {
            return jsonResponse(<String, dynamic>{
              'pool_id': 'pool-1',
              'period': 1,
              'currency': <String, dynamic>{'currency': 'TRY', 'scale': 2},
              'policy_version': 'v1',
              'reserve_used': '0',
              'reserve_refilled': '500000',
              'bridge_drawn': '0',
              'bridge_repaid': '0',
              'bridge_fees_paid': '0',
              'payouts': '0',
              'closing_cash': '0',
              'funded_allocation_ids': <String>[],
              'bridge_tranche_ids': <String>[],
              'conservation': <String, dynamic>{
                'pool_id': 'pool-1',
                'period': 1,
                'currency': <String, dynamic>{'currency': 'TRY', 'scale': 2},
                'opening_cash': '0',
                'cash_in': '500000',
                'reserve_used': '0',
                'bridge_drawn': '0',
                'exits_paid': '0',
                'payouts': '0',
                'bridge_repaid': '0',
                'bridge_fees_paid': '0',
                'reserve_refilled': '500000',
                'closing_cash': '0',
                'difference': '0',
                'balanced': true,
              },
            });
          }
          final conservation = <String, dynamic>{
            'pool_id': 'pool-1',
            'period': 2,
            'currency': <String, dynamic>{'currency': 'TRY', 'scale': 2},
            'opening_cash': '0',
            'cash_in': '400000',
            'reserve_used': '500000',
            'bridge_drawn': '300000',
            'exits_paid': '0',
            'payouts': '1200000',
            'bridge_repaid': '0',
            'bridge_fees_paid': '0',
            'reserve_refilled': '0',
            'closing_cash': '0',
            'difference': '0',
            'balanced': true,
          };
          return jsonResponse(<String, dynamic>{
            'pool_id': 'pool-1',
            'period': 2,
            'currency': <String, dynamic>{'currency': 'TRY', 'scale': 2},
            'policy_version': 'v1',
            'reserve_used': '500000',
            'reserve_refilled': '0',
            'bridge_drawn': '300000',
            'bridge_repaid': '0',
            'bridge_fees_paid': '0',
            'payouts': '1200000',
            'closing_cash': '0',
            'funded_allocation_ids': <String>['alloc-1'],
            'bridge_tranche_ids': <String>['tranche-1'],
            'conservation': conservation,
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
        return jsonResponse(<String, dynamic>{
          'code': 'NOT_FOUND',
          'message': 'missing $path',
        }, status: 404);
      }),
    );
  };
}

void main() {
  testWidgets('RoleGate shows a clear locked state for an insufficient role', (
    tester,
  ) async {
    final controller = AppController(
      clientFactory: shellApiFactory(demoMode: false),
    );
    controller.setPreviewRole(Role.member);
    await tester.pumpWidget(
      MaterialApp(
        theme: buildAppTheme(),
        home: Scaffold(
          body: RoleGate(
            controller: controller,
            requiredRole: Role.operator,
            featureName: 'Operatör görünümü',
            child: const Text('secret operator controls'),
          ),
        ),
      ),
    );
    expect(find.text('secret operator controls'), findsNothing);
    expect(find.text('Operatör görünümü operatör rolü ister'), findsOneWidget);
    expect(find.textContaining('Şu anki rolünüz: katılımcı'), findsOneWidget);
  });

  testWidgets('Simulation navigation is hidden when demo mode is off', (
    tester,
  ) async {
    final controller = AppController(
      initialBaseUrl: 'http://localhost:8080',
      clientFactory: shellApiFactory(demoMode: false),
    );
    await controller.connect(previewRole: Role.operator);
    await tester.pumpWidget(TrancheApp(controller: controller));
    await tester.pumpAndSettle();

    expect(find.text('Tasarruf havuzunuzu anlayın ve yönetin'), findsOneWidget);
    expect(find.text('Simülasyon'), findsNothing);
    expect(find.text('Sanal saat'), findsNothing);
  });

  testWidgets('Simulation view is available when demo mode is on', (
    tester,
  ) async {
    final controller = AppController(
      initialBaseUrl: 'http://localhost:8080',
      clientFactory: shellApiFactory(demoMode: true),
    );
    await controller.connect(previewRole: Role.operator);
    await tester.pumpWidget(TrancheApp(controller: controller));
    await tester.pumpAndSettle();

    expect(find.text('Simülasyon'), findsOneWidget);
    await tester.tap(find.text('Simülasyon'));
    await tester.pumpAndSettle();
    expect(find.text('Sanal saat'), findsOneWidget);
    expect(find.text('Simülasyon çalıştırmaları'), findsOneWidget);
    expect(find.text('+1 saat'), findsOneWidget);
  });

  testWidgets('Member preview role is gated out of the operator workspace', (
    tester,
  ) async {
    final controller = AppController(
      initialBaseUrl: 'http://localhost:8080',
      clientFactory: shellApiFactory(demoMode: false),
    );
    await controller.connect(previewRole: Role.member);
    await tester.pumpWidget(TrancheApp(controller: controller));
    await tester.pumpAndSettle();

    await tester.tap(find.text('Operatör'));
    await tester.pumpAndSettle();
    expect(find.text('Operatör görünümü operatör rolü ister'), findsOneWidget);

    await tester.tap(find.text('Katılımcı'));
    await tester.pumpAndSettle();
    expect(find.text('Katılımcı görünümü'), findsOneWidget);
    expect(find.text('Kota seçin'), findsOneWidget);
  });

  testWidgets('Connection screen connects to a mock API', (tester) async {
    final controller = AppController(
      initialBaseUrl: 'http://localhost:8080',
      clientFactory: shellApiFactory(demoMode: false),
    );
    await tester.pumpWidget(TrancheApp(controller: controller));
    await tester.pumpAndSettle();
    expect(find.text('API’ye bağlanın'), findsOneWidget);
    await tester.ensureVisible(find.text('Bağlan'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Bağlan'));
    await tester.pumpAndSettle();
    expect(controller.connected, isTrue);
    expect(find.text('Tasarruf havuzunuzu anlayın ve yönetin'), findsOneWidget);
    expect(find.text('Demo havuzunu oluştur'), findsOneWidget);
  });

  testWidgets(
    'Guided demo story shows funding breakdown and opens a participant quota',
    (tester) async {
      final controller = AppController(
        initialBaseUrl: 'http://localhost:8080',
        clientFactory: demoApiFactory(),
      );
      await controller.connect(previewRole: Role.operator);
      final summary = await controller.createDemoWorkspace();
      expect(summary.winnerParticipantName, 'Ayşe Yılmaz');
      expect(summary.winnerQuota.quotaNo, 'K-101');
      expect(summary.quotas.length, 4);
      expect(summary.closeResult.conservation?.balanced, isTrue);
      expect(summary.closeResult.reserveUsed, 500000);
      expect(summary.closeResult.bridgeDrawn, 300000);
      expect(summary.closeResult.payouts, 1200000);

      await tester.pumpWidget(TrancheApp(controller: controller));
      await tester.pumpAndSettle();

      expect(find.textContaining('Demo hazır'), findsOneWidget);
      expect(find.text('Teslimat nasıl finanse edildi?'), findsOneWidget);
      expect(find.text('Koruma raporu'), findsOneWidget);
      expect(find.textContaining('Dengede'), findsWidgets);
      expect(find.text('12.000,00 TRY'), findsWidgets);
      expect(find.text('Ayşe Yılmaz'), findsWidgets);

      await tester.ensureVisible(find.text('Kotayı aç').first);
      await tester.pumpAndSettle();
      await tester.tap(find.text('Kotayı aç').first);
      await tester.pumpAndSettle();
      expect(find.text('Katılımcı görünümü'), findsOneWidget);
      expect(find.textContaining('Ayşe Yılmaz'), findsWidgets);
      expect(find.text('Taksit planı ve ödemeler'), findsOneWidget);
    },
  );
}
