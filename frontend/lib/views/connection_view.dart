import 'package:material_ui/material_ui.dart';

import '../core/api_client.dart';
import '../core/jwt.dart';
import '../core/l10n.dart';
import '../core/models.dart';
import '../core/session_store.dart';
import '../state/app_controller.dart';
import '../theme/app_theme.dart';
import '../widgets/ui.dart';

/// First-run login screen. Shows GitHub OAuth as the primary path when the
/// server enables it, keeps the local demo path for auth-disabled servers, and
/// hides manual API URL/token entry under an advanced section.
class ConnectionView extends StatefulWidget {
  const ConnectionView({super.key, required this.controller});

  final AppController controller;

  @override
  State<ConnectionView> createState() => _ConnectionViewState();
}

class _ConnectionViewState extends State<ConnectionView> {
  late final TextEditingController _urlController;
  late final TextEditingController _tokenController;
  late Role _previewRole;
  ClientConfig? _probeConfig;
  bool _probing = true;
  bool _manualConnecting = false;
  String? _formError;
  int _probeGeneration = 0;

  @override
  void initState() {
    super.initState();
    _urlController = TextEditingController(text: widget.controller.baseUrl);
    _tokenController = TextEditingController();
    _previewRole = widget.controller.previewRole;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) _probeServer();
    });
  }

  @override
  void dispose() {
    _urlController.dispose();
    _tokenController.dispose();
    super.dispose();
  }

  Future<void> _probeServer() async {
    final generation = ++_probeGeneration;
    String normalized;
    try {
      normalized = ApiClient.normalizeBaseUrl(_urlController.text);
    } on FormatException catch (error) {
      setState(() {
        _probing = false;
        _probeConfig = null;
        _formError = error.message;
      });
      return;
    }
    setState(() {
      _probing = true;
      _formError = null;
    });
    final config = await widget.controller.probeServerConfig(normalized);
    if (!mounted || generation != _probeGeneration) return;
    setState(() {
      _probing = false;
      _probeConfig = config;
      if (config == null) {
        _formError = context.s(
          'Sunucuya ulaşılamadı. API adresini kontrol edin.',
          'Could not reach the server. Check the API URL.',
        );
      }
    });
  }

  Future<void> _submit({bool manual = false}) async {
    if (manual) {
      setState(() {
        _manualConnecting = true;
        _formError = null;
      });
    }
    final ok = await widget.controller.connect(
      baseUrl: _urlController.text,
      token: _tokenController.text,
      previewRole: _previewRole,
    );
    if (!mounted) return;
    setState(() {
      _manualConnecting = false;
      if (!ok) {
        _formError = widget.controller.connectionError;
      }
    });
  }

  void _startGitHubLogin() {
    String baseUrl;
    try {
      baseUrl = ApiClient.normalizeBaseUrl(_urlController.text);
    } on FormatException catch (error) {
      setState(() => _formError = error.message);
      return;
    }
    final config = _probeConfig ?? widget.controller.probeConfig;
    final loginPath = config == null || config.githubLoginUrl.isEmpty
        ? '/v1/auth/github/login'
        : config.githubLoginUrl;
    openExternalUrl(
      loginPath.startsWith('http') ? loginPath : '$baseUrl$loginPath',
    );
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final controller = widget.controller;
    return Scaffold(
      body: DecoratedBox(
        decoration: const BoxDecoration(
          gradient: LinearGradient(
            begin: Alignment.topLeft,
            end: Alignment.bottomRight,
            colors: <Color>[
              Color(0xFFEDF3EF),
              AppColors.canvas,
              Color(0xFFF7EFE2),
            ],
          ),
        ),
        child: SafeArea(
          child: Center(
            child: SingleChildScrollView(
              padding: const EdgeInsets.all(24),
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 1120),
                child: LayoutBuilder(
                  builder: (context, constraints) {
                    final intro = _IntroPanel(
                      theme: theme,
                      controller: controller,
                    );
                    final form = _buildForm(theme, controller);
                    if (constraints.maxWidth < 860) {
                      return Column(
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: <Widget>[
                          intro,
                          const SizedBox(height: 20),
                          form,
                        ],
                      );
                    }
                    return Row(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: <Widget>[
                        Expanded(flex: 11, child: intro),
                        const SizedBox(width: 24),
                        Expanded(flex: 10, child: form),
                      ],
                    );
                  },
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildForm(ThemeData theme, AppController controller) {
    final config = _probeConfig;
    final connecting = controller.isConnecting || _manualConnecting;
    final error = _formError ?? controller.connectionError;
    final isJwt = config?.authJwt ?? false;
    final githubEnabled = config?.githubOAuthEnabled ?? false;
    final authDisabled = config?.authDisabled ?? false;

    return Card(
      child: Padding(
        padding: const EdgeInsets.all(28),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    context.s('Tranche’a giriş yapın', 'Sign in to Tranche'),
                    style: theme.textTheme.headlineSmall,
                  ),
                ),
                if (_probing)
                  const Padding(
                    padding: EdgeInsets.all(4),
                    child: InlineSpinner(size: 16),
                  ),
              ],
            ),
            const SizedBox(height: 6),
            Text(
              _loginDescription(context, config),
              style: theme.textTheme.bodySmall,
            ),
            const SizedBox(height: 22),
            if (isJwt && githubEnabled) ...<Widget>[
              SizedBox(
                width: double.infinity,
                child: FilledButton.icon(
                  onPressed: connecting ? null : _startGitHubLogin,
                  icon: const Icon(Icons.code_rounded, size: 19),
                  label: Text(
                    context.s('GitHub ile giriş yap', 'Sign in with GitHub'),
                  ),
                ),
              ),
              const SizedBox(height: 10),
              Text(
                context.s(
                  'GitHub hesabınızla güvenli giriş yapın. Rolünüz (katılımcı, operatör veya yönetici) yönetici tarafından belirlenir.',
                  'Sign in securely with your GitHub account. Your role (member, operator, or admin) is assigned by an administrator.',
                ),
                style: theme.textTheme.bodySmall,
              ),
              const SizedBox(height: 18),
            ],
            if (authDisabled) ...<Widget>[
              DropdownButtonFormField<Role>(
                isExpanded: true,
                initialValue: _previewRole,
                decoration: InputDecoration(
                  labelText: context.s(
                    'Demo’da hangi rolü görmek istersiniz?',
                    'Which role do you want to explore in the demo?',
                  ),
                  prefixIcon: const Icon(Icons.badge_outlined, size: 18),
                ),
                items: Role.values
                    .map(
                      (role) => DropdownMenuItem<Role>(
                        value: role,
                        child: Text(roleTitleLocalized(context, role)),
                      ),
                    )
                    .toList(growable: false),
                onChanged: connecting
                    ? null
                    : (value) {
                        if (value != null) {
                          setState(() => _previewRole = value);
                        }
                      },
              ),
              const SizedBox(height: 16),
              SizedBox(
                width: double.infinity,
                child: FilledButton.icon(
                  onPressed: connecting ? null : () => _submit(),
                  icon: connecting
                      ? const InlineSpinner(size: 16)
                      : const Icon(Icons.arrow_forward_rounded, size: 18),
                  label: Text(
                    connecting
                        ? context.s('Bağlanıyor…', 'Connecting…')
                        : context.s('Demo’yu başlat', 'Start demo'),
                  ),
                ),
              ),
              const SizedBox(height: 16),
            ],
            if (isJwt && !githubEnabled) ...<Widget>[
              TextField(
                controller: _tokenController,
                enabled: !connecting,
                obscureText: true,
                autocorrect: false,
                decoration: InputDecoration(
                  labelText: context.s(
                    'Erişim anahtarı (token)',
                    'Access token',
                  ),
                  prefixIcon: const Icon(Icons.key_rounded, size: 18),
                ),
                onSubmitted: (_) => _submit(manual: true),
              ),
              const SizedBox(height: 14),
              SizedBox(
                width: double.infinity,
                child: FilledButton.icon(
                  onPressed: connecting ? null : () => _submit(manual: true),
                  icon: connecting
                      ? const InlineSpinner(size: 16)
                      : const Icon(Icons.login_rounded, size: 18),
                  label: Text(
                    connecting
                        ? context.s('Bağlanıyor…', 'Connecting…')
                        : context.s('Token ile bağlan', 'Connect with token'),
                  ),
                ),
              ),
              const SizedBox(height: 8),
            ],
            const SizedBox(height: 8),
            Theme(
              data: Theme.of(context)
                  .copyWith(dividerColor: Colors.transparent),
              child: ExpansionTile(
                tilePadding: EdgeInsets.zero,
                childrenPadding: const EdgeInsets.only(top: 10),
                title: Text(
                  context.s('Geliştirici bağlantısı', 'Developer connection'),
                  style: const TextStyle(
                    fontSize: 13,
                    fontWeight: FontWeight.w600,
                  ),
                ),
                children: <Widget>[
                  TextField(
                    controller: _urlController,
                    enabled: !connecting,
                    keyboardType: TextInputType.url,
                    autocorrect: false,
                    decoration: InputDecoration(
                      labelText: context.s('API adresi', 'API URL'),
                      hintText: 'http://localhost:8080',
                      prefixIcon: const Icon(Icons.link_rounded, size: 18),
                    ),
                    onSubmitted: (_) => _probeServer(),
                  ),
                  const SizedBox(height: 12),
                  if (isJwt)
                    TextField(
                      controller: _tokenController,
                      enabled: !connecting,
                      obscureText: true,
                      autocorrect: false,
                      decoration: InputDecoration(
                        labelText: context.s(
                          'Bearer token (isteğe bağlı)',
                          'Bearer token (optional)',
                        ),
                        prefixIcon: const Icon(Icons.key_rounded, size: 18),
                      ),
                    ),
                  if (isJwt) const SizedBox(height: 12),
                  Wrap(
                    spacing: 10,
                    runSpacing: 10,
                    children: <Widget>[
                      OutlinedButton.icon(
                        onPressed: connecting ? null : _probeServer,
                        icon: const Icon(Icons.refresh_rounded, size: 17),
                        label: Text(
                          context.s('Sunucuyu kontrol et', 'Check server'),
                        ),
                      ),
                      FilledButton.icon(
                        onPressed: connecting
                            ? null
                            : () => _submit(manual: true),
                        icon: connecting
                            ? const InlineSpinner(size: 16)
                            : const Icon(Icons.arrow_forward_rounded, size: 18),
                        label: Text(
                          connecting
                              ? context.s('Bağlanıyor…', 'Connecting…')
                              : context.s('Bağlan', 'Connect'),
                        ),
                      ),
                    ],
                  ),
                ],
              ),
            ),
            if (error != null) ...<Widget>[
              const SizedBox(height: 16),
              InlineBanner(
                icon: Icons.error_outline_rounded,
                tone: BannerTone.danger,
                message: error,
              ),
            ],
            const SizedBox(height: 18),
            Container(
              width: double.infinity,
              padding: const EdgeInsets.all(12),
              decoration: BoxDecoration(
                color: const Color(0xFFF7F5F0),
                borderRadius: BorderRadius.circular(10),
                border: Border.all(color: AppColors.border),
              ),
              child: Text(
                context.s(
                  'Ödeme kanalı bağlı değil — tahsilatlar demo olarak manuel kaydedilir.',
                  'No payment channel is connected — collections are recorded manually for the demo.',
                ),
                style: theme.textTheme.bodySmall,
              ),
            ),
          ],
        ),
      ),
    );
  }

  String _loginDescription(BuildContext context, ClientConfig? config) {
    if (_probing && config == null) {
      return context.s('Sunucuya bağlanılıyor…', 'Connecting to the server…');
    }
    if (config == null) {
      return context.s(
        'Sunucu adresini kontrol edip tekrar deneyin.',
        'Check the server URL and try again.',
      );
    }
    if (config.authDisabled) {
      return context.s(
        'Demo ortamı hazır. Bir rol seçip hemen deneyebilirsiniz.',
        'The demo environment is ready. Pick a role and start exploring.',
      );
    }
    if (config.githubOAuthEnabled) {
      return context.s(
        'GitHub hesabınızla tek tıkla giriş yapın.',
        'Sign in with your GitHub account in one click.',
      );
    }
    return context.s(
      'Sunucu JWT yetkisi istiyor. Erişim anahtarınızla bağlanın.',
      'This server requires JWT auth. Connect with your access token.',
    );
  }
}

