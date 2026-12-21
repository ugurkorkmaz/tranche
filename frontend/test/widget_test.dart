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
            featureName: 'Operator view',
            child: const Text('secret operator controls'),
          ),
        ),
      ),
    );
    expect(find.text('secret operator controls'), findsNothing);
    expect(find.text('Operator view needs the operator role'), findsOneWidget);
    expect(find.textContaining('current role is member'), findsOneWidget);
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

    expect(find.text('Operator view'), findsWidgets);
    expect(find.text('Simulation view'), findsNothing);
    expect(find.text('Virtual clock'), findsNothing);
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

    expect(find.text('Simulation view'), findsOneWidget);
    await tester.tap(find.text('Simulation view'));
    await tester.pumpAndSettle();
    expect(find.text('Virtual clock'), findsOneWidget);
    expect(find.text('Simulation runs'), findsOneWidget);
    expect(find.text('Advance clock'), findsOneWidget);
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

    expect(find.text('Member view'), findsWidgets);
    expect(find.text('Find a quota'), findsOneWidget);
    await tester.tap(find.text('Operator view'));
    await tester.pumpAndSettle();
    expect(find.text('Operator view needs the operator role'), findsOneWidget);
  });

  testWidgets('Connection screen connects to a mock API', (tester) async {
    final controller = AppController(
      initialBaseUrl: 'http://localhost:8080',
      clientFactory: shellApiFactory(demoMode: false),
    );
    await tester.pumpWidget(TrancheApp(controller: controller));
    await tester.pumpAndSettle();
    expect(find.text('Connect to the API'), findsOneWidget);
    await tester.ensureVisible(find.text('Connect'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Connect'));
    await tester.pumpAndSettle();
    expect(controller.connected, isTrue);
    expect(find.text('Operator view'), findsWidgets);
  });
}
