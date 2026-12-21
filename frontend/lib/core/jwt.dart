import 'dart:convert';

/// API role hierarchy: member < operator < admin.
enum Role {
  member('member', 1),
  operator('operator', 2),
  admin('admin', 3);

  const Role(this.label, this.rank);

  final String label;
  final int rank;
}

String roleLabel(Role? role) {
  return switch (role) {
    Role.member => 'katılımcı',
    Role.operator => 'operatör',
    Role.admin => 'yönetici',
    null => 'rol yok',
  };
}

String roleTitle(Role role) {
  return switch (role) {
    Role.member => 'Katılımcı',
    Role.operator => 'Operatör',
    Role.admin => 'Yönetici',
  };
}

Role? roleFromWire(String? value) {
  switch (value?.trim().toLowerCase()) {
    case 'member':
      return Role.member;
    case 'operator':
      return Role.operator;
    case 'admin':
      return Role.admin;
    default:
      return null;
  }
}

Role? highestRole(Iterable<Role> roles) {
  Role? best;
  for (final role in roles) {
    if (best == null || role.rank > best.rank) {
      best = role;
    }
  }
  return best;
}

bool roleAllows(Role? actual, Role required) {
  return actual != null && actual.rank >= required.rank;
}

class JwtClaims {
  const JwtClaims({
    required this.subject,
    required this.roles,
    this.name = '',
    this.avatarUrl = '',
  });

  final String subject;
  final List<Role> roles;
  final String name;
  final String avatarUrl;

  Role? get highest => highestRole(roles);
}

/// Reads `sub`, `roles`, and `role` from a JWT payload for UI role gating.
///
/// The signature is verified by the Tranche API on every request. The client
/// only decodes the payload to decide which views to show.
JwtClaims decodeJwtClaims(String token) {
  final parts = token.trim().split('.');
  if (parts.length != 3) {
    throw const FormatException('Token geçerli bir JWT değil.');
  }
  Object? decoded;
  try {
    final payload = utf8.decode(
      base64Url.decode(base64Url.normalize(parts[1])),
    );
    decoded = jsonDecode(payload);
  } on FormatException {
    throw const FormatException('Token içeriği geçerli bir base64 JSON değil.');
  }
  if (decoded is! Map<String, dynamic>) {
    throw const FormatException('Token içeriği bir JSON nesnesi olmalıdır.');
  }
  final roles = <Role>[];
  final rawRoles = decoded['roles'];
  if (rawRoles is List) {
    for (final item in rawRoles) {
      final role = roleFromWire(item?.toString());
      if (role != null && !roles.contains(role)) {
        roles.add(role);
      }
    }
  }
  final singleRole = roleFromWire(decoded['role']?.toString());
  if (singleRole != null && !roles.contains(singleRole)) {
    roles.add(singleRole);
  }
  roles.sort((a, b) => a.rank.compareTo(b.rank));
  final subject = (decoded['sub'] ?? '').toString().trim();
  return JwtClaims(
    subject: subject.isEmpty ? 'unknown' : subject,
    roles: roles,
    name: (decoded['name'] ?? '').toString().trim(),
    avatarUrl: (decoded['avatar_url'] ?? '').toString().trim(),
  );
}
