import 'package:material_ui/material_ui.dart';

import '../core/jwt.dart';
import '../state/app_controller.dart';
import '../theme/app_theme.dart';
import '../widgets/ui.dart';

/// First-run screen for choosing the API URL and providing a bearer token when
/// the server requires JWT authentication.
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

  @override
  void initState() {
    super.initState();
    _urlController = TextEditingController(text: widget.controller.baseUrl);
    _tokenController = TextEditingController();
    _previewRole = widget.controller.previewRole;
  }

  @override
  void dispose() {
    _urlController.dispose();
    _tokenController.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    await widget.controller.connect(
      baseUrl: _urlController.text,
      token: _tokenController.text,
      previewRole: _previewRole,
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
                    final intro = _IntroPanel(theme: theme);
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
    final connecting = controller.isConnecting;
    final error = controller.connectionError;
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(28),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            Text('Connect to the API', style: theme.textTheme.headlineSmall),
            const SizedBox(height: 6),
            Text(
              'Use a running Tranche Gateway. In local development the default URL is '
              'http://localhost:8080 and auth is disabled.',
              style: theme.textTheme.bodySmall,
            ),
            const SizedBox(height: 22),
            TextField(
              controller: _urlController,
              enabled: !connecting,
              keyboardType: TextInputType.url,
              autocorrect: false,
              decoration: const InputDecoration(
                labelText: 'API base URL',
                hintText: 'http://localhost:8080',
                prefixIcon: Icon(Icons.link_rounded, size: 18),
              ),
              onSubmitted: (_) => _submit(),
            ),
            const SizedBox(height: 14),
            TextField(
              controller: _tokenController,
              enabled: !connecting,
              obscureText: true,
              autocorrect: false,
              decoration: const InputDecoration(
                labelText: 'Bearer token (only for JWT auth)',
                hintText: 'Paste an OIDC or JWT access token',
                prefixIcon: Icon(Icons.key_rounded, size: 18),
                helperText:
                    'Leave empty when the server runs with auth disabled.',
              ),
              onSubmitted: (_) => _submit(),
            ),
            const SizedBox(height: 16),
            DropdownButtonFormField<Role>(
              isExpanded: true,
              initialValue: _previewRole,
              decoration: const InputDecoration(
                labelText: 'Local preview role',
                prefixIcon: Icon(Icons.badge_outlined, size: 18),
                helperText: 'Used only when the API runs with auth disabled.',
              ),
              items: Role.values
                  .map(
                    (role) => DropdownMenuItem<Role>(
                      value: role,
                      child: Text(
                        '${role.label[0].toUpperCase()}${role.label.substring(1)}',
                      ),
                    ),
                  )
                  .toList(growable: false),
              onChanged: connecting
                  ? null
                  : (value) {
                      if (value != null) setState(() => _previewRole = value);
                    },
            ),
            if (error != null) ...<Widget>[
              const SizedBox(height: 16),
              InlineBanner(
                icon: Icons.error_outline_rounded,
                tone: BannerTone.danger,
                message: error,
              ),
            ],
            const SizedBox(height: 20),
            SizedBox(
              width: double.infinity,
              child: FilledButton.icon(
                onPressed: connecting ? null : _submit,
                icon: connecting
                    ? const InlineSpinner(size: 16)
                    : const Icon(Icons.arrow_forward_rounded, size: 18),
                label: Text(connecting ? 'Connecting…' : 'Connect'),
              ),
            ),
            const SizedBox(height: 14),
            Text(
              'The web client calls the REST Gateway. The API must allow this origin through '
              'TRANCHE_CORS_ORIGINS; localhost:3000 is allowed by default.',
              style: theme.textTheme.bodySmall,
            ),
          ],
        ),
      ),
    );
  }
}

class _IntroPanel extends StatelessWidget {
  const _IntroPanel({required this.theme});

  final ThemeData theme;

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
            ],
          ),
          const SizedBox(height: 34),
          Text(
            'Savings pool operations, made visible.',
            style: theme.textTheme.headlineMedium?.copyWith(
              color: Colors.white,
              height: 1.12,
            ),
          ),
          const SizedBox(height: 12),
          Text(
            'One workspace for participants, operators, and demo simulations on top of the same '
            'ledger-backed Tranche API.',
            style: theme.textTheme.bodyMedium?.copyWith(
              color: Colors.white.withValues(alpha: 0.82),
              height: 1.5,
            ),
          ),
          const SizedBox(height: 28),
          const _IntroPoint(
            icon: Icons.person_outline_rounded,
            title: 'Member',
            detail: 'Quota, schedule, payment status, and early-exit requests.',
          ),
          const SizedBox(height: 14),
          const _IntroPoint(
            icon: Icons.tune_rounded,
            title: 'Operator',
            detail: 'Pools, quotas, liquidity waterfall, collateral, defaults, and ledger lookups.',
          ),
          const SizedBox(height: 14),
          const _IntroPoint(
            icon: Icons.science_outlined,
            title: 'Simulation',
            detail: 'Virtual clock, sim runs, and invariant reports when demo mode is on.',
          ),
          const SizedBox(height: 28),
          Container(
            padding: const EdgeInsets.all(12),
            decoration: BoxDecoration(
              color: Colors.white.withValues(alpha: 0.08),
              borderRadius: BorderRadius.circular(12),
            ),
            child: Text(
              'Web preview · API docs live at /docs on your Tranche server.',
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
