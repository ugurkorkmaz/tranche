import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:tranche_frontend/core/api_client.dart';
import 'package:tranche_frontend/core/jwt.dart';
import 'package:tranche_frontend/core/models.dart';
import 'package:tranche_frontend/core/money.dart';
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
    expect(controller.connectionError, contains('requires a bearer token'));

    final noRoles = fakeJwt(<String, dynamic>{
      'sub': 'user',
      'roles': <String>['guest'],
    });
    expect(await controller.connect(token: noRoles), isFalse);
    expect(
      controller.connectionError,
      contains('no member, operator, or admin role'),
    );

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

  test(
    'tracks recent workspace references and clears them when server changes',
    () async {
      final controller = AppController(
        initialBaseUrl: 'http://localhost:8080',
        clientFactory: mockApiFactory(authMode: 'disabled'),
      );
      await controller.connect();
      const pool = PoolInfo(
        id: 'p-1',
        code: 'DEMO-1',
        name: 'Demo pool',
        currency: 'TRY',
        scale: 2,
        deliveryStrategy: 'DELIVERY_STRATEGY_LOTTERY',
        status: 'POOL_STATUS_DRAFT',
        branchId: '',
        policyVersion: 'v1',
        startsOn: '2030-01-31',
        endsOn: '',
        createdAt: null,
        updatedAt: null,
      );
      final quota = QuotaInfo(
        id: 'q-1',
        poolId: 'p-1',
        quotaNo: 'Q-101',
        participantId: 'u-1',
        state: 'QUOTA_STATE_PENDING',
        targetAmount: const Money(currency: 'TRY', amount: 1200000, scale: 2),
        paidAmount: const Money(currency: 'TRY', amount: 0, scale: 2),
        installmentAmount: const Money(
          currency: 'TRY',
          amount: 100000,
          scale: 2,
        ),
        installmentCount: 12,
        targetPeriod: 3,
        deliveryStrategy: 'DELIVERY_STRATEGY_LOTTERY',
        branchId: '',
        policyVersion: 'v1',
        createdAt: null,
        updatedAt: null,
      );
      controller.rememberPool(pool);
      controller.rememberQuota(quota);
      expect(controller.selectedPoolId, 'p-1');
      expect(controller.selectedQuotaId, 'q-1');
      expect(controller.recentPools.single.id, 'p-1');
      expect(controller.recentQuotas.single.label, 'Q-101 · PENDING');

      await controller.connect(baseUrl: 'http://127.0.0.1:8080');
      expect(controller.baseUrl, 'http://127.0.0.1:8080');
      expect(controller.recentPools, isEmpty);
      expect(controller.recentQuotas, isEmpty);
      expect(controller.selectedPoolId, isNull);
    },
  );
}
