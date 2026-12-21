import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:tranche_frontend/app.dart';
import 'package:tranche_frontend/core/api_client.dart';
import 'package:tranche_frontend/core/jwt.dart';
import 'package:tranche_frontend/state/app_controller.dart';
import 'package:tranche_frontend/widgets/ui.dart';

http.Response jsonResponse(Object body, {int status = 200}) {
  return http.Response(
    jsonEncode(body),
    status,
    headers: <String, String>{'content-type': 'application/json'},
  );
}

Map<String, dynamic> moneyJson(String amount) {
  return <String, dynamic>{'currency': 'TRY', 'amount': amount, 'scale': 2};
}

Map<String, dynamic> mapMoney(Object? value) {
  return value is Map ? Map<String, dynamic>.from(value) : <String, dynamic>{};
}

Map<String, dynamic> quotaJson({
  String id = 'q-1',
  String participantId = 'u-1',
  String target = '1200000',
  String installment = '100000',
}) {
  return <String, dynamic>{
    'id': id,
    'pool_id': 'p-1',
    'quota_no': 'Q-101',
    'participant_id': participantId,
    'state': 'QUOTA_STATE_ACTIVE',
    'target_amount': moneyJson(target),
    'paid_amount': moneyJson('0'),
    'installment_amount': moneyJson(installment),
    'installment_count': 12,
    'target_period': 3,
    'delivery_strategy': 'DELIVERY_STRATEGY_LOTTERY',
    'policy_version': 'v1',
  };
}

Map<String, dynamic> trancheJson({
  String state = 'BRIDGE_TRANCHE_STATE_AVAILABLE',
  String outstanding = '0',
}) {
  return <String, dynamic>{
    'id': 't-1',
    'facility_id': 'f-1',
    'pool_id': 'p-1',
    'principal_amount': moneyJson('1000000'),
    'outstanding_amount': moneyJson(outstanding),
    'state': state,
    'due_on': '2030-06-30',
    'policy_version': 'v1',
    'reason_code': 'REASON_CODE_FUNDED_BY_HYBRID_BRIDGE',
  };
}

