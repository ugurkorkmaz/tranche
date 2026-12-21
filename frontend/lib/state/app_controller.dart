import 'package:flutter/foundation.dart';

import '../core/api_client.dart';
import '../core/api_exception.dart';
import '../core/app_config.dart';
import '../core/formatting.dart';
import '../core/jwt.dart';
import '../core/models.dart';

typedef ApiClientFactory = ApiClient Function(String baseUrl, String? token);

class RecentRef {
  const RecentRef({required this.id, required this.label});

  final String id;
  final String label;
}

/// Session, role, and small workspace state for the web client.
class AppController extends ChangeNotifier {
  AppController({String? initialBaseUrl, ApiClientFactory? clientFactory})
    : baseUrl = initialBaseUrl ?? AppConfig.apiBaseUrl,
      _clientFactory = clientFactory ?? _defaultClientFactory;

  static ApiClient _defaultClientFactory(String baseUrl, String? token) {
    return ApiClient(baseUrl: baseUrl, token: token);
  }

  final ApiClientFactory _clientFactory;

  String baseUrl;
  String? _token;
  ClientConfig? _config;
  ApiClient? _api;
  Role _previewRole = Role.operator;
  List<Role> _tokenRoles = const <Role>[];
  String? _subject;
  bool _connecting = false;
  String? _connectionError;

  final List<RecentRef> recentPools = <RecentRef>[];
  final List<RecentRef> recentQuotas = <RecentRef>[];
  final List<RecentRef> recentCollaterals = <RecentRef>[];
  final List<RecentRef> recentDefaults = <RecentRef>[];
  final List<RecentRef> recentSimRuns = <RecentRef>[];

  String? selectedPoolId;
  String? selectedQuotaId;

  ApiClient? get api => _api;
  ClientConfig? get config => _config;
  bool get connected => _api != null && _config != null;
  bool get isConnecting => _connecting;
  String? get connectionError => _connectionError;
  String? get token => _token;
  String? get subject => _subject;
  Role get previewRole => _previewRole;
  List<Role> get tokenRoles => _tokenRoles;

  bool get authJwt => _config?.authJwt ?? false;
  bool get authDisabled => _config?.authDisabled ?? true;
  bool get demoMode => _config?.demoMode ?? false;

  Role? get effectiveRole => authJwt ? highestRole(_tokenRoles) : _previewRole;

  bool allows(Role required) => roleAllows(effectiveRole, required);

  void clearConnectionError() {
    if (_connectionError == null) return;
    _connectionError = null;
    notifyListeners();
  }

  Future<bool> connect({
    String? baseUrl,
    String? token,
    Role? previewRole,
  }) async {
    _connecting = true;
    _connectionError = null;
    notifyListeners();
    final candidateBase = baseUrl != null && baseUrl.trim().isNotEmpty
        ? baseUrl.trim()
        : this.baseUrl;
    final candidateToken = token != null && token.trim().isNotEmpty
        ? token.trim()
        : null;
    try {
      final client = _clientFactory(candidateBase, candidateToken);
      final cfg = await client.fetchClientConfig();
      var roles = const <Role>[];
      String? subject;
      if (cfg.authJwt) {
        if (candidateToken == null) {
          throw const FormatException('This server requires a bearer token.');
        }
        final claims = decodeJwtClaims(candidateToken);
        if (claims.roles.isEmpty) {
          throw const FormatException(
            'Token has no member, operator, or admin role.',
          );
        }
        roles = claims.roles;
        subject = claims.subject;
        await client.getVirtualClock();
      }
      final changedServer = client.baseUrl != this.baseUrl;
      this.baseUrl = client.baseUrl;
      _token = candidateToken;
      _config = cfg;
      _api = client;
      _tokenRoles = roles;
      _subject = subject;
      if (previewRole != null) {
        _previewRole = previewRole;
      }
      if (changedServer) {
        _clearWorkspace();
      }
      _connectionError = null;
      _connecting = false;
      notifyListeners();
      return true;
    } on ApiException catch (error) {
      final reason = error.reasonCode;
      _connectionError = reason == null
          ? '${error.code}: ${error.message}'
          : '${error.code} ($reason): ${error.message}';
    } on FormatException catch (error) {
      _connectionError = error.message;
    } on Exception catch (error) {
      _connectionError = 'Could not connect: $error';
    }
    _connecting = false;
    notifyListeners();
    return false;
  }

  void setPreviewRole(Role role) {
    if (authJwt || _previewRole == role) return;
    _previewRole = role;
    notifyListeners();
  }

  void selectPool(String poolId) {
    final value = poolId.trim();
    if (value.isEmpty || selectedPoolId == value) return;
    selectedPoolId = value;
    notifyListeners();
  }

  void selectQuota(String quotaId) {
    final value = quotaId.trim();
    if (value.isEmpty || selectedQuotaId == value) return;
    selectedQuotaId = value;
    notifyListeners();
  }

  void rememberPool(PoolInfo pool) {
    _remember(
      recentPools,
      RecentRef(id: pool.id, label: '${pool.code} · ${pool.name}'),
    );
    selectedPoolId = pool.id;
    notifyListeners();
  }

  void rememberQuota(QuotaInfo quota) {
    _remember(
      recentQuotas,
      RecentRef(
        id: quota.id,
        label: '${quota.quotaNo} · ${enumLabel(quota.state)}',
      ),
    );
    selectedQuotaId = quota.id;
    selectedPoolId = quota.poolId;
    notifyListeners();
  }

  void rememberCollateral(CollateralInfo collateral) {
    _remember(
      recentCollaterals,
      RecentRef(
        id: collateral.id,
        label: '${collateral.collateralType} · ${enumLabel(collateral.state)}',
      ),
    );
    notifyListeners();
  }

  void rememberDefault(CollateralDefaultInfo record) {
    _remember(
      recentDefaults,
      RecentRef(
        id: record.id,
        label:
            '${enumLabel(record.state)} · ${record.quotaId.split('-').first}',
      ),
    );
    notifyListeners();
  }

  void rememberSimRun(SimRunInfo run) {
    _remember(
      recentSimRuns,
      RecentRef(id: run.id, label: '${run.name} · ${enumLabel(run.status)}'),
    );
    notifyListeners();
  }

  void _remember(List<RecentRef> list, RecentRef ref) {
    list.removeWhere((item) => item.id == ref.id);
    list.insert(0, ref);
    if (list.length > 8) {
      list.removeRange(8, list.length);
    }
  }

  void _clearWorkspace() {
    recentPools.clear();
    recentQuotas.clear();
    recentCollaterals.clear();
    recentDefaults.clear();
    recentSimRuns.clear();
    selectedPoolId = null;
    selectedQuotaId = null;
  }
}
