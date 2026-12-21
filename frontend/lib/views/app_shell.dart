import 'package:material_ui/material_ui.dart';

import '../core/jwt.dart';
import '../core/l10n.dart';
import '../core/session_store.dart';
import '../state/app_controller.dart';
import '../theme/app_theme.dart';
import '../widgets/ui.dart';
import 'app_section.dart';
import 'member_view.dart';
import 'operator_view.dart';
import 'overview_view.dart';
import 'simulation_view.dart';

class AppShell extends StatefulWidget {
  const AppShell({super.key, required this.controller});

  final AppController controller;

  @override
  State<AppShell> createState() => _AppShellState();
}

class _AppShellState extends State<AppShell> {
  AppSection _selected = AppSection.overview;
  int _operatorTab = 0;
  Key _operatorKey = UniqueKey();

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) widget.controller.refreshLists();
    });
  }

  void _navigate(AppSection section, {int? operatorTab}) {
    setState(() {
      _selected = section;
      if (operatorTab != null) {
        _operatorTab = operatorTab;
        _operatorKey = UniqueKey();
      }
    });
  }

  Future<void> _openConnectionDialog() async {
    widget.controller.clearConnectionError();
    await showDialog<void>(
      context: context,
      builder: (context) => _ConnectionDialog(controller: widget.controller),
    );
    if (mounted && widget.controller.connected) {
      await widget.controller.refreshLists();
    }
  }

  List<AppSection> _availableSections(AppController controller) {
    return <AppSection>[
      AppSection.overview,
      AppSection.member,
      AppSection.operator,
      if (controller.demoMode) AppSection.simulation,
    ];
  }

  Widget _pageFor(AppController controller, AppSection section) {
    return switch (section) {
      AppSection.overview => OverviewView(
        controller: controller,
        onNavigate: _navigate,
      ),
      AppSection.member => MemberView(controller: controller),
      AppSection.operator => OperatorView(
        key: _operatorKey,
        controller: controller,
        initialTab: _operatorTab,
      ),
      AppSection.simulation => SimulationView(controller: controller),
    };
  }

  String _titleFor(AppSection section) {
    return switch (section) {
      AppSection.overview => 'Genel Bakış',
      AppSection.member => 'Katılımcı',
      AppSection.operator => 'Operatör',
      AppSection.simulation => 'Simülasyon',
    };
  }

  String _captionFor(AppSection section) {
    return switch (section) {
      AppSection.overview => 'Ürünü gör ve dene',
      AppSection.member => 'Kota ve erken çıkış',
      AppSection.operator => 'Havuz, likidite, teminat',
      AppSection.simulation => 'Saat ve simülasyon',
    };
  }

  IconData _iconFor(AppSection section) {
    return switch (section) {
      AppSection.overview => Icons.space_dashboard_outlined,
      AppSection.member => Icons.person_outline_rounded,
      AppSection.operator => Icons.tune_rounded,
      AppSection.simulation => Icons.science_outlined,
    };
  }

  Role _requiredRoleFor(AppSection section) {
    return section == AppSection.member || section == AppSection.overview
        ? Role.member
        : Role.operator;
  }

  @override
  Widget build(BuildContext context) {
    final controller = widget.controller;
    final available = _availableSections(controller);
    var selected = _selected;
    if (!available.contains(selected)) {
      selected = AppSection.overview;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) setState(() => _selected = AppSection.overview);
      });
    }
    return Scaffold(
      body: Column(
        children: <Widget>[
          _TopBar(
            controller: controller,
            onOpenConnection: _openConnectionDialog,
          ),
          const Divider(height: 1),
          Expanded(
            child: LayoutBuilder(
              builder: (context, constraints) {
                final wide = constraints.maxWidth >= 980;
                final content = SingleChildScrollView(
                  padding: EdgeInsets.fromLTRB(
                    wide ? 32 : 20,
                    26,
                    wide ? 32 : 20,
                    40,
                  ),
                  child: Align(
                    alignment: Alignment.topLeft,
                    child: ConstrainedBox(
                      constraints: const BoxConstraints(maxWidth: 1320),
                      child: _pageFor(controller, selected),
                    ),
                  ),
                );
                if (wide) {
                  return Row(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: <Widget>[
                      _SideNav(
                        controller: controller,
                        sections: available,
                        selected: selected,
                        titleFor: _titleFor,
                        captionFor: _captionFor,
                        iconFor: _iconFor,
                        requiredRoleFor: _requiredRoleFor,
                        onSelect: _navigate,
                      ),
                      const VerticalDivider(width: 1),
                      Expanded(child: content),
                    ],
                  );
                }
                return Column(
                  children: <Widget>[
                    _HorizontalNav(
                      controller: controller,
                      sections: available,
                      selected: selected,
                      titleFor: _titleFor,
                      iconFor: _iconFor,
                      requiredRoleFor: _requiredRoleFor,
                      onSelect: _navigate,
                    ),
                    const Divider(height: 1),
                    Expanded(child: content),
                  ],
                );
              },
            ),
          ),
        ],
      ),
    );
  }
}