String roleTitleLocalized(BuildContext context, Role role) {
  return switch (role) {
    Role.member => context.s('Katılımcı', 'Member'),
    Role.operator => context.s('Operatör', 'Operator'),
    Role.admin => context.s('Yönetici', 'Admin'),
  };
}

class _IntroPanel extends StatelessWidget {
  const _IntroPanel({required this.theme, required this.controller});

  final ThemeData theme;
  final AppController controller;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.all(30),
      decoration: BoxDecoration(
        color: AppColors.brandDark,
        borderRadius: BorderRadius.circular(20),
        gradient: const LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: <Color>[Color(0xFF103F31), Color(0xFF1A624B)],
        ),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            children: <Widget>[
              Container(
                width: 40,
                height: 40,
                decoration: BoxDecoration(
                  color: Colors.white.withValues(alpha: 0.14),
                  borderRadius: BorderRadius.circular(12),
                ),
                alignment: Alignment.center,
                child: const Text(
                  'T',
                  style: TextStyle(
                    color: Colors.white,
                    fontSize: 22,
                    fontWeight: FontWeight.w800,
                  ),
                ),
              ),
              const SizedBox(width: 10),
              const Text(
                'tranche',
                style: TextStyle(
                  color: Colors.white,
                  fontSize: 22,
                  fontWeight: FontWeight.w700,
                  letterSpacing: -0.4,
                ),
              ),
              const Spacer(),
              LanguageMenuButton(controller: controller),
            ],
          ),
          const SizedBox(height: 34),
          Text(
            context.s(
              'Tasarruf havuzunuzu güvenle yönetin.',
              'Run your savings pool with confidence.',
            ),
            style: theme.textTheme.headlineMedium?.copyWith(
              color: Colors.white,
              height: 1.12,
            ),
          ),
          const SizedBox(height: 12),
          Text(
            context.s(
              'Katılımcılar her ay taksit öder; kura veya sıralı teslimatla hedeflerine ulaşır. Taksitler, teslimatlar, katılım payı geliri ve tüm kayıtlar tek yerde şeffaf.',
              'Members pay monthly installments and reach their goals through lottery or sequential delivery. Installments, payouts, participation fee revenue, and every record stay transparent in one place.',
            ),
            style: theme.textTheme.bodyMedium?.copyWith(
              color: Colors.white.withValues(alpha: 0.82),
              height: 1.5,
            ),
          ),
          const SizedBox(height: 28),
          _IntroPoint(
            icon: Icons.person_outline_rounded,
            title: context.s('Katılımcı paneli', 'Member panel'),
            detail: context.s(
              'Planım, taksitlerim, ödemelerim, teslimat durumum ve katılım payım.',
              'My plan, installments, payments, delivery status, and participation fee.',
            ),
          ),
          const SizedBox(height: 14),
          _IntroPoint(
            icon: Icons.tune_rounded,
            title: context.s('Operatör paneli', 'Operator panel'),
            detail: context.s(
              'Günlük tahsilat, havuzlar, kotalar, likidite, teminat ve teslimat işlemleri.',
              'Daily collections, pools, quotas, liquidity, collateral, and delivery operations.',
            ),
          ),
          const SizedBox(height: 14),
          _IntroPoint(
            icon: Icons.admin_panel_settings_outlined,
            title: context.s('Yönetim paneli', 'Admin panel'),
            detail: context.s(
              'Kampanyalar, katılım payı geliri, kullanıcı yetkileri, denetim ve sistem durumu.',
              'Campaigns, participation fee revenue, user roles, audit, and system status.',
            ),
          ),
          const SizedBox(height: 28),
          Container(
            padding: const EdgeInsets.all(12),
            decoration: BoxDecoration(
              color: Colors.white.withValues(alpha: 0.08),
              borderRadius: BorderRadius.circular(12),
            ),
            child: Text(
              context.s(
                'Demo sürümü · Ödeme kanalı bağlı değil; tahsilatlar manuel kaydedilir.',
                'Demo edition · No payment channel is connected; collections are recorded manually.',
              ),
              style: theme.textTheme.bodySmall?.copyWith(
                color: Colors.white.withValues(alpha: 0.72),
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _IntroPoint extends StatelessWidget {
  const _IntroPoint({
    required this.icon,
    required this.title,
    required this.detail,
  });

  final IconData icon;
  final String title;
  final String detail;

  @override
  Widget build(BuildContext context) {
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        Container(
          width: 32,
          height: 32,
          decoration: BoxDecoration(
            color: Colors.white.withValues(alpha: 0.12),
            borderRadius: BorderRadius.circular(9),
          ),
          child: Icon(icon, size: 17, color: Colors.white),
        ),
        const SizedBox(width: 12),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Text(
                title,
                style: const TextStyle(
                  color: Colors.white,
                  fontWeight: FontWeight.w700,
                  fontSize: 14,
                ),
              ),
              const SizedBox(height: 2),
              Text(
                detail,
                style: TextStyle(
                  color: Colors.white.withValues(alpha: 0.74),
                  fontSize: 12.5,
                  height: 1.35,
                ),
              ),
            ],
          ),
        ),
      ],
    );
  }
}
