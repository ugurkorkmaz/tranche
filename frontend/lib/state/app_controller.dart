import 'package:flutter/foundation.dart';

import '../core/api_client.dart';
import '../core/api_exception.dart';
import '../core/app_config.dart';
import '../core/formatting.dart';
import '../core/ids.dart';
import '../core/jwt.dart';
import '../core/models.dart';
import '../core/money.dart';
import '../core/session_store.dart';

typedef ApiClientFactory = ApiClient Function(String baseUrl, String? token);

class DemoSummary {
  const DemoSummary({
    required this.pool,
    required this.quotas,
    required this.participantNames,
    required this.draw,
    required this.winnerQuota,
    required this.winnerParticipantName,
    required this.reserve,
    required this.facility,
    required this.allocation,
    required this.reserveSetupResult,
    required this.closeResult,
    required this.cashIn,
  });

  final PoolInfo pool;
  final List<QuotaInfo> quotas;
  final Map<String, String> participantNames;
  final LotteryDrawInfo draw;
  final QuotaInfo winnerQuota;
  final String winnerParticipantName;
  final ReserveInfo reserve;
  final BridgeFacilityInfo facility;
  final PoolAllocationInfo allocation;
  final ClosePeriodResult reserveSetupResult;
  final ClosePeriodResult closeResult;
  final int cashIn;

  Money get currency => winnerQuota.targetAmount;
}

/// Session, role, and small workspace state for the web client.
class AppController extends ChangeNotifier {
  AppController({String? initialBaseUrl, ApiClientFactory? clientFactory})
    : baseUrl = initialBaseUrl ?? AppConfig.apiBaseUrl,
      _clientFactory = clientFactory ?? _defaultClientFactory {
    _languageCode = defaultLanguageCode();
    setFormattingLanguage(_languageCode);
  }

  static ApiClient _defaultClientFactory(String baseUrl, String? token) {
    return ApiClient(baseUrl: baseUrl, token: token);
  }

  final ApiClientFactory _clientFactory;

  String baseUrl;
  String? _token;
  ClientConfig? _config;
  ClientConfig? _probeConfig;
  ApiClient? _api;
  Role _previewRole = Role.operator;
  List<Role> _tokenRoles = const <Role>[];
  String? _subject;
  String? _displayName;
  String? _avatarUrl;
  bool _connecting = false;
  String? _connectionError;
  String? _connectionErrorCode;
  bool _demoBusy = false;
  DemoSummary? _demoSummary;
  String _languageCode = 'tr';

  final Map<String, String> participantNames = <String, String>{};
  final Map<String, String> quotaParticipantIds = <String, String>{};

  List<PoolInfo> pools = <PoolInfo>[];
  List<QuotaInfo> quotas = <QuotaInfo>[];
  List<PoolAllocationInfo> allocations = <PoolAllocationInfo>[];
  List<BridgeFacilityInfo> bridgeFacilities = <BridgeFacilityInfo>[];
  List<CollateralInfo> collaterals = <CollateralInfo>[];
  List<CollateralDefaultInfo> defaults = <CollateralDefaultInfo>[];
  List<CampaignInfo> campaigns = <CampaignInfo>[];
  List<ParticipationFeeSummaryInfo> feeSummary =
      <ParticipationFeeSummaryInfo>[];
  bool _listsBusy = false;
  bool _listsReloadQueued = false;
  Object? _listsError;

  String? selectedPoolId;
  String? selectedQuotaId;

  ApiClient? get api => _api;
  ClientConfig? get config => _config;
  ClientConfig? get probeConfig => _probeConfig;
  bool get connected => _api != null && _config != null;
  bool get isConnecting => _connecting;
  String? get connectionError => _connectionError;
  String? get connectionErrorCode => _connectionErrorCode;
  String? get token => _token;
  String? get subject => _subject;
  String get displayName => (_displayName != null && _displayName!.isNotEmpty)
      ? _displayName!
      : (_subject ?? 'Kullanıcı');
  String? get avatarUrl => _avatarUrl;
  Role get previewRole => _previewRole;
  List<Role> get tokenRoles => _tokenRoles;
  bool get demoBusy => _demoBusy;
  DemoSummary? get demoSummary => _demoSummary;
  String get languageCode => _languageCode;

