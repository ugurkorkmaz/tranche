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

Map<String, dynamic> mapMoney(Object? value) {
  return value is Map ? Map<String, dynamic>.from(value) : <String, dynamic>{};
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

ApiClientFactory demoApiFactory({List<Map<String, dynamic>>? capturedPosts}) {
  final quotas = <String, Map<String, dynamic>>{};
  final quotaOrder = <String>[];
  final pools = <String, Map<String, dynamic>>{};
  final poolOrder = <String>[];
  final allocations = <Map<String, dynamic>>[];
  final facilities = <Map<String, dynamic>>[];
  final schedulesByQuota = <String, List<Map<String, dynamic>>>{};
  final collaterals = <Map<String, dynamic>>[];
  final defaults = <Map<String, dynamic>>[];
  final exits = <String, Map<String, dynamic>>{};
  final campaigns = <Map<String, dynamic>>[];
  List<Map<String, dynamic>> schedulesFor(String quotaId) {
    return schedulesByQuota.putIfAbsent(quotaId, () {
      final quota = quotas[quotaId];
      final count = quota?['installment_count'] as int? ?? 12;
      final totalFee =
          int.tryParse(
            '${mapMoney(quota?['participation_fee_total'])['amount'] ?? '0'}',
          ) ??
          0;
      return <Map<String, dynamic>>[
        for (var period = 1; period <= count; period++)
          <String, dynamic>{
            'id': 'schedule-$quotaId-$period',
            'quota_id': quotaId,
            'period_no': period,
            'due_on': '2030-${period.toString().padLeft(2, '0')}-28',
            'amount':
                quota?['installment_amount'] ?? moneyJson('TRY', '100000'),
            'fee_amount': moneyJson(
              'TRY',
              '${(totalFee ~/ count) + (period <= totalFee % count ? 1 : 0)}',
            ),
            'status': 'PLANNED',
          },
      ];
    });
  }

  return (baseUrl, token) {
    return ApiClient(
      baseUrl: baseUrl,
      token: token,
      httpClient: MockClient((request) async {
        final path = request.url.path;
        if (request.method == 'POST' && capturedPosts != null) {
          capturedPosts.add(<String, dynamic>{
            'path': path,
            'body': jsonDecode(request.body) as Map<String, dynamic>,
          });
        }
        if (path == '/v1/client-config') {
          return jsonResponse(<String, dynamic>{
            'api_version': 'v1',
            'auth_mode': 'disabled',
            'demo_mode': false,
          });
        }
        if (path == '/v1/pools' && request.method == 'GET') {
          return jsonResponse(<String, dynamic>{
            'pools': <Map<String, dynamic>>[
              for (final id in poolOrder.reversed) pools[id]!,
            ],
          });
        }
        if (path == '/v1/pools' && request.method == 'POST') {
          final pool = poolJson('POOL_STATUS_DRAFT');
          pools['pool-1'] = pool;
          poolOrder.add('pool-1');
          return jsonResponse(<String, dynamic>{'pool': pool}, status: 201);
        }
        if (path == '/v1/pools/pool-1/activate') {
          final pool = poolJson('POOL_STATUS_ACTIVE');
          pools['pool-1'] = pool;
          return jsonResponse(<String, dynamic>{'pool': pool});
        }
        if (path == '/v1/pools/pool-1' && request.method == 'GET') {
          return jsonResponse(<String, dynamic>{
            'pool': pools['pool-1'] ?? poolJson('POOL_STATUS_ACTIVE'),
          });
        }
        if (path == '/v1/quotas' && request.method == 'GET') {
          return jsonResponse(<String, dynamic>{
            'quotas': <Map<String, dynamic>>[
              for (final id in quotaOrder.reversed) quotas[id]!,
            ],
          });
        }
        if (path == '/v1/participation-fees/summary' &&
            request.method == 'GET') {
          var expected = 0;
          var collected = 0;
          var installments = 0;
          for (final quota in quotas.values) {
            expected +=
                int.tryParse(
                  '${mapMoney(quota['participation_fee_total'])['amount'] ?? '0'}',
                ) ??
                0;
            collected +=
                int.tryParse(
                  '${mapMoney(quota['fee_paid_amount'])['amount'] ?? '0'}',
                ) ??
                0;
            installments +=
                int.tryParse(
                  '${mapMoney(quota['paid_amount'])['amount'] ?? '0'}',
                ) ??
                0;
          }
          return jsonResponse(<String, dynamic>{
            'items': quotas.isEmpty
                ? <Map<String, dynamic>>[]
                : <Map<String, dynamic>>[
                    <String, dynamic>{
                      'currency': 'TRY',
                      'scale': 2,
                      'expected_fee': moneyJson('TRY', '$expected'),
                      'collected_fee': moneyJson('TRY', '$collected'),
                      'outstanding_fee': moneyJson(
                        'TRY',
                        '${expected - collected}',
                      ),
                      'collected_installments': moneyJson(
                        'TRY',
                        '$installments',
                      ),
                      'total_collected': moneyJson(
                        'TRY',
                        '${installments + collected}',
                      ),
                      'quota_count': quotas.length,
                    },
                  ],
          });
        }
        if (path == '/v1/pools/pool-1/quotas' && request.method == 'POST') {
          final body = jsonDecode(request.body) as Map<String, dynamic>;
          final id = 'quota-${body['quota_no']}';
          final targetMinor =
              int.tryParse(
                '${mapMoney(body['target_amount'])['amount'] ?? '0'}',
              ) ??
              0;
          final feeFixedMinor =
              int.tryParse(
                '${mapMoney(body['participation_fee_fixed'])['amount'] ?? '0'}',
              ) ??
              0;
          final feeBps = body['participation_fee_bps'] as int? ?? 0;
          final feeTotal =
              feeFixedMinor + (targetMinor * feeBps + 5000) ~/ 10000;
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
            'participation_fee_fixed': moneyJson('TRY', '$feeFixedMinor'),
            'participation_fee_bps': feeBps,
            'participation_fee_total': moneyJson('TRY', '$feeTotal'),
            'fee_paid_amount': moneyJson('TRY', '0'),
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
        final paymentMatch = RegExp(r'^/v1/quotas/([^/]+)/payments$')
            .firstMatch(path);
        if (paymentMatch != null && request.method == 'POST') {
          final quotaId = paymentMatch.group(1)!;
          final body = jsonDecode(request.body) as Map<String, dynamic>;
          final periodNo = body['period_no'] as int;
          final schedules = schedulesFor(quotaId);
          final schedule = schedules.firstWhere(
            (item) => item['period_no'] == periodNo,
          );
          schedule['status'] = 'PAID';
          schedule['paid_at'] = '2030-02-05T09:30:00Z';
          final quota = Map<String, dynamic>.from(quotas[quotaId]!);
          final paidBefore =
              int.tryParse((mapMoney(quota['paid_amount'])['amount']) ?? '0') ??
              0;
          final amount = mapMoney(schedule['amount']);
          final amountMinor = int.tryParse(amount['amount'] ?? '0') ?? 0;
          final fee = mapMoney(schedule['fee_amount']);
          final feeMinor = int.tryParse('${fee['amount'] ?? '0'}') ?? 0;
          final feePaidBefore =
              int.tryParse(
                '${mapMoney(quota['fee_paid_amount'])['amount'] ?? '0'}',
              ) ??
              0;
          quota['paid_amount'] = moneyJson(
            'TRY',
            '${paidBefore + amountMinor}',
          );
          quota['fee_paid_amount'] = moneyJson(
            'TRY',
            '${feePaidBefore + feeMinor}',
          );
          quotas[quotaId] = quota;
          return jsonResponse(<String, dynamic>{
            'payment': <String, dynamic>{
              'id': 'payment-$quotaId-$periodNo',
              'quota_id': quotaId,
              'schedule_id': schedule['id'],
              'period_no': periodNo,
              'amount': schedule['amount'],
              'fee_amount': schedule['fee_amount'],
              'total_amount': moneyJson('TRY', '${amountMinor + feeMinor}'),
              'paid_at': schedule['paid_at'],
              'policy_version':
                  body['policy_version'] ?? quota['policy_version'],
              'reason_code': 'REASON_CODE_QUOTA_PAYMENT',
              'reference': body['reference'] ?? '',
              'ledger_transaction_id': 'ledger-tx-$quotaId-$periodNo',
            },
            'quota': quota,
            'schedule': schedule,
          });
        }
        final exitMatch = RegExp(r'^/v1/quotas/([^/]+)/exits$')
            .firstMatch(path);
        if (exitMatch != null && request.method == 'POST') {
          final quotaId = exitMatch.group(1)!;
          final body = jsonDecode(request.body) as Map<String, dynamic>;
          final exitId = 'exit-$quotaId';
          final maxMonths = (body['max_months'] as int?) ?? 0;
          final installments = <Map<String, dynamic>>[];
          if (body['settlement_mode'] == 'SETTLEMENT_MODE_INSTALLMENTS' &&
              maxMonths > 0) {
            final settlement = mapMoney(body['settlement_amount']);
            final total = int.tryParse('${settlement['amount']}') ?? 0;
            final base = total ~/ maxMonths;
            final remainder = total % maxMonths;
            for (var no = 1; no <= maxMonths; no++) {
              final amount = base + (no == maxMonths ? remainder : 0);
              installments.add(<String, dynamic>{
                'id': 'exit-installment-$quotaId-$no',
                'exit_id': exitId,
                'installment_no': no,
                'amount': moneyJson('TRY', '$amount'),
                'due_on': '2030-03-01',
                'status': 'INSTALLMENT_STATUS_PLANNED',
              });
            }
          }
          final exitRecord = <String, dynamic>{
            'id': exitId,
            'quota_id': quotaId,
            'settlement_mode': body['settlement_mode'],
            'installment_trigger':
                body['installment_trigger'] ??
                'INSTALLMENT_TRIGGER_UNSPECIFIED',
            'max_months': maxMonths,
            'principal_base': body['principal_base'],
            'withheld_amount': body['withheld_amount'],
            'settlement_amount': body['settlement_amount'],
            'paid_amount': moneyJson('TRY', '0'),
            'state': 'EXIT_STATE_REQUESTED',
            'policy_version': body['policy_version'],
            'reason_code': 'REASON_CODE_EARLY_EXIT',
            'installments': installments,
            'created_at': '2030-02-06T09:30:00Z',
          };
          exits[exitId] = exitRecord;
          return jsonResponse(<String, dynamic>{
            'exit': exitRecord,
          }, status: 201);
        }
        final settleMatch = RegExp(
          r'^/v1/exits/([^/]+)/installments/(\d+)/settle$',
        ).firstMatch(path);
        if (settleMatch != null && request.method == 'POST') {
          final exitId = settleMatch.group(1)!;
          final installmentNo = int.parse(settleMatch.group(2)!);
          final exitRecord = exits[exitId]!;
          final installments = exitRecord['installments'] as List<dynamic>;
          var paidTotal = 0;
          var allPaid = true;
          for (final raw in installments) {
            final item = raw as Map<String, dynamic>;
            if (item['installment_no'] == installmentNo) {
              item['status'] = 'INSTALLMENT_STATUS_PAID';
              item['paid_at'] = '2030-03-05T09:30:00Z';
            }
            if (item['status'] == 'INSTALLMENT_STATUS_PAID') {
              final amount = mapMoney(item['amount']);
              paidTotal += int.tryParse('${amount['amount']}') ?? 0;
            } else {
              allPaid = false;
            }
          }
          exitRecord['paid_amount'] = moneyJson('TRY', '$paidTotal');
          if (allPaid) {
            exitRecord['state'] = 'EXIT_STATE_SETTLED';
            final quotaId = exitRecord['quota_id'] as String;
            final quota = Map<String, dynamic>.from(quotas[quotaId]!);
            quota['state'] = 'QUOTA_STATE_EARLY_EXIT_SETTLED';
            quotas[quotaId] = quota;
          }
          return jsonResponse(<String, dynamic>{'exit': exitRecord});
        }
        if (path.startsWith('/v1/quotas/') && path.endsWith('/schedules')) {
          final quotaId = path.split('/')[3];
          return jsonResponse(<String, dynamic>{
            'schedules': schedulesFor(quotaId),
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
        if (path == '/v1/bridge-facilities' && request.method == 'GET') {
          return jsonResponse(<String, dynamic>{'facilities': facilities});
        }
        if (path == '/v1/bridge-facilities' && request.method == 'POST') {
          final body = jsonDecode(request.body) as Map<String, dynamic>;
          final facility = <String, dynamic>{
            'id': 'facility-${facilities.length + 1}',
            'code': body['code'],
            'provider_name': body['provider_name'],
            'cap_amount': body['cap_amount'],
            'fee_bps': body['fee_bps'],
            'status': 'BRIDGE_FACILITY_STATUS_ACTIVE',
            'policy_version': 'v1',
          };
          facilities.add(facility);
          return jsonResponse(<String, dynamic>{
            'facility': facility,
          }, status: 201);
        }
        if (path == '/v1/allocations' && request.method == 'GET') {
          return jsonResponse(<String, dynamic>{'allocations': allocations});
        }
        if (path == '/v1/allocations' && request.method == 'POST') {
          final body = jsonDecode(request.body) as Map<String, dynamic>;
          final plan = body['plan'] as Map<String, dynamic>;
          final allocation = <String, dynamic>{
            'id': 'alloc-${allocations.length + 1}',
            'quota_id': plan['quota_id'],
            'pool_id': 'pool-1',
            'plan': plan,
            'state': 'ALLOCATION_STATE_DRAFT',
            'reason_code': plan['reason_code'],
            'draw_entry_id': body['draw_entry_id'] ?? '',
          };
          allocations.add(allocation);
          return jsonResponse(<String, dynamic>{
            'allocation': allocation,
          }, status: 201);
        }
        if (path == '/v1/collaterals' && request.method == 'GET') {
          return jsonResponse(<String, dynamic>{'collaterals': collaterals});
        }
        if (path == '/v1/defaults' && request.method == 'GET') {
          return jsonResponse(<String, dynamic>{'defaults': defaults});
        }
        if (path == '/v1/campaigns' && request.method == 'GET') {
          return jsonResponse(<String, dynamic>{'campaigns': campaigns});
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

  testWidgets('Simulation is absent from the product even in demo mode', (
    tester,
  ) async {
    final controller = AppController(
      initialBaseUrl: 'http://localhost:8080',
      clientFactory: shellApiFactory(demoMode: true),
    );
    await controller.connect(previewRole: Role.operator);
    await tester.pumpWidget(TrancheApp(controller: controller));
    await tester.pumpAndSettle();

    expect(find.text('Taksitle birikim, sırayla teslimat'), findsOneWidget);
    expect(find.textContaining('Ödeme kanalı bağlı değil'), findsOneWidget);
    expect(find.text('Simülasyon'), findsNothing);
    expect(find.text('Sanal saat'), findsNothing);
  });

  testWidgets('Operator campaigns tab is view-only and selects a campaign', (
    tester,
  ) async {
    await tester.binding.setSurfaceSize(const Size(1400, 2400));
    addTearDown(() => tester.binding.setSurfaceSize(null));
    final controller = AppController(
      initialBaseUrl: 'http://localhost:8080',
      clientFactory: shellApiFactory(demoMode: false),
    );
    await controller.connect(previewRole: Role.operator);
    await tester.pumpWidget(TrancheApp(controller: controller));
    await tester.pumpAndSettle();

    await tester.tap(find.text('Operatör'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Kampanyalar (görüntüle)'));
    await tester.pumpAndSettle();
    expect(find.textContaining('Yönetim panelinden yapılır'), findsOneWidget);
    expect(find.text('Kampanya oluştur'), findsNothing);
    expect(find.text('Henüz aktif kampanya yok'), findsOneWidget);
  });

  testWidgets('Language switch updates navigation and overview copy', (
    tester,
  ) async {
    final controller = AppController(
      initialBaseUrl: 'http://localhost:8080',
      clientFactory: shellApiFactory(demoMode: false),
    );
    await controller.connect(previewRole: Role.operator);
    await tester.pumpWidget(TrancheApp(controller: controller));
    await tester.pumpAndSettle();
    expect(find.text('Genel Bakış'), findsOneWidget);
    expect(find.text('Taksitle birikim, sırayla teslimat'), findsOneWidget);

    controller.setLanguage('en');
    await tester.pumpAndSettle();
    expect(find.text('Overview'), findsOneWidget);
    expect(find.text('Member'), findsOneWidget);
    expect(find.text('Operator'), findsOneWidget);
    expect(find.text('Admin'), findsOneWidget);
    expect(find.text('Save together, receive in turn'), findsOneWidget);
    expect(find.text('Participation fee revenue'), findsOneWidget);

    controller.setLanguage('tr');
    await tester.pumpAndSettle();
    expect(find.text('Taksitle birikim, sırayla teslimat'), findsOneWidget);
  });

  testWidgets(
    'Admin panel shows company, pricing, users, audit, and system tabs',
    (tester) async {
      final controller = AppController(
        initialBaseUrl: 'http://localhost:8080',
        clientFactory: shellApiFactory(demoMode: true),
      );
      await controller.connect(previewRole: Role.admin);
      await tester.pumpWidget(TrancheApp(controller: controller));
      await tester.pumpAndSettle();

      await tester.tap(find.text('Yönetim'));
      await tester.pumpAndSettle();
      expect(find.text('Yönetim paneli'), findsOneWidget);
      expect(find.text('Şirket Özeti'), findsOneWidget);
      expect(find.text('Kampanyalar ve Fiyatlandırma'), findsOneWidget);
      expect(find.text('Kullanıcılar ve Yetkiler'), findsOneWidget);
      expect(find.text('Kayıtlar ve Denetim'), findsOneWidget);
      expect(find.text('Sistem Durumu'), findsOneWidget);

      await tester.tap(find.text('Kullanıcılar ve Yetkiler'));
      await tester.pumpAndSettle();
      expect(find.text('GitHub rol eşlemesi'), findsOneWidget);

      await tester.tap(find.text('Sistem Durumu'));
      await tester.pumpAndSettle();
      expect(find.textContaining('Ödeme kanalı bağlı değil'), findsWidgets);
    },
  );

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
    expect(find.text('Operatör paneli operatör rolü ister'), findsOneWidget);

    await tester.tap(find.text('Katılımcı'));
    await tester.pumpAndSettle();
    expect(find.text('Katılımcı paneli'), findsOneWidget);
    expect(find.text('Plan seçin'), findsOneWidget);
  });

  testWidgets('Connection screen connects to a mock API', (tester) async {
    final controller = AppController(
      initialBaseUrl: 'http://localhost:8080',
      clientFactory: shellApiFactory(demoMode: false),
    );
    await tester.pumpWidget(TrancheApp(controller: controller));
    await tester.pumpAndSettle();
    expect(find.text('Tranche’a giriş yapın'), findsOneWidget);
    await tester.ensureVisible(find.text('Demo’yu başlat'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Demo’yu başlat'));
    await tester.pumpAndSettle();
    expect(controller.connected, isTrue);
    expect(find.text('Taksitle birikim, sırayla teslimat'), findsOneWidget);
    expect(find.text('Demo havuzunu oluştur'), findsOneWidget);
  });

  testWidgets('Connection screen promotes GitHub login when OAuth is enabled', (
    tester,
  ) async {
    final controller = AppController(
      initialBaseUrl: 'http://localhost:8080',
      clientFactory: (baseUrl, token) {
        return ApiClient(
          baseUrl: baseUrl,
          token: token,
          httpClient: MockClient((request) async {
            if (request.url.path == '/v1/client-config') {
              return jsonResponse(<String, dynamic>{
                'api_version': 'v1',
                'auth_mode': 'jwt',
                'demo_mode': false,
                'github_oauth_enabled': true,
                'github_login_url': '/v1/auth/github/login',
              });
            }
            return jsonResponse(<String, dynamic>{
              'code': 'NOT_FOUND',
              'message': 'missing',
            }, status: 404);
          }),
        );
      },
    );
    await tester.pumpWidget(TrancheApp(controller: controller));
    await tester.pumpAndSettle();
    expect(find.text('Tranche’a giriş yapın'), findsOneWidget);
    expect(find.text('GitHub ile giriş yap'), findsOneWidget);
    expect(find.text('Geliştirici bağlantısı'), findsOneWidget);
    controller.setLanguage('en');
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
      expect(find.text('Kayıtlı kayıtlar'), findsOneWidget);
      expect(find.text('Havuz: 1'), findsOneWidget);
      expect(find.text('Katılımcı planı: 4'), findsOneWidget);
      expect(find.text('Teslimat: 1'), findsOneWidget);
      expect(find.text('Teslimatlar (1)'), findsOneWidget);
      expect(find.text('Para dengesi'), findsOneWidget);
      expect(find.text('Katılım payı geliri'), findsOneWidget);
      expect(find.text('960,00 TRY'), findsWidgets);
      expect(find.textContaining('Dengede'), findsWidgets);
      expect(find.text('12.000,00 TRY'), findsWidgets);
      expect(find.text('Ayşe Yılmaz'), findsWidgets);

      await tester.ensureVisible(find.text('Planı aç').first);
      await tester.pumpAndSettle();
      await tester.tap(find.text('Planı aç').first);
      await tester.pumpAndSettle();
      expect(find.text('Katılımcı paneli'), findsOneWidget);
      expect(find.textContaining('Ayşe Yılmaz'), findsWidgets);
      expect(find.text('Taksit planı ve ödemeler'), findsOneWidget);
    },
  );
  testWidgets(
    'Operator records a payment and requests early exit in Member view',
    (tester) async {
      final capturedPosts = <Map<String, dynamic>>[];
      final controller = AppController(
        initialBaseUrl: 'http://localhost:8080',
        clientFactory: demoApiFactory(capturedPosts: capturedPosts),
      );
      await controller.connect(previewRole: Role.operator);
      await controller.createDemoWorkspace();
      await tester.pumpWidget(TrancheApp(controller: controller));
      await tester.pumpAndSettle();

      await tester.ensureVisible(find.text('Planı aç').first);
      await tester.pumpAndSettle();
      await tester.tap(find.text('Planı aç').first);
      await tester.pumpAndSettle();
      expect(find.text('Katılımcı paneli'), findsOneWidget);
      expect(find.text('Tahsilat kaydet'), findsWidgets);
      expect(find.text('TOPLAM KATILIM PAYI'), findsOneWidget);
      expect(find.text('240,00 TRY'), findsWidgets);
      expect(find.text('Katılım payı'), findsOneWidget);
      expect(find.text('20,00 TRY'), findsWidgets);

      await tester.ensureVisible(find.text('Tahsilat kaydet').first);
      await tester.pumpAndSettle();
      await tester.tap(find.text('Tahsilat kaydet').first);
      await tester.pumpAndSettle();
      expect(find.textContaining('Tahsilat kaydet · K-101'), findsOneWidget);
      expect(
        find.textContaining('katılım payı 20,00 TRY = 1.020,00 TRY'),
        findsOneWidget,
      );
      final referenceField = find.byWidgetPredicate(
        (widget) =>
            widget is TextField &&
            widget.decoration?.labelText ==
                'Banka makbuz / referans (isteğe bağlı)',
      );
      await tester.enterText(referenceField, 'BANK-TEST-1');
      await tester.tap(find.text('Tahsilatı kaydet'));
      await tester.pumpAndSettle();

      expect(
        find.textContaining('Tahsilat kaydedildi: 1.020,00 TRY'),
        findsOneWidget,
      );
      final paymentPosts = capturedPosts
          .where((entry) => entry['path'] == '/v1/quotas/quota-K-101/payments')
          .toList();
      expect(paymentPosts, hasLength(1));
      expect(
        (paymentPosts.single['body'] as Map<String, dynamic>)['reference'],
        'BANK-TEST-1',
      );
      expect(
        (paymentPosts.single['body'] as Map<String, dynamic>)['period_no'],
        1,
      );

      await tester.ensureVisible(find.text('Erken çıkış talebi oluştur'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Erken çıkış talebi oluştur'));
      await tester.pumpAndSettle();
      expect(find.textContaining('Erken çıkış talebi · K-101'), findsOneWidget);
      await tester.tap(find.text('Talebi gönder'));
      await tester.pumpAndSettle();
      expect(
        capturedPosts.any(
          (entry) => entry['path'] == '/v1/quotas/quota-K-101/exits',
        ),
        isTrue,
      );
      expect(find.text('Erken çıkış planı'), findsOneWidget);
      expect(find.text('Talep edildi'), findsWidgets);
      expect(find.text('Taksiti öde'), findsOneWidget);
      await tester.ensureVisible(find.text('Taksiti öde'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Taksiti öde'));
      await tester.pumpAndSettle();
      expect(
        capturedPosts.any(
          (entry) =>
              entry['path'] ==
              '/v1/exits/exit-quota-K-101/installments/1/settle',
        ),
        isTrue,
      );
      expect(find.text('Taksiti öde'), findsNothing);
      expect(find.text('Kapandı'), findsWidgets);
      expect(find.text('Erken çıkışla kapandı'), findsWidgets);
    },
  );
}
