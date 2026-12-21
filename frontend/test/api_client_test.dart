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

  test('calls list endpoints with filters and parses list shapes', () async {
    final requested = <Uri>[];
    final client = ApiClient(
      baseUrl: 'http://localhost:8080',
      httpClient: MockClient((request) async {
        requested.add(request.url);
        switch (request.url.path) {
          case '/v1/pools':
            return jsonResponse(<String, dynamic>{
              'pools': <Map<String, dynamic>>[
                <String, dynamic>{
                  'id': 'p-1',
                  'code': 'DEMO-1',
                  'name': 'Demo pool',
                  'currency': <String, dynamic>{'currency': 'TRY', 'scale': 2},
                  'delivery_strategy': 'DELIVERY_STRATEGY_LOTTERY',
                  'status': 'POOL_STATUS_ACTIVE',
                  'policy_version': 'v1',
                },
              ],
            });
          case '/v1/quotas':
            return jsonResponse(<String, dynamic>{
              'quotas': <Map<String, dynamic>>[_quotaJson()],
            });
          case '/v1/allocations':
            return jsonResponse(<String, dynamic>{
              'allocations': <Map<String, dynamic>>[
                <String, dynamic>{
                  'id': 'a-1',
                  'quota_id': 'q-1',
                  'pool_id': 'p-1',
                  'plan': <String, dynamic>{
                    'quota_id': 'q-1',
                    'period': 2,
                    'amount': <String, dynamic>{
                      'currency': 'TRY',
                      'amount': '1200000',
                      'scale': 2,
                    },
                    'funding_mix': <String, dynamic>{},
                    'policy_version': 'v1',
                    'reason_code': 'REASON_CODE_LOTTERY_DRAW',
                  },
                  'state': 'ALLOCATION_STATE_DRAFT',
                  'reason_code': 'REASON_CODE_LOTTERY_DRAW',
                },
              ],
            });
          case '/v1/bridge-facilities':
            return jsonResponse(<String, dynamic>{
              'facilities': <Map<String, dynamic>>[
                <String, dynamic>{
                  'id': 'f-1',
                  'code': 'BR-1',
                  'provider_name': 'Bridge Bank',
                  'cap_amount': <String, dynamic>{
                    'currency': 'TRY',
                    'amount': '5000000',
                    'scale': 2,
                  },
                  'fee_bps': 150,
                  'status': 'BRIDGE_FACILITY_STATUS_ACTIVE',
                  'policy_version': 'v1',
                },
              ],
            });
          case '/v1/collaterals':
            return jsonResponse(<String, dynamic>{
              'collaterals': <Map<String, dynamic>>[
                <String, dynamic>{
                  'id': 'c-1',
                  'quota_id': 'q-1',
                  'participant_id': 'u-1',
                  'collateral_type': 'PROPERTY',
                  'appraised_value': <String, dynamic>{
                    'currency': 'TRY',
                    'amount': '500000',
                    'scale': 2,
                  },
                  'state': 'COLLATERAL_STATE_PLEDGED',
                  'policy_version': 'v1',
                },
              ],
            });
          case '/v1/defaults':
            return jsonResponse(<String, dynamic>{
              'defaults': <Map<String, dynamic>>[
                <String, dynamic>{
                  'id': 'd-1',
                  'quota_id': 'q-1',
                  'state': 'DEFAULT_STATE_OPEN',
                  'missed_amount': <String, dynamic>{
                    'currency': 'TRY',
                    'amount': '100000',
                    'scale': 2,
                  },
                  'policy_version': 'v1',
                  'reason_code': 'REASON_CODE_COLLATERAL_DEFAULT',
                },
              ],
            });
          default:
            return jsonResponse(<String, dynamic>{
              'code': 'NOT_FOUND',
              'message': 'missing',
            }, status: 404);
        }
      }),
    );
    final pools = await client.listPools(status: 'POOL_STATUS_ACTIVE');
    final quotas = await client.listQuotas(
      poolId: 'p-1',
      participantId: 'u-1',
      state: 'QUOTA_STATE_ACTIVE',
    );
    final allocations = await client.listAllocations(
      poolId: 'p-1',
      quotaId: 'q-1',
    );
    final facilities = await client.listBridgeFacilities();
    final collaterals = await client.listCollaterals(quotaId: 'q-1');
    final defaults = await client.listDefaults(quotaId: 'q-1');

    expect(pools.single.code, 'DEMO-1');
    expect(quotas.single.state, 'QUOTA_STATE_ACTIVE');
    expect(allocations.single.period, 2);
    expect(allocations.single.amount.amount, 1200000);
    expect(facilities.single.feeBps, 150);
    expect(collaterals.single.appraisedValue.amount, 500000);
    expect(defaults.single.missedAmount.amount, 100000);
    expect(requested[0].queryParameters, <String, String>{
      'status': 'POOL_STATUS_ACTIVE',
    });
    expect(requested[1].queryParameters, <String, String>{
      'pool_id': 'p-1',
      'participant_id': 'u-1',
      'state': 'QUOTA_STATE_ACTIVE',
    });
    expect(requested[2].queryParameters, <String, String>{
      'pool_id': 'p-1',
      'quota_id': 'q-1',
    });
    expect(requested[3].queryParameters, isEmpty);
    expect(requested[4].queryParameters, <String, String>{'quota_id': 'q-1'});
    expect(requested[5].queryParameters, <String, String>{'quota_id': 'q-1'});
  });

  test('sends payment, revision, transfer, and bridge mutation contracts', () async {
    final bodies = <String, Map<String, dynamic>>{};
    final client = ApiClient(
      baseUrl: 'http://localhost:8080',
      httpClient: MockClient((request) async {
        final key = '${request.method} ${request.url.path}';
        if (request.method == 'POST') {
          bodies[key] = jsonDecode(request.body) as Map<String, dynamic>;
        }
        if (request.url.path == '/v1/quotas/q-1/payments') {
          return jsonResponse(<String, dynamic>{
            'payment': <String, dynamic>{
              'id': 'pay-1',
              'quota_id': 'q-1',
              'schedule_id': 's-1',
              'period_no': 1,
              'amount': <String, dynamic>{
                'currency': 'TRY',
                'amount': '100000',
                'scale': 2,
              },
              'paid_at': '2030-02-05T09:30:00Z',
              'policy_version': 'v1',
              'reason_code': 'REASON_CODE_QUOTA_PAYMENT',
              'reference': 'BANK-1',
              'ledger_transaction_id': 'tx-1',
            },
            'quota': _quotaJson(paid: '100000'),
            'schedule': _scheduleJson(status: 'PAID'),
          });
        }
        if (request.url.path == '/v1/quotas/q-1/revisions') {
          return jsonResponse(<String, dynamic>{
            'revision': <String, dynamic>{
              'id': 'rev-1',
              'quota_id': 'q-1',
              'effective_period': 1,
              'old_target_amount': <String, dynamic>{
                'currency': 'TRY',
                'amount': '1200000',
                'scale': 2,
              },
              'new_target_amount': <String, dynamic>{
                'currency': 'TRY',
                'amount': '1500000',
                'scale': 2,
              },
              'old_installment_amount': <String, dynamic>{
                'currency': 'TRY',
                'amount': '100000',
                'scale': 2,
              },
              'new_installment_amount': <String, dynamic>{
                'currency': 'TRY',
                'amount': '125000',
                'scale': 2,
              },
              'old_term_months': 12,
              'new_term_months': 12,
              'policy_version': 'v1',
              'reason_code': 'REASON_CODE_REVISION',
            },
            'quota': _quotaJson(),
          });
        }
        if (request.url.path == '/v1/quotas/q-1/transfers') {
          return jsonResponse(<String, dynamic>{
            'transfer': <String, dynamic>{
              'id': 'tr-1',
              'quota_id': 'q-1',
              'from_participant_id': 'u-1',
              'to_participant_id': 'u-2',
              'transfer_fee': <String, dynamic>{
                'currency': 'TRY',
                'amount': '0',
                'scale': 2,
              },
              'fee_payer': 'TRANSFER_FEE_PAYER_NONE',
              'state': 'TRANSFER_STATE_COMPLETED',
              'policy_version': 'v1',
              'reason_code': 'REASON_CODE_TRANSFER',
              'completed_at': '2030-02-06T09:30:00Z',
            },
            'quota': _quotaJson(),
          });
        }
        if (request.url.path == '/v1/bridge-tranches') {
          return jsonResponse(<String, dynamic>{'tranche': _trancheJson()});
        }
        if (request.url.path == '/v1/bridge-tranches/t-1/draw') {
          return jsonResponse(<String, dynamic>{
            'tranche': _trancheJson(state: 'BRIDGE_TRANCHE_STATE_DRAWN'),
          });
        }
        if (request.url.path == '/v1/bridge-tranches/t-1/repayments') {
          return jsonResponse(<String, dynamic>{
            'tranche': _trancheJson(state: 'BRIDGE_TRANCHE_STATE_REPAID'),
          });
        }
        if (request.url.path == '/v1/exits/exit-1/installments/1/settle') {
          return jsonResponse(<String, dynamic>{
            'exit': <String, dynamic>{
              'id': 'exit-1',
              'quota_id': 'q-1',
              'settlement_mode': 'SETTLEMENT_MODE_INSTALLMENTS',
              'installment_trigger': 'INSTALLMENT_TRIGGER_FIXED_DATE',
              'max_months': 1,
              'principal_base': <String, dynamic>{
                'currency': 'TRY',
                'amount': '100000',
                'scale': 2,
              },
              'withheld_amount': <String, dynamic>{
                'currency': 'TRY',
                'amount': '0',
                'scale': 2,
              },
              'settlement_amount': <String, dynamic>{
                'currency': 'TRY',
                'amount': '100000',
                'scale': 2,
              },
              'paid_amount': <String, dynamic>{
                'currency': 'TRY',
                'amount': '100000',
                'scale': 2,
              },
              'state': 'EXIT_STATE_SETTLED',
              'policy_version': 'v1',
              'reason_code': 'REASON_CODE_EARLY_EXIT',
              'installments': <Map<String, dynamic>>[
                <String, dynamic>{
                  'id': 'exit-inst-1',
                  'exit_id': 'exit-1',
                  'installment_no': 1,
                  'amount': <String, dynamic>{
                    'currency': 'TRY',
                    'amount': '100000',
                    'scale': 2,
                  },
                  'due_on': '2030-03-01',
                  'status': 'INSTALLMENT_STATUS_PAID',
                  'paid_at': '2030-03-05T09:30:00Z',
                },
              ],
            },
          });
        }
        return jsonResponse(<String, dynamic>{}, status: 404);
      }),
    );
    const money = Money(currency: 'TRY', amount: 100000, scale: 2);
    final payment = await client.recordQuotaPayment(
      quotaId: 'q-1',
      periodNo: 1,
      reference: 'BANK-1',
      policyVersion: 'v1',
    );
    expect(payment.payment.id, 'pay-1');
    expect(payment.payment.ledgerTransactionId, 'tx-1');
    expect(payment.payment.reasonCode, 'REASON_CODE_QUOTA_PAYMENT');
    expect(payment.quota.paidAmount.amount, 100000);
    expect(payment.schedule.status, 'PAID');
    final paymentBody = bodies['POST /v1/quotas/q-1/payments']!;
    expect(paymentBody['idempotency_key'], isNotEmpty);
    expect(paymentBody['period_no'], 1);
    expect(paymentBody['reference'], 'BANK-1');
    expect(paymentBody['policy_version'], 'v1');

    final revision = await client.reviseQuota(
      quotaId: 'q-1',
      effectivePeriod: 2,
      newTargetAmount: const Money(currency: 'TRY', amount: 1500000, scale: 2),
      newInstallmentAmount: money,
      newTermMonths: 12,
      policyVersion: 'v1',
    );
    expect(revision.revision.id, 'rev-1');
    expect(revision.revision.newTargetAmount.amount, 1500000);
    final revisionBody = bodies['POST /v1/quotas/q-1/revisions']!;
    expect(revisionBody['effective_period'], 2);
    expect(revisionBody['new_target_amount'], <String, dynamic>{
      'currency': 'TRY',
      'amount': '1500000',
      'scale': 2,
    });
    expect(revisionBody['new_term_months'], 12);
    expect(revisionBody['idempotency_key'], isNotEmpty);

    final transfer = await client.transferQuota(
      quotaId: 'q-1',
      toParticipantId: 'u-2',
      transferFee: const Money(currency: 'TRY', amount: 0, scale: 2),
      feePayer: 'TRANSFER_FEE_PAYER_NONE',
      policyVersion: 'v1',
    );
    expect(transfer.transfer.state, 'TRANSFER_STATE_COMPLETED');
    final transferBody = bodies['POST /v1/quotas/q-1/transfers']!;
    expect(transferBody['to_participant_id'], 'u-2');
    expect(transferBody['fee_payer'], 'TRANSFER_FEE_PAYER_NONE');
    expect(transferBody['transfer_fee'], <String, dynamic>{
      'currency': 'TRY',
      'amount': '0',
      'scale': 2,
    });

    final opened = await client.openBridgeTranche(
      facilityId: 'f-1',
      poolId: 'p-1',
      principalAmount: const Money(currency: 'TRY', amount: 1000000, scale: 2),
      dueOn: '2030-06-30',
      policyVersion: 'v1',
    );
    expect(opened.state, 'BRIDGE_TRANCHE_STATE_AVAILABLE');
    final openBody = bodies['POST /v1/bridge-tranches']!;
    expect(openBody['facility_id'], 'f-1');
    expect(openBody['pool_id'], 'p-1');
    expect(openBody['due_on'], '2030-06-30');
    expect(openBody['principal_amount'], <String, dynamic>{
      'currency': 'TRY',
      'amount': '1000000',
      'scale': 2,
    });

    final drawn = await client.drawBridgeTranche('t-1');
    expect(drawn.state, 'BRIDGE_TRANCHE_STATE_DRAWN');
    expect(
      bodies['POST /v1/bridge-tranches/t-1/draw']!['idempotency_key'],
      isNotEmpty,
    );

    final repaid = await client.repayBridgeTranche(
      trancheId: 't-1',
      amount: money,
      policyVersion: 'v1',
    );
    expect(repaid.state, 'BRIDGE_TRANCHE_STATE_REPAID');
    final repayBody = bodies['POST /v1/bridge-tranches/t-1/repayments']!;
    expect(repayBody['amount'], <String, dynamic>{
      'currency': 'TRY',
      'amount': '100000',
      'scale': 2,
    });
    expect(repayBody['policy_version'], 'v1');
    expect(repayBody['idempotency_key'], isNotEmpty);

    final settledExit = await client.settleExitInstallment(
      exitId: 'exit-1',
      installmentNo: 1,
    );
    expect(settledExit.state, 'EXIT_STATE_SETTLED');
    expect(settledExit.installments.single.status, 'INSTALLMENT_STATUS_PAID');
    expect(settledExit.paidAmount.amount, 100000);
    expect(
      bodies['POST /v1/exits/exit-1/installments/1/settle']!['idempotency_key'],
      isNotEmpty,
    );
  });

  test('lists audit logs and policy eval traces with filters', () async {
    final requested = <Uri>[];
    final client = ApiClient(
      baseUrl: 'http://localhost:8080',
      httpClient: MockClient((request) async {
        requested.add(request.url);
        if (request.url.path == '/v1/audit-logs') {
          return jsonResponse(<String, dynamic>{
            'audit_logs': <Map<String, dynamic>>[
              <String, dynamic>{
                'id': '7',
                'actor_ref': 'ops-1',
                'action': 'POOL_ACTIVATED',
                'entity_type': 'pool',
                'entity_id': 'p-1',
                'policy_version': 'v1',
                'reason_code': 'TEST_REASON',
                'metadata': '{"step":1}',
                'created_at': '2030-01-31T10:00:00Z',
              },
            ],
          });
        }
        if (request.url.path == '/v1/policy-eval-traces') {
          return jsonResponse(<String, dynamic>{
            'traces': <Map<String, dynamic>>[
              <String, dynamic>{
                'id': 'trace-1',
                'policy_key': 'delivery.savings',
                'policy_version': 1,
                'reason_code': 'REASON_CODE_POLICY_APPROVED',
                'input_digest': 'AAEC',
                'input_summary': '{"quota_state":"ACTIVE"}',
                'result': '{"result":true}',
                'duration_us': '150',
                'snapshot_id': 'snap-1',
                'created_at': '2030-01-31T10:00:00Z',
              },
            ],
          });
        }
        return jsonResponse(<String, dynamic>{}, status: 404);
      }),
    );
    final logs = await client.listAuditLogs(
      actorRef: 'ops-1',
      action: 'POOL_ACTIVATED',
      entityType: 'pool',
      entityId: 'p-1',
    );
    expect(logs.single.id, 7);
    expect(logs.single.actorRef, 'ops-1');
    expect(logs.single.action, 'POOL_ACTIVATED');
    expect(logs.single.metadata, '{"step":1}');
    expect(logs.single.createdAt?.isUtc, isTrue);

    final traces = await client.listEvalTraces(
      policyKey: 'delivery.savings',
      policyVersion: 1,
      reasonCode: 'REASON_CODE_POLICY_APPROVED',
    );
    expect(traces.single.policyLabel, 'delivery.savings@1');
    expect(traces.single.reasonCode, 'REASON_CODE_POLICY_APPROVED');
    expect(traces.single.result, '{"result":true}');
    expect(traces.single.durationUs, 150);
    expect(traces.single.snapshotId, 'snap-1');

    final unfilteredTraces = await client.listEvalTraces();
    expect(unfilteredTraces.single.id, 'trace-1');
    expect(requested[0].queryParameters, <String, String>{
      'actor_ref': 'ops-1',
      'action': 'POOL_ACTIVATED',
      'entity_type': 'pool',
      'entity_id': 'p-1',
    });
    expect(requested[1].queryParameters, <String, String>{
      'policy_key': 'delivery.savings',
      'policy_version': '1',
      'reason_code': 'REASON_CODE_POLICY_APPROVED',
    });
    expect(requested[2].queryParameters, isEmpty);
  });

  test('campaign catalog contracts parse and send payloads', () async {
    final bodies = <String, Map<String, dynamic>>{};
    Map<String, dynamic> campaignJson(
      String status, {
      String name = 'Konut 24',
    }) {
      return <String, dynamic>{
        'id': 'c-1',
        'code': 'KONUT-24',
        'name': name,
        'description': 'Konut kampanyası',
        'product_type': 'KONUT',
        'status': status,
        'currency': <String, dynamic>{'currency': 'TRY', 'scale': 2},
        'term_months': 24,
        'installment_amount': <String, dynamic>{
          'currency': 'TRY',
          'amount': '100000',
          'scale': 2,
        },
        'target_amount': <String, dynamic>{
          'currency': 'TRY',
          'amount': '2400000',
          'scale': 2,
        },
        'target_period': 3,
        'delivery_strategy': 'DELIVERY_STRATEGY_LOTTERY',
        'split_count': 2,
        'early_exit_allowed': true,
        'transfer_allowed': true,
        'revision_allowed': false,
        'reserve_target': <String, dynamic>{
          'currency': 'TRY',
          'amount': '500000',
          'scale': 2,
        },
        'bridge_cap': <String, dynamic>{
          'currency': 'TRY',
          'amount': '5000000',
          'scale': 2,
        },
        'bridge_fee_bps': 150,
        'policy_version': 'v1',
      };
    }

    final client = ApiClient(
      baseUrl: 'http://localhost:8080',
      httpClient: MockClient((request) async {
        final path = request.url.path;
        if (request.method == 'POST') {
          bodies['${request.method} $path'] =
              jsonDecode(request.body) as Map<String, dynamic>;
        }
        if (path == '/v1/campaigns' && request.method == 'GET') {
          return jsonResponse(<String, dynamic>{
            'campaigns': <Map<String, dynamic>>[
              campaignJson('CAMPAIGN_STATUS_ACTIVE'),
            ],
          });
        }
        if (path == '/v1/campaigns' && request.method == 'POST') {
          return jsonResponse(<String, dynamic>{
            'campaign': campaignJson('CAMPAIGN_STATUS_DRAFT'),
          }, status: 201);
        }
        if (path == '/v1/campaigns/c-1' && request.method == 'GET') {
          return jsonResponse(<String, dynamic>{
            'campaign': campaignJson('CAMPAIGN_STATUS_DRAFT'),
          });
        }
        if (path == '/v1/campaigns/c-1/update') {
          return jsonResponse(<String, dynamic>{
            'campaign': campaignJson(
              'CAMPAIGN_STATUS_DRAFT',
              name: 'Konut 24 Güncel',
            ),
          });
        }
        if (path == '/v1/campaigns/c-1/activate') {
          return jsonResponse(<String, dynamic>{
            'campaign': campaignJson('CAMPAIGN_STATUS_ACTIVE'),
          });
        }
        if (path == '/v1/campaigns/c-1/archive') {
          return jsonResponse(<String, dynamic>{
            'campaign': campaignJson('CAMPAIGN_STATUS_ARCHIVED'),
          });
        }
        return jsonResponse(<String, dynamic>{}, status: 404);
      }),
    );
    const installment = Money(currency: 'TRY', amount: 100000, scale: 2);
    const target = Money(currency: 'TRY', amount: 2400000, scale: 2);
    const reserve = Money(currency: 'TRY', amount: 500000, scale: 2);
    const bridge = Money(currency: 'TRY', amount: 5000000, scale: 2);

    final listed = await client.listCampaigns(status: 'CAMPAIGN_STATUS_ACTIVE');
    expect(listed.single.code, 'KONUT-24');
    expect(listed.single.termMonths, 24);
    expect(listed.single.targetAmount.amount, 2400000);
    expect(listed.single.earlyExitAllowed, isTrue);
    expect(listed.single.revisionAllowed, isFalse);

    final created = await client.createCampaign(
      code: 'KONUT-24',
      name: 'Konut 24',
      description: 'Konut kampanyası',
      productType: 'KONUT',
      installmentAmount: installment,
      targetAmount: target,
      reserveTarget: reserve,
      bridgeCap: bridge,
      termMonths: 24,
      targetPeriod: 3,
      deliveryStrategy: 'DELIVERY_STRATEGY_LOTTERY',
      splitCount: 2,
      bridgeFeeBps: 150,
      policyVersion: 'v1',
    );
    expect(created.status, 'CAMPAIGN_STATUS_DRAFT');
    final createBody = bodies['POST /v1/campaigns']!;
    expect(createBody['idempotency_key'], isNotEmpty);
    expect(createBody['currency'], <String, dynamic>{
      'currency': 'TRY',
      'scale': 2,
    });
    expect(createBody['target_amount'], <String, dynamic>{
      'currency': 'TRY',
      'amount': '2400000',
      'scale': 2,
    });
    expect(createBody['early_exit_allowed'], isTrue);

    final fetched = await client.getCampaign('c-1');
    expect(fetched.id, 'c-1');
    final updated = await client.updateCampaign(
      campaignId: 'c-1',
      code: 'KONUT-24',
      name: 'Konut 24 Güncel',
      description: 'Konut kampanyası',
      productType: 'KONUT',
      installmentAmount: installment,
      targetAmount: target,
      reserveTarget: reserve,
      bridgeCap: bridge,
      termMonths: 24,
      targetPeriod: 3,
      deliveryStrategy: 'DELIVERY_STRATEGY_LOTTERY',
      splitCount: 2,
      bridgeFeeBps: 150,
      policyVersion: 'v1',
    );
    expect(updated.name, 'Konut 24 Güncel');
    expect(
      bodies['POST /v1/campaigns/c-1/update']!['idempotency_key'],
      isNotEmpty,
    );
    final active = await client.activateCampaign('c-1');
    expect(active.status, 'CAMPAIGN_STATUS_ACTIVE');
    final archived = await client.archiveCampaign('c-1');
    expect(archived.status, 'CAMPAIGN_STATUS_ARCHIVED');
  });

  test('participation fee contracts parse and send payloads', () async {
    final bodies = <String, Map<String, dynamic>>{};
    Map<String, dynamic> money(int amount) => <String, dynamic>{
      'currency': 'TRY',
      'amount': '$amount',
      'scale': 2,
    };
    final quotaJson = <String, dynamic>{
      'id': 'q-1',
      'pool_id': 'p-1',
      'quota_no': 'Q-101',
      'participant_id': '11111111-1111-1111-1111-111111111111',
      'state': 'QUOTA_STATE_ACTIVE',
      'target_amount': money(1200000),
      'paid_amount': money(100000),
      'installment_amount': money(100000),
      'installment_count': 12,
      'target_period': 3,
      'delivery_strategy': 'DELIVERY_STRATEGY_SEQUENTIAL',
      'policy_version': 'v1',
      'participation_fee_fixed': money(5000),
      'participation_fee_bps': 200,
      'participation_fee_total': money(29000),
      'fee_paid_amount': money(2417),
    };
    final client = ApiClient(
      baseUrl: 'http://localhost:8080',
      httpClient: MockClient((request) async {
        final path = request.url.path;
        if (request.method == 'POST') {
          bodies['${request.method} $path'] =
              jsonDecode(request.body) as Map<String, dynamic>;
        }
        if (path == '/v1/campaigns' && request.method == 'POST') {
          final body = jsonDecode(request.body) as Map<String, dynamic>;
          return jsonResponse(<String, dynamic>{
            'campaign': <String, dynamic>{
              'id': 'c-1',
              'code': body['code'],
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
              'participation_fee_fixed': money(5000),
              'participation_fee_bps': body['participation_fee_bps'],
              'participation_fee_total': money(29000),
              'policy_version': body['policy_version'],
            },
          }, status: 201);
        }
        if (path == '/v1/pools/p-1/quotas' && request.method == 'POST') {
          return jsonResponse(<String, dynamic>{
            'quota': quotaJson,
          }, status: 201);
        }
        if (path == '/v1/quotas/q-1/payments' && request.method == 'POST') {
          return jsonResponse(<String, dynamic>{
            'payment': <String, dynamic>{
              'id': 'pay-1',
              'quota_id': 'q-1',
              'schedule_id': 's-1',
              'period_no': 1,
              'amount': money(100000),
              'fee_amount': money(2417),
              'total_amount': money(102417),
              'paid_at': '2030-02-05T09:30:00Z',
              'policy_version': 'v1',
              'reason_code': 'REASON_CODE_QUOTA_PAYMENT',
              'reference': 'BANK-1',
              'ledger_transaction_id': 'tx-1',
            },
            'quota': quotaJson,
            'schedule': <String, dynamic>{
              'id': 's-1',
              'quota_id': 'q-1',
              'period_no': 1,
              'due_on': '2030-01-31',
              'amount': money(100000),
              'fee_amount': money(2417),
              'status': 'PAID',
            },
          });
        }
        if (path == '/v1/participation-fees/summary' &&
            request.method == 'GET') {
          return jsonResponse(<String, dynamic>{
            'items': <Map<String, dynamic>>[
              <String, dynamic>{
                'currency': 'TRY',
                'scale': 2,
                'expected_fee': money(29000),
                'collected_fee': money(2417),
                'outstanding_fee': money(26583),
                'collected_installments': money(100000),
                'total_collected': money(102417),
                'quota_count': 1,
              },
            ],
          });
        }
        return jsonResponse(<String, dynamic>{}, status: 404);
      }),
    );
    const target = Money(currency: 'TRY', amount: 1200000, scale: 2);
    const installment = Money(currency: 'TRY', amount: 100000, scale: 2);
    const fixed = Money(currency: 'TRY', amount: 5000, scale: 2);
    final campaign = await client.createCampaign(
      code: 'FEE-CAM',
      name: 'Fee campaign',
      productType: 'KONUT',
      installmentAmount: installment,
      targetAmount: target,
      reserveTarget: fixed,
      bridgeCap: target,
      termMonths: 12,
      targetPeriod: 3,
      deliveryStrategy: 'DELIVERY_STRATEGY_SEQUENTIAL',
      participationFeeFixed: fixed,
      participationFeeBps: 200,
    );
    expect(campaign.participationFeeTotal.amount, 29000);
    expect(campaign.participationFeeBps, 200);
    expect(campaign.totalMemberCost.amount, 1229000);
    final campaignBody = bodies['POST /v1/campaigns']!;
    expect(campaignBody['participation_fee_bps'], 200);
    expect(
      (campaignBody['participation_fee_fixed']
          as Map<String, dynamic>)['amount'],
      '5000',
    );

    final quota = await client.createQuota(
      poolId: 'p-1',
      quotaNo: 'Q-101',
      participantId: '11111111-1111-1111-1111-111111111111',
      targetAmount: target,
      installmentAmount: installment,
      installmentCount: 12,
      targetPeriod: 3,
      deliveryStrategy: 'DELIVERY_STRATEGY_SEQUENTIAL',
      policyVersion: 'v1',
      participationFeeFixed: fixed,
      participationFeeBps: 200,
    );
    expect(quota.participationFeeTotal.amount, 29000);
    expect(quota.feePaidAmount.amount, 2417);
    final quotaBody = bodies['POST /v1/pools/p-1/quotas']!;
    expect(quotaBody['participation_fee_bps'], 200);
    expect(
      (quotaBody['participation_fee_fixed'] as Map<String, dynamic>)['amount'],
      '5000',
    );

    final payment = await client.recordQuotaPayment(
      quotaId: 'q-1',
      periodNo: 1,
      reference: 'BANK-1',
    );
    expect(payment.payment.feeAmount.amount, 2417);
    expect(payment.payment.totalAmount.amount, 102417);
    expect(payment.schedule.feeAmount.amount, 2417);
    expect(payment.schedule.totalAmount.amount, 102417);
    expect(payment.quota.feePaidAmount.amount, 2417);

    final summary = await client.getParticipationFeeSummary(poolId: 'p-1');
    expect(summary.single.expectedFee.amount, 29000);
    expect(summary.single.collectedFee.amount, 2417);
    expect(summary.single.outstandingFee.amount, 26583);
    expect(summary.single.totalCollected.amount, 102417);
    expect(summary.single.quotaCount, 1);
  });

  test('money object serializes amount as a decimal string', () {
    const money = Money(currency: 'TRY', amount: 12345, scale: 2);
    expect(money.toJson(), <String, dynamic>{
      'currency': 'TRY',
      'amount': '12345',
      'scale': 2,
    });
  });
}