ApiClientFactory operatorApiFactory({
  required List<Map<String, dynamic>> capturedPosts,
}) {
  final pool = <String, dynamic>{
    'id': 'p-1',
    'code': 'OPS-1',
    'name': 'Operasyon Havuzu',
    'currency': <String, dynamic>{'currency': 'TRY', 'scale': 2},
    'delivery_strategy': 'DELIVERY_STRATEGY_LOTTERY',
    'status': 'POOL_STATUS_ACTIVE',
    'policy_version': 'v1',
    'starts_on': '2030-01-31',
  };
  final quota = quotaJson();
  final facility = <String, dynamic>{
    'id': 'f-1',
    'code': 'BR-1',
    'provider_name': 'Köprü Bankası',
    'cap_amount': moneyJson('5000000'),
    'fee_bps': 150,
    'status': 'BRIDGE_FACILITY_STATUS_ACTIVE',
    'policy_version': 'v1',
  };
  final allocations = <Map<String, dynamic>>[];
  final collaterals = <Map<String, dynamic>>[
    <String, dynamic>{
      'id': 'c-1',
      'quota_id': 'q-1',
      'participant_id': 'u-1',
      'collateral_type': 'PROPERTY',
      'description': 'Demo teminat',
      'appraised_value': moneyJson('1500000'),
      'state': 'COLLATERAL_STATE_PLEDGED',
      'policy_version': 'v1',
    },
  ];
  final defaults = <Map<String, dynamic>>[
    <String, dynamic>{
      'id': 'd-1',
      'quota_id': 'q-1',
      'collateral_id': 'c-1',
      'state': 'DEFAULT_STATE_OPEN',
      'missed_amount': moneyJson('100000'),
      'policy_version': 'v1',
      'reason_code': 'REASON_CODE_COLLATERAL_DEFAULT',
      'opened_at': '2030-02-01T09:00:00Z',
      'actions': <Map<String, dynamic>>[],
    },
  ];
  final auditLogs = <Map<String, dynamic>>[
    <String, dynamic>{
      'id': '1',
      'actor_ref': 'ops-1',
      'action': 'POOL_ACTIVATED',
      'entity_type': 'pool',
      'entity_id': 'p-1',
      'policy_version': 'v1',
      'reason_code': 'TEST_REASON',
      'metadata': '{"step":1}',
      'created_at': '2030-02-01T09:00:00Z',
    },
    <String, dynamic>{
      'id': '2',
      'actor_ref': 'ops-2',
      'action': 'QUOTA_PAID',
      'entity_type': 'quota',
      'entity_id': 'q-1',
      'policy_version': 'v1',
      'reason_code': 'QUOTA_PAYMENT',
      'metadata': '{}',
      'created_at': '2030-02-02T09:00:00Z',
    },
  ];
  final evalTraces = <Map<String, dynamic>>[
    <String, dynamic>{
      'id': 'trace-approved',
      'policy_key': 'delivery.savings',
      'policy_version': 1,
      'reason_code': 'REASON_CODE_POLICY_APPROVED',
      'input_digest': 'AAEC',
      'input_summary': '{"quota_state":"ACTIVE"}',
      'result': '{"result":true}',
      'duration_us': '120',
      'snapshot_id': 'snap-1',
      'created_at': '2030-02-01T09:00:00Z',
    },
    <String, dynamic>{
      'id': 'trace-rejected',
      'policy_key': 'delivery.savings',
      'policy_version': 1,
      'reason_code': 'REASON_CODE_POLICY_REJECTED',
      'input_digest': 'AAEC',
      'input_summary': '{"quota_state":"DELIVERED"}',
      'result': '{"result":false}',
      'duration_us': '90',
      'snapshot_id': 'snap-1',
      'created_at': '2030-02-02T09:00:00Z',
    },
  ];
  var tranche = trancheJson();
  var hasTranche = false;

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
          capturedPosts.add(<String, dynamic>{'path': path, 'body': body});
        }
        if (path == '/v1/client-config') {
          return jsonResponse(<String, dynamic>{
            'api_version': 'v1',
            'auth_mode': 'disabled',
            'demo_mode': false,
          });
        }
        if (path == '/v1/ledger/accounts' && method == 'GET') {
          return jsonResponse(<String, dynamic>{
            'accounts': <Map<String, dynamic>>[],
          });
        }
        if (path == '/v1/campaigns' && method == 'GET') {
          return jsonResponse(<String, dynamic>{
            'campaigns': <Map<String, dynamic>>[],
          });
        }
        if (path == '/v1/audit-logs' && method == 'GET') {
          final query = request.url.queryParameters;
          final filtered = auditLogs.where((log) {
            if (query['actor_ref'] != null &&
                log['actor_ref'] != query['actor_ref']) {
              return false;
            }
            if (query['action'] != null && log['action'] != query['action']) {
              return false;
            }
            if (query['entity_type'] != null &&
                log['entity_type'] != query['entity_type']) {
              return false;
            }
            if (query['entity_id'] != null &&
                log['entity_id'] != query['entity_id']) {
              return false;
            }
            return true;
          }).toList();
          return jsonResponse(<String, dynamic>{
            'audit_logs': filtered.reversed.toList(),
          });
        }
        if (path == '/v1/policy-eval-traces' && method == 'GET') {
          final query = request.url.queryParameters;
          final filtered = evalTraces.where((trace) {
            if (query['policy_key'] != null &&
                trace['policy_key'] != query['policy_key']) {
              return false;
            }
            if (query['policy_version'] != null &&
                '${trace['policy_version']}' != query['policy_version']) {
              return false;
            }
            if (query['reason_code'] != null &&
                trace['reason_code'] != query['reason_code']) {
              return false;
            }
            return true;
          }).toList();
          return jsonResponse(<String, dynamic>{
            'traces': filtered.reversed.toList(),
          });
        }
        if (path == '/v1/pools' && method == 'GET') {
          return jsonResponse(<String, dynamic>{
            'pools': <Map<String, dynamic>>[pool],
          });
        }
        if (path == '/v1/quotas' && method == 'GET') {
          return jsonResponse(<String, dynamic>{
            'quotas': <Map<String, dynamic>>[quota],
          });
        }
        if (path == '/v1/allocations' && method == 'GET') {
          return jsonResponse(<String, dynamic>{'allocations': allocations});
        }
        if (path == '/v1/allocations' && method == 'POST') {
          final plan = body!['plan'] as Map<String, dynamic>;
          final allocation = <String, dynamic>{
            'id': 'alloc-${allocations.length + 1}',
            'quota_id': plan['quota_id'],
            'pool_id': 'p-1',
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
        if (path == '/v1/bridge-facilities' && method == 'GET') {
          return jsonResponse(<String, dynamic>{
            'facilities': <Map<String, dynamic>>[facility],
          });
        }
        if (path == '/v1/collaterals' && method == 'GET') {
          return jsonResponse(<String, dynamic>{'collaterals': collaterals});
        }
        if (path == '/v1/collaterals' && method == 'POST') {
          final item = <String, dynamic>{
            'id': 'c-${collaterals.length + 1}',
            'quota_id': body!['quota_id'],
            'participant_id': body['participant_id'],
            'collateral_type': body['collateral_type'],
            'description': body['description'] ?? '',
            'appraised_value': body['appraised_value'],
            'state': 'COLLATERAL_STATE_PLEDGED',
            'policy_version': body['policy_version'],
          };
          collaterals.add(item);
          return jsonResponse(<String, dynamic>{
            'collateral': item,
          }, status: 201);
        }
        if (path == '/v1/defaults' && method == 'GET') {
          return jsonResponse(<String, dynamic>{'defaults': defaults});
        }
        if (path == '/v1/defaults/d-1' && method == 'GET') {
          return jsonResponse(<String, dynamic>{
            'default_record': defaults.first,
          });
        }
        if (path == '/v1/quotas/q-1' && method == 'GET') {
          return jsonResponse(<String, dynamic>{'quota': quota});
        }
        if (path == '/v1/quotas/q-1/revisions' && method == 'POST') {
          final newTarget = mapMoney(body!['new_target_amount']);
          final newInstallment = mapMoney(body['new_installment_amount']);
          final updated = Map<String, dynamic>.from(quota);
          updated['target_amount'] = newTarget;
          updated['installment_amount'] = newInstallment;
          quota
            ..['target_amount'] = newTarget
            ..['installment_amount'] = newInstallment;
          return jsonResponse(<String, dynamic>{
            'revision': <String, dynamic>{
              'id': 'rev-1',
              'quota_id': 'q-1',
              'effective_period': body['effective_period'],
              'old_target_amount': moneyJson('1200000'),
              'new_target_amount': newTarget,
              'old_installment_amount': moneyJson('100000'),
              'new_installment_amount': newInstallment,
              'old_term_months': 12,
              'new_term_months': body['new_term_months'],
              'policy_version': body['policy_version'],
              'reason_code': 'REASON_CODE_REVISION',
              'created_at': '2030-02-06T09:30:00Z',
            },
            'quota': updated,
          }, status: 201);
        }
        if (path == '/v1/quotas/q-1/transfers' && method == 'POST') {
          final toId = body!['to_participant_id'] as String;
          final updated = Map<String, dynamic>.from(quota);
          updated['participant_id'] = toId;
          quota['participant_id'] = toId;
          return jsonResponse(<String, dynamic>{
            'transfer': <String, dynamic>{
              'id': 'tr-1',
              'quota_id': 'q-1',
              'from_participant_id': 'u-1',
              'to_participant_id': toId,
              'transfer_fee': body['transfer_fee'],
              'fee_payer': body['fee_payer'],
              'state': 'TRANSFER_STATE_COMPLETED',
              'policy_version': body['policy_version'],
              'reason_code': 'REASON_CODE_TRANSFER',
              'created_at': '2030-02-06T09:30:00Z',
              'completed_at': '2030-02-06T09:30:00Z',
            },
            'quota': updated,
          }, status: 201);
        }
        if (path == '/v1/pools/p-1/liquidity' && method == 'GET') {
          return jsonResponse(<String, dynamic>{
            'reserve': null,
            'bridge_tranches': hasTranche
                ? <Map<String, dynamic>>[tranche]
                : <Map<String, dynamic>>[],
          });
        }
        if (path == '/v1/bridge-tranches' && method == 'POST') {
          hasTranche = true;
          tranche = trancheJson();
          return jsonResponse(<String, dynamic>{
            'tranche': tranche,
          }, status: 201);
        }
        if (path == '/v1/bridge-tranches/t-1/draw' && method == 'POST') {
          tranche = trancheJson(
            state: 'BRIDGE_TRANCHE_STATE_DRAWN',
            outstanding: '1000000',
          );
          return jsonResponse(<String, dynamic>{'tranche': tranche});
        }
        if (path == '/v1/bridge-tranches/t-1/repayments' && method == 'POST') {
          tranche = trancheJson(
            state: 'BRIDGE_TRANCHE_STATE_REPAID',
            outstanding: '0',
          );
          return jsonResponse(<String, dynamic>{'tranche': tranche});
        }
        return jsonResponse(<String, dynamic>{
          'code': 'NOT_FOUND',
          'message': 'missing $method $path',
        }, status: 404);
      }),
    );
  };
}