class _TopBar extends StatelessWidget {
  const _TopBar({required this.controller, required this.onOpenConnection});

  final AppController controller;
  final VoidCallback onOpenConnection;

  @override
  Widget build(BuildContext context) {
    final config = controller.config;
    final role = controller.effectiveRole;
    final host =
        Uri.tryParse(controller.baseUrl)?.authority ?? controller.baseUrl;
    final authText = config?.authJwt == true ? 'JWT yetkisi' : 'yerel mod';
    final actions = <Widget>[
      _StatusPill(
        icon: Icons.circle,
        iconColor: AppColors.green,
        text: host,
        tooltip: controller.baseUrl,
      ),
      _StatusPill(
        icon: Icons.shield_outlined,
        text: authText,
        tooltip: 'TRANCHE_AUTH_MODE',
      ),
      if (controller.demoMode)
        const _StatusPill(
          icon: Icons.science_outlined,
          text: 'demo açık',
          tone: _PillTone.warning,
          tooltip: 'TRANCHE_DEMO_MODE açık',
        ),
      if (controller.authDisabled)
        PopupMenuButton<Role>(
          tooltip: 'Önizleme rolünü değiştir',
          onSelected: controller.setPreviewRole,
          itemBuilder: (context) => Role.values
              .map(
                (item) => PopupMenuItem<Role>(
                  value: item,
                  child: Row(
                    children: <Widget>[
                      Icon(
                        item == role
                            ? Icons.check_circle_rounded
                            : Icons.circle_outlined,
                        size: 18,
                      ),
                      const SizedBox(width: 8),
                      Text('${roleTitle(item)} olarak önizle'),
                    ],
                  ),
                ),
              )
              .toList(growable: false),
          child: _StatusPill(
            icon: Icons.badge_outlined,
            text: 'önizleme: ${roleLabel(role)}',
            trailing: const Icon(Icons.expand_more_rounded, size: 16),
            tooltip: 'Yerel önizleme rolü (yetki kapalı)',
          ),
        )
      else
        _StatusPill(
          icon: Icons.badge_outlined,
          text: '${roleLabel(role)} · ${controller.subject ?? 'token'}',
          tooltip: 'JWT içindeki rol: ${roleLabel(role)}',
        ),
      LanguageMenuButton(controller: controller),
      OutlinedButton.icon(
        onPressed: onOpenConnection,
        style: OutlinedButton.styleFrom(
          minimumSize: const Size(0, 34),
          padding: const EdgeInsets.symmetric(horizontal: 10),
          visualDensity: VisualDensity.compact,
          textStyle: const TextStyle(fontWeight: FontWeight.w600, fontSize: 12),
        ),
        icon: const Icon(Icons.settings_ethernet_rounded, size: 16),
        label: const Text('Bağlantı'),
      ),
    ];
    return Container(
      color: Colors.white,
      padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 10),
      child: Row(
        children: <Widget>[
          Container(
            width: 34,
            height: 34,
            decoration: BoxDecoration(
              gradient: const LinearGradient(
                colors: <Color>[AppColors.brandDark, AppColors.brand],
              ),
              borderRadius: BorderRadius.circular(10),
            ),
            alignment: Alignment.center,
            child: const Text(
              'T',
              style: TextStyle(
                color: Colors.white,
                fontWeight: FontWeight.w800,
                fontSize: 18,
              ),
            ),
          ),
          const SizedBox(width: 10),
          const Text(
            'tranche',
            style: TextStyle(
              fontSize: 19,
              fontWeight: FontWeight.w700,
              letterSpacing: -0.4,
            ),
          ),
          const SizedBox(width: 8),
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
            decoration: BoxDecoration(
              color: AppColors.brandSoft,
              borderRadius: BorderRadius.circular(6),
            ),
            child: const Text(
              'WEB',
              style: TextStyle(
                color: AppColors.brand,
                fontSize: 10,
                fontWeight: FontWeight.w800,
                letterSpacing: 0.8,
              ),
            ),
          ),
          const SizedBox(width: 16),
          Expanded(
            child: Wrap(
              alignment: WrapAlignment.end,
              crossAxisAlignment: WrapCrossAlignment.center,
              spacing: 6,
              runSpacing: 6,
              children: actions,
            ),
          ),
        ],
      ),
    );
  }
}