Map<String, dynamic> _quotaJson({
  String id = 'q-1',
  String state = 'QUOTA_STATE_ACTIVE',
  String paid = '0',
  String quotaNo = 'Q-101',
}) {
  return <String, dynamic>{
    'id': id,
    'pool_id': 'p-1',
    'quota_no': quotaNo,
    'participant_id': 'u-1',
    'state': state,
    'target_amount': <String, dynamic>{
      'currency': 'TRY',
      'amount': '1200000',
      'scale': 2,
    },
    'paid_amount': <String, dynamic>{
      'currency': 'TRY',
      'amount': paid,
      'scale': 2,
    },
    'installment_amount': <String, dynamic>{
      'currency': 'TRY',
      'amount': '100000',
      'scale': 2,
    },
    'installment_count': 12,
    'target_period': 3,
    'delivery_strategy': 'DELIVERY_STRATEGY_LOTTERY',
    'policy_version': 'v1',
  };
}

Map<String, dynamic> _scheduleJson({String status = 'PLANNED'}) {
  return <String, dynamic>{
    'id': 's-1',
    'quota_id': 'q-1',
    'period_no': 1,
    'due_on': '2030-01-31',
    'amount': <String, dynamic>{
      'currency': 'TRY',
      'amount': '100000',
      'scale': 2,
    },
    'status': status,
    'paid_at': '2030-02-05T09:30:00Z',
  };
}

Map<String, dynamic> _trancheJson({
  String state = 'BRIDGE_TRANCHE_STATE_AVAILABLE',
}) {
  return <String, dynamic>{
    'id': 't-1',
    'facility_id': 'f-1',
    'pool_id': 'p-1',
    'principal_amount': <String, dynamic>{
      'currency': 'TRY',
      'amount': '1000000',
      'scale': 2,
    },
    'outstanding_amount': <String, dynamic>{
      'currency': 'TRY',
      'amount': state == 'BRIDGE_TRANCHE_STATE_AVAILABLE' ? '0' : '1000000',
      'scale': 2,
    },
    'state': state,
    'due_on': '2030-06-30',
    'policy_version': 'v1',
    'reason_code': 'REASON_CODE_FUNDED_BY_HYBRID_BRIDGE',
  };
}