  void setLanguage(String code) {
    final normalized = code == 'en' ? 'en' : 'tr';
    if (normalized == _languageCode) return;
    _languageCode = normalized;
    writeLanguageCode(normalized);
    setFormattingLanguage(normalized);
    notifyListeners();
  }

  bool get listsBusy => _listsBusy;
  Object? get listsError => _listsError;

  bool get authJwt => _config?.authJwt ?? false;
  bool get authDisabled => _config?.authDisabled ?? true;
  bool get demoMode => _config?.demoMode ?? false;

  Role? get effectiveRole => authJwt ? highestRole(_tokenRoles) : _previewRole;

  bool allows(Role required) => roleAllows(effectiveRole, required);

  String? participantIdForQuota(String quotaId) =>
      quotaParticipantIds[quotaId.trim()];

  String participantLabel(String id) {
    final value = id.trim();
    if (value.isEmpty) return 'Katılımcı';
    final known = participantNames[value];
    if (known != null && known.isNotEmpty) return known;
    return 'Katılımcı ${shortId(value, length: 8)}';
  }

  void rememberParticipant(String id, String name) {
    final value = id.trim();
    final label = name.trim();
    if (value.isEmpty || label.isEmpty) return;
    participantNames[value] = label;
  }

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
    _connectionErrorCode = null;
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
      String? displayName;
      String? avatarUrl;
      if (cfg.authJwt) {
        if (candidateToken == null) {
          throw const FormatException('Bu sunucu için bearer token gerekli.');
        }
        final claims = decodeJwtClaims(candidateToken);
        if (claims.roles.isEmpty) {
          throw const FormatException(
            'Token içinde member, operator veya admin rolü yok.',
          );
        }
        roles = claims.roles;
        subject = claims.subject;
        displayName = claims.name;
        avatarUrl = claims.avatarUrl;
        await client.getVirtualClock();
      }
      final changedServer = client.baseUrl != this.baseUrl;
      this.baseUrl = client.baseUrl;
      _token = candidateToken;
      _config = cfg;
      _probeConfig = cfg;
      _api = client;
      _tokenRoles = roles;
      _subject = subject;
      _displayName = displayName;
      _avatarUrl = avatarUrl;
      if (candidateToken != null) {
        writeSessionToken(candidateToken);
      }
      if (previewRole != null) {
        _previewRole = previewRole;
      }
      if (changedServer) {
        _clearWorkspace();
      }
      _connectionError = null;
      _connectionErrorCode = null;
      _connecting = false;
      notifyListeners();
      return true;
    } on ApiException catch (error) {
      _connectionErrorCode = error.code;
      _connectionError =
          '${reasonLabel(error.reasonCode ?? error.code)}: ${error.message}';
    } on FormatException catch (error) {
      _connectionErrorCode = 'INVALID_TOKEN';
      _connectionError = error.message;
    } on Exception catch (error) {
      _connectionErrorCode = 'NETWORK_ERROR';
      _connectionError = 'Bağlantı kurulamadı: $error';
    }
    _connecting = false;
    notifyListeners();
    return false;
  }

  Future<ClientConfig?> probeServerConfig(String baseUrl) async {
    try {
      final cfg = await _clientFactory(baseUrl, null).fetchClientConfig();
      _probeConfig = cfg;
      notifyListeners();
      return cfg;
    } on Exception {
      return null;
    }
  }

  /// Restores a GitHub OAuth redirect token or saved browser session, or
  /// connects directly when auth is disabled.
  Future<void> restoreSession() async {
    final redirect = takeAuthRedirect();
    final saved = readSessionToken();
    final token = redirect.token ?? saved;
    if (token != null && token.trim().isNotEmpty) {
      final ok = await connect(token: token);
      if (ok) {
        writeSessionToken(token);
        return;
      }
      final code = _connectionErrorCode;
      if (code == 'UNAUTHENTICATED' || code == 'INVALID_TOKEN') {
        writeSessionToken(null);
      }
      if (redirect.error != null) {
        _connectionError = redirect.error;
        notifyListeners();
      }
      return;
    }
    if (redirect.error != null) {
      _connectionError = redirect.error;
      notifyListeners();
      return;
    }
    await connect();
  }

  void disconnect() {
    writeSessionToken(null);
    _api = null;
    _config = null;
    _probeConfig = null;
    _token = null;
    _tokenRoles = const <Role>[];
    _subject = null;
    _displayName = null;
    _avatarUrl = null;
    _connectionError = null;
    _connectionErrorCode = null;
    _clearWorkspace();
    notifyListeners();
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
    for (final quota in quotas) {
      if (quota.id == value) {
        selectedPoolId = quota.poolId;
        break;
      }
    }
    notifyListeners();
  }

  /// Reloads every workspace list from the public API. Failures are stored in
  /// [listsError] so views can show a clear retry banner without dropping the
  /// connection or previously loaded data.
  Future<void> refreshLists() async {
    final client = _api;
    if (client == null) return;
    if (_listsBusy) {
      _listsReloadQueued = true;
      return;
    }
    _listsBusy = true;
    _listsError = null;
    notifyListeners();
    try {
      final results = await Future.wait<Object>(<Future<Object>>[
        client.listPools(),
        client.listQuotas(),
        client.listAllocations(),
        client.listBridgeFacilities(),
        client.listCollaterals(),
        client.listDefaults(),
        client.listCampaigns(),
      ]);
      pools = results[0] as List<PoolInfo>;
      quotas = results[1] as List<QuotaInfo>;
      allocations = results[2] as List<PoolAllocationInfo>;
      bridgeFacilities = results[3] as List<BridgeFacilityInfo>;
      collaterals = results[4] as List<CollateralInfo>;
      defaults = results[5] as List<CollateralDefaultInfo>;
      campaigns = results[6] as List<CampaignInfo>;
      try {
        feeSummary = await client.getParticipationFeeSummary();
      } on Exception {
        // Fee summary is supplementary; keep the rest of the workspace usable.
      }
      for (final quota in quotas) {
        quotaParticipantIds[quota.id] = quota.participantId;
      }
      if (selectedPoolId != null &&
          !pools.any((pool) => pool.id == selectedPoolId)) {
        selectedPoolId = null;
      }
      if (selectedQuotaId != null &&
          !quotas.any((quota) => quota.id == selectedQuotaId)) {
        selectedQuotaId = null;
      }
    } on Exception catch (error) {
      _listsError = error;
    } finally {
      _listsBusy = false;
      notifyListeners();
      if (_listsReloadQueued) {
        _listsReloadQueued = false;
        await refreshLists();
      }
    }
  }

  /// Creates a complete demo story with the public API:
  /// pool -> 4 participants/quotas -> lottery draw -> reserve -> bridge
  /// facility -> winner allocation -> period close.
  Future<DemoSummary> createDemoWorkspace() async {
    final client = _api;
    if (client == null) {
      throw const ApiException(
        statusCode: null,
        code: 'NOT_CONNECTED',
        message: 'Önce API bağlantısı kurun.',
      );
    }
    if (_demoBusy) {
      throw const ApiException(
        statusCode: null,
        code: 'DEMO_BUSY',
        message: 'Demo zaten hazırlanıyor.',
      );
    }
    _demoBusy = true;
    notifyListeners();
    try {
      final stamp = DateTime.now().millisecondsSinceEpoch
          .toRadixString(36)
          .toUpperCase();
      final short = stamp.length > 6
          ? stamp.substring(stamp.length - 6)
          : stamp;
      const policyVersion = 'v1';
      const currency = 'TRY';
      const scale = 2;
      final startsOn = dateInput(DateTime.now());

      var pool = await client.createPool(
        code: 'DEMO-$short',
        name: 'Demo Tasarruf Havuzu',
        currency: currency,
        scale: scale,
        deliveryStrategy: 'DELIVERY_STRATEGY_LOTTERY',
        policyVersion: policyVersion,
        startsOn: startsOn,
      );
      pool = await client.activatePool(pool.id);

      final participantSpecs = <(String, String, int)>[
        ('Ayşe Yılmaz', 'K-101', 2),
        ('Mehmet Demir', 'K-102', 3),
        ('Zeynep Kaya', 'K-103', 4),
        ('Ali Çelik', 'K-104', 5),
      ];
      final quotas = <QuotaInfo>[];
      final demoParticipantNames = <String, String>{};
      for (final spec in participantSpecs) {
        final participantId = newUuidV4();
        demoParticipantNames[participantId] = spec.$1;
        participantNames[participantId] = spec.$1;
        var quota = await client.createQuota(
          poolId: pool.id,
          quotaNo: spec.$2,
          participantId: participantId,
          targetAmount: const Money(
            currency: currency,
            amount: 1200000,
            scale: scale,
          ),
          installmentAmount: const Money(
            currency: currency,
            amount: 100000,
            scale: scale,
          ),
          installmentCount: 12,
          targetPeriod: spec.$3,
          deliveryStrategy: 'DELIVERY_STRATEGY_UNSPECIFIED',
          policyVersion: policyVersion,
          participationFeeBps: 200,
        );
        quota = await client.transitionQuotaState(
          quota.id,
          'QUOTA_STATE_ACTIVE',
        );
        quotaParticipantIds[quota.id] = quota.participantId;
        quotas.add(quota);
      }

      final reserve = await client.configureReserve(
        poolId: pool.id,
        targetAmount: const Money(
          currency: currency,
          amount: 500000,
          scale: scale,
        ),
        policyVersion: policyVersion,
      );
      // First close pre-funds the reserve buffer from earlier-period cash.
      final reserveSetupResult = await client.closePeriod(
        poolId: pool.id,
        period: 1,
        currency: currency,
        scale: scale,
        policyVersion: policyVersion,
        openingCash: 0,
        cashIn: 500000,
        exitsPaid: 0,
        slipDeltaPeriods: 1,
        maxSlipCount: 1,
        maxBridgeFeeBps: 1000,
      );

      final draw = await client.runDraw(
        poolId: pool.id,
        period: 2,
        drawNo: 1,
        seed: 'demo-$short',
        policyVersion: policyVersion,
      );
      final winnerEntry = draw.entries.firstWhere(
        (entry) => entry.selected,
        orElse: () => draw.entries.first,
      );
      final winnerQuota = quotas.firstWhere(
        (quota) => quota.id == winnerEntry.quotaId,
      );
      final winnerName =
          demoParticipantNames[winnerQuota.participantId] ??
          participantLabel(winnerQuota.participantId);

      final facility = await client.createBridgeFacility(
        code: 'DEMO-BRIDGE-$short',
        providerName: 'Demo Köprü Bankası',
        capAmount: const Money(
          currency: currency,
          amount: 5000000,
          scale: scale,
        ),
        feeBps: 150,
        policyVersion: policyVersion,
      );
      final allocation = await client.createAllocation(
        quotaId: winnerQuota.id,
        period: 2,
        amount: const Money(currency: currency, amount: 1200000, scale: scale),
        holdAmount: const Money(
          currency: currency,
          amount: 1200000,
          scale: scale,
        ),
        policyVersion: policyVersion,
        reasonCode: 'REASON_CODE_LOTTERY_DRAW',
        drawEntryId: winnerEntry.id,
      );
      const cashIn = 400000;
      final closeResult = await client.closePeriod(
        poolId: pool.id,
        period: 2,
        currency: currency,
        scale: scale,
        policyVersion: policyVersion,
        openingCash: 0,
        cashIn: cashIn,
        exitsPaid: 0,
        slipDeltaPeriods: 1,
        maxSlipCount: 1,
        maxBridgeFeeBps: 1000,
        facilityId: facility.id,
      );

      final summary = DemoSummary(
        pool: pool,
        quotas: quotas,
        participantNames: demoParticipantNames,
        draw: draw,
        winnerQuota: winnerQuota,
        winnerParticipantName: winnerName,
        reserve: reserve,
        facility: facility,
        allocation: allocation,
        reserveSetupResult: reserveSetupResult,
        closeResult: closeResult,
        cashIn: cashIn,
      );
      _demoSummary = summary;
      selectedPoolId = pool.id;
      selectedQuotaId = winnerQuota.id;
      await refreshLists();
      return summary;
    } finally {
      _demoBusy = false;
      notifyListeners();
    }
  }

  /// Creates and activates the three starter campaigns when their codes are
  /// missing. Returns the number of newly created campaigns.
  Future<int> createSampleCampaigns() async {
    final client = _api;
    if (client == null) {
      throw const ApiException(
        statusCode: null,
        code: 'NOT_CONNECTED',
        message: 'Önce API bağlantısı kurun.',
      );
    }
    final existingCodes = campaigns.map((item) => item.code).toSet();
    final specs =
        <
          ({
            String code,
            String name,
            String productType,
            int termMonths,
            int installmentMinor,
            int targetPeriod,
            String strategy,
            int feeBps,
            int feeFixedMinor,
          })
        >[
          (
            code: 'KONUT-24',
            name: 'Konut Tasarrufu 24 Ay',
            productType: 'KONUT',
            termMonths: 24,
            installmentMinor: 100000,
            targetPeriod: 3,
            strategy: 'DELIVERY_STRATEGY_LOTTERY',
            feeBps: 200,
            feeFixedMinor: 0,
          ),
          (
            code: 'TASIT-60',
            name: 'Taşıt Tasarrufu 60 Ay',
            productType: 'TAŞIT',
            termMonths: 60,
            installmentMinor: 75000,
            targetPeriod: 5,
            strategy: 'DELIVERY_STRATEGY_SEQUENTIAL',
            feeBps: 150,
            feeFixedMinor: 0,
          ),
          (
            code: 'GENEL-120',
            name: 'Genel Tasarruf 120 Ay',
            productType: 'GENEL',
            termMonths: 120,
            installmentMinor: 50000,
            targetPeriod: 6,
            strategy: 'DELIVERY_STRATEGY_SPLIT',
            feeBps: 100,
            feeFixedMinor: 0,
          ),
        ];
    var created = 0;
    for (final spec in specs) {
      if (existingCodes.contains(spec.code)) continue;
      final installment = Money(
        currency: 'TRY',
        amount: spec.installmentMinor,
        scale: 2,
      );
      final target = Money(
        currency: 'TRY',
        amount: spec.installmentMinor * spec.termMonths,
        scale: 2,
      );
      final campaign = await client.createCampaign(
        code: spec.code,
        name: spec.name,
        description: 'Hazır örnek kampanya.',
        productType: spec.productType,
        installmentAmount: installment,
        targetAmount: target,
        reserveTarget: const Money(currency: 'TRY', amount: 500000, scale: 2),
        bridgeCap: const Money(currency: 'TRY', amount: 5000000, scale: 2),
        termMonths: spec.termMonths,
        targetPeriod: spec.targetPeriod,
        deliveryStrategy: spec.strategy,
        splitCount: 2,
        bridgeFeeBps: 150,
        policyVersion: 'v1',
        participationFeeFixed: Money(
          currency: 'TRY',
          amount: spec.feeFixedMinor,
          scale: 2,
        ),
        participationFeeBps: spec.feeBps,
      );
      await client.activateCampaign(campaign.id);
      created++;
    }
    if (created > 0) {
      await refreshLists();
    }
    return created;
  }

  void _clearWorkspace() {
    pools = <PoolInfo>[];
    quotas = <QuotaInfo>[];
    allocations = <PoolAllocationInfo>[];
    bridgeFacilities = <BridgeFacilityInfo>[];
    collaterals = <CollateralInfo>[];
    defaults = <CollateralDefaultInfo>[];
    campaigns = <CampaignInfo>[];
    feeSummary = <ParticipationFeeSummaryInfo>[];
    _listsError = null;
    participantNames.clear();
    quotaParticipantIds.clear();
    selectedPoolId = null;
    selectedQuotaId = null;
    _demoSummary = null;
  }
}