enum _PillTone { neutral, warning, success }

class _StatusPill extends StatelessWidget {
  const _StatusPill({
    required this.icon,
    required this.text,
    this.iconColor,
    this.tone = _PillTone.neutral,
    this.trailing,
    this.tooltip,
  });

  final IconData icon;
  final String text;
  final Color? iconColor;
  final _PillTone tone;
  final Widget? trailing;
  final String? tooltip;

  @override
  Widget build(BuildContext context) {
    final (Color background, Color foreground) = switch (tone) {
      _PillTone.warning => (AppColors.amberSoft, AppColors.amber),
      _PillTone.success => (AppColors.greenSoft, AppColors.green),
      _PillTone.neutral => (const Color(0xFFF5F3EE), AppColors.ink),
    };
    final pill = Container(
      constraints: const BoxConstraints(maxWidth: 280),
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 5),
      decoration: BoxDecoration(
        color: background,
        borderRadius: BorderRadius.circular(999),
        border: Border.all(color: AppColors.border),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          Icon(icon, size: 12, color: iconColor ?? foreground),
          const SizedBox(width: 5),
          Flexible(
            child: Text(
              text,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                color: foreground,
                fontSize: 11.5,
                fontWeight: FontWeight.w600,
              ),
            ),
          ),
          if (trailing != null) ...<Widget>[
            const SizedBox(width: 2),
            trailing!,
          ],
        ],
      ),
    );
    return tooltip == null ? pill : Tooltip(message: tooltip!, child: pill);
  }
}

class _SideNav extends StatelessWidget {
  const _SideNav({
    required this.controller,
    required this.sections,
    required this.selected,
    required this.titleFor,
    required this.captionFor,
    required this.iconFor,
    required this.requiredRoleFor,
    required this.onSelect,
  });

  final AppController controller;
  final List<AppSection> sections;
  final AppSection selected;
  final String Function(AppSection) titleFor;
  final String Function(AppSection) captionFor;
  final IconData Function(AppSection) iconFor;
  final Role Function(AppSection) requiredRoleFor;
  final ValueChanged<AppSection> onSelect;

