import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:tranche_frontend/core/jwt.dart';

String fakeJwt(Map<String, dynamic> payload) {
  String segment(Object value) =>
      base64Url.encode(utf8.encode(jsonEncode(value))).replaceAll('=', '');
  return '${segment(<String, dynamic>{'alg': 'HS256', 'typ': 'JWT'})}.'
      '${segment(payload)}.signature';
}

void main() {
  test('decodes roles array, single role, and subject', () {
    final claims = decodeJwtClaims(
      fakeJwt(<String, dynamic>{
        'sub': 'user-1',
        'roles': <String>['member', 'operator', 'unknown'],
      }),
    );
    expect(claims.subject, 'user-1');
    expect(claims.roles, <Role>[Role.member, Role.operator]);
    expect(claims.highest, Role.operator);
  });

  test('decodes optional display name and avatar from OAuth tokens', () {
    final claims = decodeJwtClaims(
      fakeJwt(<String, dynamic>{
        'sub': 'octo-member',
        'roles': <String>['member'],
        'name': 'Octo Member',
        'avatar_url': 'https://avatars.example/octo-member',
      }),
    );
    expect(claims.name, 'Octo Member');
    expect(claims.avatarUrl, 'https://avatars.example/octo-member');
  });

  test('accepts singular role claim and ignores unknown roles', () {
    final claims = decodeJwtClaims(
      fakeJwt(<String, dynamic>{
        'sub': 'user-2',
        'role': 'admin',
        'roles': <String>['guest'],
      }),
    );
    expect(claims.roles, <Role>[Role.admin]);
    expect(claims.highest, Role.admin);
  });

  test('rejects malformed tokens', () {
    expect(() => decodeJwtClaims('not-a-jwt'), throwsFormatException);
    expect(() => decodeJwtClaims('a.b'), throwsFormatException);
    expect(
      () => decodeJwtClaims(
        '${base64Url.encode(utf8.encode('{}'))}.${base64Url.encode(utf8.encode('not-json'))}.sig',
      ),
      throwsFormatException,
    );
  });

  test('role hierarchy member < operator < admin', () {
    expect(roleAllows(Role.member, Role.member), isTrue);
    expect(roleAllows(Role.member, Role.operator), isFalse);
    expect(roleAllows(Role.operator, Role.member), isTrue);
    expect(roleAllows(Role.admin, Role.operator), isTrue);
    expect(roleAllows(null, Role.member), isFalse);
    expect(roleFromWire('OPERATOR'), Role.operator);
    expect(roleFromWire('guest'), isNull);
  });
}