Future<void> selectDropdownOption(
  WidgetTester tester,
  Finder field,
  String optionText,
) async {
  await tester.ensureVisible(field);
  await tester.pumpAndSettle();
  final dropdown = find.descendant(
    of: field,
    matching: find.byType(DropdownButtonFormField<String>),
  );
  await tester.tap(dropdown);
  await tester.pumpAndSettle();
  await tester.tap(find.text(optionText).last);
  await tester.pumpAndSettle();
}

void main() {
  testWidgets(
    'Operator forms create allocations, revise, transfer, manage bridge, and collateral from live lists',
    (tester) async {
      await tester.binding.setSurfaceSize(const Size(1400, 3600));
      addTearDown(() => tester.binding.setSurfaceSize(null));
      final capturedPosts = <Map<String, dynamic>>[];
      final controller = AppController(
        initialBaseUrl: 'http://localhost:8080',
        clientFactory: operatorApiFactory(capturedPosts: capturedPosts),
      );
      await controller.connect(previewRole: Role.operator);
      await tester.pumpWidget(TrancheApp(controller: controller));
      await tester.pumpAndSettle();

      expect(find.text('Kayıtlı çalışma alanı'), findsOneWidget);
      expect(find.text('Havuz: 1'), findsOneWidget);
      expect(find.text('Teminat: 1'), findsOneWidget);
      expect(find.text('Temerrüt: 1'), findsOneWidget);

      await tester.tap(find.text('Operatör'));
      await tester.pumpAndSettle();
      expect(find.text('Operatör görünümü'), findsOneWidget);

      final quotaSelector = find.byWidgetPredicate(
        (widget) =>
            widget is SelectField<String> && widget.label == 'Kayıtlı kota',
      );
      await selectDropdownOption(
        tester,
        quotaSelector,
        'Q-101 · Katılımcı u-1 · Aktif',
      );
      expect(find.text('Kota revizyonu'), findsOneWidget);
      expect(find.text('Kota devri'), findsOneWidget);

      // Revision from the live quota selection.
      final targetField = find.byWidgetPredicate(
        (widget) =>
            widget is TextField &&
            widget.decoration?.labelText == 'Yeni hedef tutar',
      );
      await tester.ensureVisible(targetField);
      await tester.enterText(targetField, '13000.00');
      await tester.tap(find.text('Kotayı revize et'));
      await tester.pumpAndSettle();
      final revisionPost = capturedPosts.firstWhere(
        (entry) => entry['path'] == '/v1/quotas/q-1/revisions',
      );
      final revisionBody = revisionPost['body'] as Map<String, dynamic>;
      expect(revisionBody['new_target_amount'], moneyJson('1300000'));
      expect(find.text('Revizyon kaydı'), findsOneWidget);

      // Transfer to a generated participant id.
      await tester.ensureVisible(find.text('Kotayı devret'));
      await tester.tap(find.text('Kotayı devret'));
      await tester.pumpAndSettle();
      final transferPost = capturedPosts.firstWhere(
        (entry) => entry['path'] == '/v1/quotas/q-1/transfers',
      );
      final transferBody = transferPost['body'] as Map<String, dynamic>;
      final transferredParticipantId =
          transferBody['to_participant_id'] as String;
      expect(transferredParticipantId, isNot('u-1'));
      expect(transferBody['fee_payer'], 'TRANSFER_FEE_PAYER_NONE');
      expect(transferBody['transfer_fee'], moneyJson('0'));
      expect(find.text('Devir kaydı'), findsOneWidget);

      // Allocation creation uses the selected quota and refreshes the list.
      await tester.ensureVisible(find.text('Teslimat planı oluştur'));
      await tester.tap(find.text('Teslimat planı oluştur'));
      await tester.pumpAndSettle();
      final allocationPost = capturedPosts.firstWhere(
        (entry) => entry['path'] == '/v1/allocations',
      );
      final allocationBody = allocationPost['body'] as Map<String, dynamic>;
      final plan = allocationBody['plan'] as Map<String, dynamic>;
      expect(plan['quota_id'], 'q-1');
      expect(plan['period'], 2);
      expect(plan['amount'], moneyJson('1200000'));
      expect(find.text('Kayıtlı planlar (1)'), findsOneWidget);

      // Liquidity: open, draw, and repay a bridge tranche.
      await tester.ensureVisible(find.text('Likidite & Kapanış'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Likidite & Kapanış'));
      await tester.pumpAndSettle();
      expect(find.text('Kayıtlı tesisler (1)'), findsOneWidget);
      await tester.ensureVisible(
        find.widgetWithText(FilledButton, 'Köprü kullanımı aç'),
      );
      await tester.tap(find.widgetWithText(FilledButton, 'Köprü kullanımı aç'));
      await tester.pumpAndSettle();
      final openPost = capturedPosts.firstWhere(
        (entry) => entry['path'] == '/v1/bridge-tranches',
      );
      final openBody = openPost['body'] as Map<String, dynamic>;
      expect(openBody['facility_id'], 'f-1');
      expect(openBody['pool_id'], 'p-1');
      expect(openBody['principal_amount'], moneyJson('1000000'));

      expect(find.text('Kullan'), findsOneWidget);
      await tester.ensureVisible(find.text('Kullan'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Kullan'));
      await tester.pumpAndSettle();
      expect(
        capturedPosts.any(
          (entry) => entry['path'] == '/v1/bridge-tranches/t-1/draw',
        ),
        isTrue,
      );
      expect(find.text('Geri öde'), findsOneWidget);
      await tester.ensureVisible(find.text('Geri öde'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Geri öde'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Geri ödemeyi kaydet'));
      await tester.pumpAndSettle();
      final repayPost = capturedPosts.firstWhere(
        (entry) => entry['path'] == '/v1/bridge-tranches/t-1/repayments',
      );
      expect(
        (repayPost['body'] as Map<String, dynamic>)['amount'],
        moneyJson('1000000'),
      );
      expect(find.text('Geri ödendi'), findsWidgets);

      // Collateral: live lists, create collateral, and open a default.
      await tester.ensureVisible(find.text('Teminat & Temerrüt'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Teminat & Temerrüt'));
      await tester.pumpAndSettle();
      expect(find.text('Kayıtlı teminatlar (1)'), findsOneWidget);
      expect(find.text('Kayıtlı temerrütler (1)'), findsOneWidget);
      final collateralQuotaField = find
          .byWidgetPredicate(
            (widget) => widget is SelectField<String> && widget.label == 'Kota',
          )
          .first;
      await selectDropdownOption(
        tester,
        collateralQuotaField,
        'Q-101 · Yeni Katılımcı · Aktif',
      );
      await tester.ensureVisible(find.text('Teminat oluştur'));
      await tester.tap(find.text('Teminat oluştur'));
      await tester.pumpAndSettle();
      final collateralPost = capturedPosts.firstWhere(
        (entry) => entry['path'] == '/v1/collaterals',
      );
      final collateralBody = collateralPost['body'] as Map<String, dynamic>;
      expect(collateralBody['quota_id'], 'q-1');
      expect(collateralBody['participant_id'], transferredParticipantId);
      expect(find.text('Kayıtlı teminatlar (2)'), findsOneWidget);

      final defaultSelector = find.byWidgetPredicate(
        (widget) =>
            widget is SelectField<String> &&
            widget.label.startsWith('Kayıtlı temerrütler'),
      );
      await selectDropdownOption(
        tester,
        defaultSelector,
        'Açık · Q-101 · Yeni Katılımcı · 1.000,00 TRY',
      );
      expect(find.text('Temerrüt kaydı'), findsOneWidget);
      expect(find.text('İşlem geçmişi (0)'), findsOneWidget);

      // Audit tab: audit log and policy eval trace lists with filters.
      await tester.ensureVisible(find.text('Kayıt & Denetim'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Kayıt & Denetim'));
      await tester.pumpAndSettle();
      expect(find.text('Denetim günlüğü'), findsOneWidget);
      expect(find.text('Politika değerlendirme izleri'), findsOneWidget);
      expect(find.text('Kayıtlar (2)'), findsOneWidget);
      expect(find.text('İzler (2)'), findsOneWidget);
      expect(find.text('POOL_ACTIVATED'), findsOneWidget);
      expect(find.text('delivery.savings@1'), findsNWidgets(2));

      final actionField = find.byWidgetPredicate(
        (widget) =>
            widget is TextField && widget.decoration?.labelText == 'Eylem',
      );
      await tester.enterText(actionField, 'QUOTA_PAID');
      await tester.tap(find.widgetWithText(FilledButton, 'Filtrele').first);
      await tester.pumpAndSettle();
      expect(find.text('Kayıtlar (1)'), findsOneWidget);
      expect(find.text('QUOTA_PAID'), findsWidgets);
      expect(find.text('POOL_ACTIVATED'), findsNothing);

      final traceReasonSelector = find.byWidgetPredicate(
        (widget) => widget is SelectField<String> && widget.label == 'Karar',
      );
      await tester.ensureVisible(traceReasonSelector);
      await tester.pumpAndSettle();
      await selectDropdownOption(
        tester,
        traceReasonSelector,
        'Reddedildi (POLICY_REJECTED)',
      );
      await tester.tap(find.widgetWithText(FilledButton, 'Filtrele').last);
      await tester.pumpAndSettle();
      expect(find.text('İzler (1)'), findsOneWidget);
      expect(find.textContaining('"result": false'), findsOneWidget);
    },
  );
}
