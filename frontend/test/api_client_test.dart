import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:tranche_frontend/core/api_client.dart';
import 'package:tranche_frontend/core/api_exception.dart';
import 'package:tranche_frontend/core/money.dart';

http.Response jsonResponse(Object body, {int status = 200}) {
  return http.Response(
    jsonEncode(body),
    status,
    headers: <String, String>{'content-type': 'application/json'},
  );
}

void main() {
  test('normalizeBaseUrl validates and strips trailing slashes', () {
    expect(
      ApiClient.normalizeBaseUrl(' http://localhost:8080/// '),
      'http://localhost:8080',
    );
    expect(
      ApiClient.normalizeBaseUrl('https://api.example.com/base'),
      'https://api.example.com/base',
    );
    for (final value in <String>[
      '',
      'localhost:8080',
      'ftp://example.com',
      '://bad',
    ]) {
      expect(
        () => ApiClient.normalizeBaseUrl(value),
        throwsFormatException,
        reason: value,
      );
    }
  });

  test(
    'fetches client config and quota using protojson int64 strings',
    () async {
      final client = ApiClient(
        baseUrl: 'http://localhost:8080',
        httpClient: MockClient((request) async {
          if (request.url.path == '/v1/client-config') {
            return jsonResponse(<String, dynamic>{
              'api_version': 'v1',
              'auth_mode': 'disabled',
              'demo_mode': true,
            });
          }
          if (request.url.path == '/v1/quotas/q-1') {
            return jsonResponse(<String, dynamic>{
              'quota': <String, dynamic>{
                'id': 'q-1',
                'pool_id': 'p-1',
                'quota_no': 'Q-101',
                'participant_id': 'u-1',
                'state': 'QUOTA_STATE_ACTIVE',
                'target_amount': <String, dynamic>{
                  'currency': 'TRY',
                  'amount': '1200000',
                  'scale': 2,
                },
                'paid_amount': <String, dynamic>{
                  'currency': 'TRY',
                  'amount': '0',
                  'scale': 2,
                },
                'installment_amount': <String, dynamic>{
                  'currency': 'TRY',
                  'amount': '100000',
                  'scale': 2,
                },
                'installment_count': 12,
                'target_period': 3,
                'delivery_strategy': 'DELIVERY_STRATEGY_SEQUENTIAL',
                'policy_version': 'v1',
              },
            });
          }
          return jsonResponse(<String, dynamic>{
            'code': 'NOT_FOUND',
            'message': 'missing',
          }, status: 404);
        }),
      );
      final config = await client.fetchClientConfig();
      expect(config.apiVersion, 'v1');
      expect(config.authMode, 'disabled');
      expect(config.demoMode, isTrue);
      final quota = await client.getQuota('q-1');
      expect(quota.quotaNo, 'Q-101');
      expect(quota.targetAmount.amount, 1200000);
      expect(quota.installmentAmount.amount, 100000);
      expect(quota.targetAmount.currency, 'TRY');
      expect(quota.state, 'QUOTA_STATE_ACTIVE');
    },
  );

  test(
    'mutations send bearer token, idempotency key, and snake_case money',
    () async {
      late http.Request captured;
      final client = ApiClient(
        baseUrl: 'http://localhost:8080/',
        token: 'secret-token',
        httpClient: MockClient((request) async {
          captured = request;
          return jsonResponse(<String, dynamic>{
            'pool': <String, dynamic>{
              'id': 'p-1',
              'code': 'DEMO-1',
              'name': 'Demo pool',
              'currency': <String, dynamic>{'currency': 'TRY', 'scale': 2},
              'delivery_strategy': 'DELIVERY_STRATEGY_LOTTERY',
              'status': 'POOL_STATUS_DRAFT',
              'policy_version': 'v1',
            },
          }, status: 201);
        }),
      );
      final pool = await client.createPool(
        code: 'DEMO-1',
        name: 'Demo pool',
        currency: 'TRY',
        scale: 2,
        deliveryStrategy: 'DELIVERY_STRATEGY_LOTTERY',
        policyVersion: 'v1',
        startsOn: '2030-01-31',
      );
      expect(pool.id, 'p-1');
      expect(captured.method, 'POST');
      expect(captured.url.toString(), 'http://localhost:8080/v1/pools');
      expect(captured.headers['Authorization'], 'Bearer secret-token');
      expect(captured.headers['Content-Type'], startsWith('application/json'));
      expect(captured.headers['X-Request-Id'], isNotEmpty);
      final body = jsonDecode(captured.body) as Map<String, dynamic>;
      expect(body['idempotency_key'], isA<String>());
      expect(body['idempotency_key'], isNotEmpty);
      expect(body['currency'], <String, dynamic>{
        'currency': 'TRY',
        'scale': 2,
      });
      expect(body['delivery_strategy'], 'DELIVERY_STRATEGY_LOTTERY');
      expect(body['starts_on'], '2030-01-31');
      expect(body.containsKey('ends_on'), isFalse);
    },
  );

  test('idempotency keys are unique per operation', () {
    final client = ApiClient(baseUrl: 'http://localhost:8080');
    final first = client.idempotencyKey('create-pool');
    final second = client.idempotencyKey('create-pool');
    expect(first, isNot(second));
    expect(first, startsWith('web-create-pool-'));
  });

  test('maps gateway error bodies to ApiException details', () async {
    final client = ApiClient(
      baseUrl: 'http://localhost:8080',
      httpClient: MockClient((request) async {
        return jsonResponse(<String, dynamic>{
          'code': 'IDEMPOTENCY_CONFLICT',
          'message': 'idempotency key reused with a different request',
          'reason_code': 'REASON_CODE_IDEMPOTENCY_CONFLICT',
          'field_violations': <Map<String, dynamic>>[
            <String, dynamic>{'field': 'code', 'description': 'already used'},
          ],
          'request_id': 'req-9',
          'idempotency_key': 'idem-9',
        }, status: 409);
      }),
    );
    try {
      await client.getPool('p-1');
      fail('expected ApiException');
    } on ApiException catch (error) {
      expect(error.statusCode, 409);
      expect(error.code, 'IDEMPOTENCY_CONFLICT');
      expect(error.reasonCode, 'REASON_CODE_IDEMPOTENCY_CONFLICT');
      expect(
        error.title,
        'IDEMPOTENCY_CONFLICT · REASON_CODE_IDEMPOTENCY_CONFLICT',
      );
      expect(error.requestId, 'req-9');
      expect(error.idempotencyKey, 'idem-9');
      expect(error.fieldViolations.single.field, 'code');
      expect(error.fieldViolations.single.description, 'already used');
    }
  });

  test('network failures become NETWORK_ERROR exceptions', () async {
    final client = ApiClient(
      baseUrl: 'http://localhost:8080',
      httpClient: MockClient(
        (_) async => throw http.ClientException('offline'),
      ),
    );
    await expectLater(
      client.fetchClientConfig(),
      throwsA(
        isA<ApiException>().having(
          (error) => error.code,
          'code',
          'NETWORK_ERROR',
        ),
      ),
    );
  });

  test('encodes protobuf duration as a JSON string', () async {
    late Map<String, dynamic> body;
    final client = ApiClient(
      baseUrl: 'http://localhost:8080',
      httpClient: MockClient((request) async {
        body = jsonDecode(request.body) as Map<String, dynamic>;
        return jsonResponse(<String, dynamic>{
          'clock': <String, dynamic>{
            'now_at': '2030-01-01T01:00:00Z',
            'tick': '2',
            'updated_at': '2030-01-01T01:00:00Z',
          },
        });
      }),
    );
    final clock = await client.advanceVirtualClock(const Duration(minutes: 90));
    expect(body['advance_by'], '5400s');
    expect(body['idempotency_key'], isNotEmpty);
    expect(clock.tick, 2);
    expect(clock.nowAt?.isUtc, isTrue);
  });

  test(
    'parses lists, timestamps, base64 seed requests, and close-period reports',
    () async {
      late Map<String, dynamic> drawBody;
      final client = ApiClient(
        baseUrl: 'http://localhost:8080',
        httpClient: MockClient((request) async {
          if (request.url.path.endsWith('/schedules')) {
            return jsonResponse(<String, dynamic>{
              'schedules': <Map<String, dynamic>>[
                <String, dynamic>{
                  'id': 's-1',
                  'quota_id': 'q-1',
                  'period_no': 1,
                  'due_on': '2030-01-31',
                  'amount': <String, dynamic>{
                    'currency': 'TRY',
                    'amount': '100000',
                    'scale': 2,
                  },
                  'status': 'PLANNED',
                },
              ],
            });
          }
          if (request.url.path.endsWith('/draws')) {
            drawBody = jsonDecode(request.body) as Map<String, dynamic>;
            return jsonResponse(<String, dynamic>{
              'draw': <String, dynamic>{
                'id': 'd-1',
                'pool_id': 'p-1',
                'period': 1,
                'draw_no': 1,
                'algorithm': 'sha256-fisher-yates-v1',
                'policy_version': 'v1',
                'reason_code': 'REASON_CODE_LOTTERY_DRAW',
                'drawn_at': '2030-01-01T00:00:00Z',
                'entries': <Map<String, dynamic>>[
                  <String, dynamic>{
                    'id': 'e-1',
                    'quota_id': 'q-1',
                    'position': 1,
                    'selected': true,
                    'selected_rank': 1,
                  },
                ],
              },
            });
          }
          if (request.url.path.endsWith('/period-closes')) {
            return jsonResponse(<String, dynamic>{
              'pool_id': 'p-1',
              'period': 2,
              'currency': <String, dynamic>{'currency': 'TRY', 'scale': 2},
              'policy_version': 'close-v1',
              'reserve_used': '100',
              'bridge_drawn': '200',
              'payouts': '300',
              'closing_cash': '50',
              'funded_allocation_ids': <String>['a-1'],
              'slipped_allocation_ids': <String>[],
              'conservation': <String, dynamic>{
                'pool_id': 'p-1',
                'period': 2,
                'currency': <String, dynamic>{'currency': 'TRY', 'scale': 2},
                'opening_cash': '100',
                'cash_in': '450',
                'reserve_used': '100',
                'bridge_drawn': '200',
                'exits_paid': '0',
                'payouts': '600',
                'bridge_repaid': '100',
                'bridge_fees_paid': '50',
                'reserve_refilled': '0',
                'closing_cash': '100',
                'difference': '0',
                'balanced': true,
              },
            });
          }
          return jsonResponse(<String, dynamic>{}, status: 404);
        }),
      );
      final schedules = await client.listSchedules('q-1');
      expect(schedules.single.periodNo, 1);
      expect(schedules.single.amount.amount, 100000);

      final draw = await client.runDraw(
        poolId: 'p-1',
        period: 1,
        drawNo: 1,
        seed: 'seed-text',
        policyVersion: 'v1',
      );
      expect(drawBody['seed'], base64Encode(utf8.encode('seed-text')));
      expect(draw.entries.single.selected, isTrue);
      expect(draw.reasonCode, 'REASON_CODE_LOTTERY_DRAW');

      final close = await client.closePeriod(
        poolId: 'p-1',
        period: 2,
        currency: 'TRY',
        scale: 2,
        policyVersion: 'close-v1',
        openingCash: 100,
        cashIn: 450,
        exitsPaid: 0,
        slipDeltaPeriods: 1,
        maxSlipCount: 1,
        maxBridgeFeeBps: 1000,
      );
      expect(close.fundedAllocationIds, <String>['a-1']);
      expect(close.conservation?.balanced, isTrue);
      expect(close.conservation?.payouts, 600);
      expect(close.reserveUsed, 100);
      expect(close.bridgeDrawn, 200);
    },
  );

  test('money object serializes amount as a decimal string', () {
    const money = Money(currency: 'TRY', amount: 12345, scale: 2);
    expect(money.toJson(), <String, dynamic>{
      'currency': 'TRY',
      'amount': '12345',
      'scale': 2,
    });
  });
}