  @override
  Widget build(BuildContext context) {
    return Container(
      width: 236,
      color: Colors.white,
      padding: const EdgeInsets.fromLTRB(14, 20, 14, 16),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          const Padding(
            padding: EdgeInsets.symmetric(horizontal: 8),
            child: Text(
              'ÇALIŞMA ALANI',
              style: TextStyle(
                color: AppColors.muted,
                fontSize: 10.5,
                fontWeight: FontWeight.w700,
                letterSpacing: 1.1,
              ),
            ),
          ),
          const SizedBox(height: 10),
          for (final section in sections) ...<Widget>[
            _SideNavItem(
              title: titleFor(section),
              caption: captionFor(section),
              icon: iconFor(section),
              selected: section == selected,
              locked: !controller.allows(requiredRoleFor(section)),
              onTap: () => onSelect(section),
            ),
            const SizedBox(height: 4),
          ],
          const Spacer(),
          if (!controller.demoMode)
            const Padding(
              padding: EdgeInsets.only(bottom: 10),
              child: InlineBanner(
                icon: Icons.science_outlined,
                message: 'Demo kapalı olduğu için Simülasyon gizli.',
              ),
            ),
          Container(
            padding: const EdgeInsets.all(12),
            decoration: BoxDecoration(
              color: const Color(0xFFF8F6F1),
              borderRadius: BorderRadius.circular(12),
              border: Border.all(color: AppColors.border),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Text(
                  'Rol: ${roleLabel(controller.effectiveRole)}',
                  style: const TextStyle(
                    fontWeight: FontWeight.w700,
                    fontSize: 12,
                  ),
                ),
                const SizedBox(height: 3),
                Text(
                  controller.authJwt ? 'Rol bilgisi JWT token içinden okunur.' : 'Yetki kapalı. Üst çubuktaki önizleme menüsüyle rolleri deneyebilirsiniz.',
                  style: const TextStyle(
                    color: AppColors.muted,
                    fontSize: 11.5,
                    height: 1.35,
                  ),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

class _SideNavItem extends StatelessWidget {
  const _SideNavItem({
    required this.title,
    required this.caption,
    required this.icon,
    required this.selected,
    required this.locked,
    required this.onTap,
  });

  final String title;
  final String caption;
  final IconData icon;
  final bool selected;
  final bool locked;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final foreground = selected ? AppColors.brand : AppColors.ink;
    return Material(
      color: selected ? AppColors.brandSoft : Colors.transparent,
      borderRadius: BorderRadius.circular(12),
      child: InkWell(
        borderRadius: BorderRadius.circular(12),
        onTap: onTap,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 10),
          child: Row(
            children: <Widget>[
              Icon(icon, size: 20, color: foreground),
              const SizedBox(width: 10),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    Text(
                      title,
                      style: TextStyle(
                        fontWeight: FontWeight.w700,
                        fontSize: 13.5,
                        color: foreground,
                      ),
                    ),
                    const SizedBox(height: 1),
                    Text(
                      caption,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: const TextStyle(
                        fontSize: 11,
                        color: AppColors.muted,
                      ),
                    ),
                  ],
                ),
              ),
              if (locked)
                const Icon(
                  Icons.lock_outline_rounded,
                  size: 15,
                  color: AppColors.muted,
                ),
            ],
          ),
        ),
      ),
    );
  }
}

class _HorizontalNav extends StatelessWidget {
  const _HorizontalNav({
    required this.controller,
    required this.sections,
    required this.selected,
    required this.titleFor,
    required this.iconFor,
    required this.requiredRoleFor,
    required this.onSelect,
  });

  final AppController controller;
  final List<AppSection> sections;
  final AppSection selected;
  final String Function(AppSection) titleFor;
  final IconData Function(AppSection) iconFor;
  final Role Function(AppSection) requiredRoleFor;
  final ValueChanged<AppSection> onSelect;

  @override
  Widget build(BuildContext context) {
    return Container(
      color: Colors.white,
      width: double.infinity,
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
      child: SingleChildScrollView(
        scrollDirection: Axis.horizontal,
        child: Row(
          children: <Widget>[
            for (final section in sections) ...<Widget>[
              ChoiceChip(
                selected: section == selected,
                onSelected: (_) => onSelect(section),
                avatar: Icon(
                  controller.allows(requiredRoleFor(section))
                      ? iconFor(section)
                      : Icons.lock_outline_rounded,
                  size: 16,
                ),
                label: Text(titleFor(section)),
              ),
              const SizedBox(width: 8),
            ],
          ],
        ),
      ),
    );
  }
}

class _ConnectionDialog extends StatefulWidget {
  const _ConnectionDialog({required this.controller});

  final AppController controller;

  @override
  State<_ConnectionDialog> createState() => _ConnectionDialogState();
}

