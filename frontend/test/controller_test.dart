import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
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

String fakeJwt(Map<String, dynamic> payload) {
  String segment(Object value) =>
      base64Url.encode(utf8.encode(jsonEncode(value))).replaceAll('=', '');
  return '${segment(<String, dynamic>{'alg': 'HS256'})}.${segment(payload)}.sig';
}

ApiClientFactory mockApiFactory({
  required String authMode,
  bool demoMode = false,
  List<String>? requested,
  Map<String, dynamic>? clockPayload,
  int clockStatus = 200,
}) {
  return (baseUrl, token) {
    return ApiClient(
      baseUrl: baseUrl,
      token: token,
      httpClient: MockClient((request) async {
        requested?.add('${request.method} ${request.url.path}');
        if (request.url.path == '/v1/client-config') {
          return jsonResponse(<String, dynamic>{
            'api_version': 'v1',
            'auth_mode': authMode,
            'demo_mode': demoMode,
          });
        }
        if (request.url.path == '/v1/runtime/clock') {
          if (clockStatus != 200) {
            return jsonResponse(<String, dynamic>{
              'code': 'UNAUTHENTICATED',
              'message': 'bearer token is required',
            }, status: clockStatus);
          }
          return jsonResponse(<String, dynamic>{
            'clock':
                clockPayload ??
                <String, dynamic>{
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

void main() {
  test('connects with auth disabled and uses local preview role', () async {
    final requested = <String>[];
    final controller = AppController(
      initialBaseUrl: 'http://localhost:8080',
      clientFactory: mockApiFactory(authMode: 'disabled', requested: requested),
    );
    final ok = await controller.connect(previewRole: Role.operator);
    expect(ok, isTrue);
    expect(controller.connected, isTrue);
    expect(controller.authDisabled, isTrue);
    expect(controller.demoMode, isFalse);
    expect(controller.effectiveRole, Role.operator);
    expect(controller.allows(Role.member), isTrue);
    expect(controller.allows(Role.operator), isTrue);
    expect(controller.allows(Role.admin), isFalse);
    expect(requested, <String>['GET /v1/client-config']);

    controller.setPreviewRole(Role.member);
    expect(controller.effectiveRole, Role.member);
    expect(controller.allows(Role.operator), isFalse);
  });

  test(
    'connects with JWT auth, verifies token, and gates by token roles',
    () async {
      final requested = <String>[];
      final token = fakeJwt(<String, dynamic>{
        'sub': 'member-1',
        'roles': <String>['member'],
      });
      final controller = AppController(
        initialBaseUrl: 'http://localhost:8080',
        clientFactory: mockApiFactory(authMode: 'jwt', requested: requested),
      );
      final ok = await controller.connect(
        token: token,
        previewRole: Role.admin,
      );
      expect(ok, isTrue);
      expect(controller.authJwt, isTrue);
      expect(controller.subject, 'member-1');
      expect(controller.effectiveRole, Role.member);
      expect(controller.allows(Role.operator), isFalse);
      expect(requested, <String>[
        'GET /v1/client-config',
        'GET /v1/runtime/clock',
      ]);

      controller.setPreviewRole(Role.admin);
      expect(controller.effectiveRole, Role.member);
    },
  );

  test('JWT connection errors are clear and do not connect', () async {
    final controller = AppController(
      initialBaseUrl: 'http://localhost:8080',
      clientFactory: mockApiFactory(authMode: 'jwt'),
    );
    expect(await controller.connect(), isFalse);
    expect(controller.connected, isFalse);
    expect(controller.connectionError, contains('bearer token'));

    final noRoles = fakeJwt(<String, dynamic>{
      'sub': 'user',
      'roles': <String>['guest'],
    });
    expect(await controller.connect(token: noRoles), isFalse);
    expect(controller.connectionError, contains('rolü yok'));

    final valid = fakeJwt(<String, dynamic>{'sub': 'user', 'role': 'member'});
    expect(await controller.connect(token: valid), isTrue);
    expect(controller.connected, isTrue);
  });

  test('reports API failures during JWT verification', () async {
    final token = fakeJwt(<String, dynamic>{'sub': 'user', 'role': 'member'});
    final controller = AppController(
      initialBaseUrl: 'http://localhost:8080',
      clientFactory: mockApiFactory(authMode: 'jwt', clockStatus: 401),
    );
    expect(await controller.connect(token: token), isFalse);
    expect(controller.connectionError, contains('UNAUTHENTICATED'));
  });

  test('loads workspace lists and clears them when server changes', () async {
    final requested = <String>[];
    final controller = AppController(
      initialBaseUrl: 'http://localhost:8080',
      clientFactory: (baseUrl, token) {
        return ApiClient(
          baseUrl: baseUrl,
          token: token,
          httpClient: MockClient((request) async {
            final path = request.url.path;
            requested.add('${request.method} $path');
            if (path == '/v1/client-config') {
              return jsonResponse(<String, dynamic>{
                'api_version': 'v1',
                'auth_mode': 'disabled',
                'demo_mode': false,
              });
            }
            if (path == '/v1/pools') {
              return jsonResponse(<String, dynamic>{
                'pools': <Map<String, dynamic>>[
                  <String, dynamic>{
                    'id': 'p-1',
                    'code': 'DEMO-1',
                    'name': 'Demo pool',
                    'currency': <String, dynamic>{
                      'currency': 'TRY',
                      'scale': 2,
                    },
                    'delivery_strategy': 'DELIVERY_STRATEGY_LOTTERY',
                    'status': 'POOL_STATUS_ACTIVE',
                    'policy_version': 'v1',
                  },
                ],
              });
            }
            if (path == '/v1/quotas') {
              return jsonResponse(<String, dynamic>{
                'quotas': <Map<String, dynamic>>[
                  <String, dynamic>{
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
                    'delivery_strategy': 'DELIVERY_STRATEGY_LOTTERY',
                    'policy_version': 'v1',
                  },
                ],
              });
            }
            if (path == '/v1/allocations') {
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
            }
            if (path == '/v1/bridge-facilities') {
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
            }
            if (path == '/v1/collaterals') {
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
            }
            if (path == '/v1/campaigns') {
              return jsonResponse(<String, dynamic>{
                'campaigns': <Map<String, dynamic>>[],
              });
            }
            if (path == '/v1/defaults') {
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
            }
            return jsonResponse(<String, dynamic>{
              'code': 'NOT_FOUND',
              'message': 'missing',
            }, status: 404);
          }),
        );
      },
    );
    await controller.connect();
    await controller.refreshLists();
    expect(controller.listsError, isNull);
    expect(controller.pools.single.code, 'DEMO-1');
    expect(controller.quotas.single.quotaNo, 'Q-101');
    expect(controller.allocations.single.period, 2);
    expect(controller.bridgeFacilities.single.code, 'BR-1');
    expect(controller.collaterals.single.collateralType, 'PROPERTY');
    expect(controller.defaults.single.state, 'DEFAULT_STATE_OPEN');
    expect(controller.campaigns, isEmpty);
    expect(controller.quotaParticipantIds['q-1'], 'u-1');

    controller.selectQuota('q-1');
    expect(controller.selectedQuotaId, 'q-1');
    expect(controller.selectedPoolId, 'p-1');
    expect(requested, contains('GET /v1/pools'));
    expect(requested, contains('GET /v1/defaults'));

    await controller.connect(baseUrl: 'http://127.0.0.1:8080');
    expect(controller.baseUrl, 'http://127.0.0.1:8080');
    expect(controller.pools, isEmpty);
    expect(controller.quotas, isEmpty);
    expect(controller.allocations, isEmpty);
    expect(controller.bridgeFacilities, isEmpty);
    expect(controller.collaterals, isEmpty);
    expect(controller.defaults, isEmpty);
    expect(controller.selectedPoolId, isNull);
    expect(controller.selectedQuotaId, isNull);
  });
}