class _ConnectionDialogState extends State<_ConnectionDialog> {
  late final TextEditingController _urlController;
  late final TextEditingController _tokenController;
  late Role _previewRole;
  bool _submitting = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    _urlController = TextEditingController(text: widget.controller.baseUrl);
    _tokenController = TextEditingController(
      text: widget.controller.token ?? '',
    );
    _previewRole = widget.controller.previewRole;
  }

  @override
  void dispose() {
    _urlController.dispose();
    _tokenController.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    setState(() {
      _submitting = true;
      _error = null;
    });
    final ok = await widget.controller.connect(
      baseUrl: _urlController.text,
      token: _tokenController.text,
      previewRole: _previewRole,
    );
    if (!mounted) return;
    if (ok) {
      Navigator.of(context).pop();
      return;
    }
    setState(() {
      _submitting = false;
      _error = widget.controller.connectionError ?? 'Bağlantı kurulamadı.';
    });
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final controller = widget.controller;
    return AlertDialog(
      title: const Text('API bağlantısı'),
      content: SizedBox(
        width: 480,
        child: SingleChildScrollView(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              Text(
                'API adresini veya token bilgisini değiştirin. Tarayıcının bağlandığı adres sunucudaki TRANCHE_CORS_ORIGINS listesinde olmalıdır.',
                style: theme.textTheme.bodySmall,
              ),
              if (controller.config?.githubOAuthEnabled == true &&
                  controller.config?.authJwt == true) ...<Widget>[
                const SizedBox(height: 16),
                SizedBox(
                  width: double.infinity,
                  child: FilledButton.icon(
                    onPressed: _submitting
                        ? null
                        : () {
                            final loginPath =
                                controller.config!.githubLoginUrl.isEmpty
                                ? '/v1/auth/github/login'
                                : controller.config!.githubLoginUrl;
                            openExternalUrl('${controller.baseUrl}$loginPath');
                          },
                    icon: const Icon(Icons.login_rounded, size: 18),
                    label: Text(
                      context.s('GitHub ile giriş yap', 'Sign in with GitHub'),
                    ),
                  ),
                ),
                const SizedBox(height: 14),
              ],
              const SizedBox(height: 16),
              TextField(
                controller: _urlController,
                enabled: !_submitting,
                keyboardType: TextInputType.url,
                autocorrect: false,
                decoration: const InputDecoration(labelText: 'API adresi'),
                onSubmitted: (_) => _submit(),
              ),
              const SizedBox(height: 12),
              TextField(
                controller: _tokenController,
                enabled: !_submitting,
                obscureText: true,
                autocorrect: false,
                decoration: const InputDecoration(
                  labelText: 'Bearer token',
                  helperText:
                      'Yalnızca sunucu JWT yetkisi kullanıyorsa gerekir.',
                ),
                onSubmitted: (_) => _submit(),
              ),
              if (controller.authDisabled) ...<Widget>[
                const SizedBox(height: 12),
                DropdownButtonFormField<Role>(
                  isExpanded: true,
                  initialValue: _previewRole,
                  decoration: const InputDecoration(
                    labelText: 'Yerel önizleme rolü',
                  ),
                  items: Role.values
                      .map(
                        (role) => DropdownMenuItem<Role>(
                          value: role,
                          child: Text(roleTitle(role)),
                        ),
                      )
                      .toList(growable: false),
                  onChanged: _submitting
                      ? null
                      : (value) {
                          if (value != null) {
                            setState(() => _previewRole = value);
                          }
                        },
                ),
              ],
              if (_error != null) ...<Widget>[
                const SizedBox(height: 14),
                InlineBanner(
                  icon: Icons.error_outline_rounded,
                  tone: BannerTone.danger,
                  message: _error!,
                ),
              ],
            ],
          ),
        ),
      ),
      actions: <Widget>[
        if (controller.authJwt && controller.token != null)
          TextButton(
            onPressed: _submitting
                ? null
                : () {
                    controller.disconnect();
                    Navigator.of(context).pop();
                  },
            child: Text(context.s('Çıkış yap', 'Sign out')),
          ),
        TextButton(
          onPressed: _submitting ? null : () => Navigator.of(context).pop(),
          child: Text(context.s('Vazgeç', 'Cancel')),
        ),
        FilledButton(
          onPressed: _submitting ? null : _submit,
          child: _submitting
              ? BusyLabel(label: context.s('Bağlanıyor', 'Connecting'))
              : Text(context.s('Bağlan', 'Connect')),
        ),
      ],
    );
  }
}
