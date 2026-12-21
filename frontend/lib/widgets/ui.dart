import 'package:material_ui/material_ui.dart';

import '../core/api_exception.dart';
import '../core/formatting.dart';
import '../core/l10n.dart';
import '../state/app_controller.dart';
import '../theme/app_theme.dart';

class PageHeader extends StatelessWidget {
  const PageHeader({
    super.key,
    required this.eyebrow,
    required this.title,
    required this.description,
    this.trailing,
  });

  final String eyebrow;
  final String title;
  final String description;
  final Widget? trailing;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final content = Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        Text(
          eyebrow.toUpperCase(),
          style: theme.textTheme.labelSmall?.copyWith(
            color: AppColors.brand,
            fontWeight: FontWeight.w700,
            letterSpacing: 1.2,
          ),
        ),
        const SizedBox(height: 6),
        Text(title, style: theme.textTheme.headlineMedium),
        const SizedBox(height: 6),
        ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 760),
          child: Text(
            description,
            style: theme.textTheme.bodyMedium?.copyWith(color: AppColors.muted),
          ),
        ),
      ],
    );
    if (trailing == null) return content;
    return LayoutBuilder(
      builder: (context, constraints) {
        if (constraints.maxWidth < 720) {
          return Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[content, const SizedBox(height: 12), trailing!],
          );
        }
        return Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            Expanded(child: content),
            const SizedBox(width: 16),
            trailing!,
          ],
        );
      },
    );
  }
}

class SectionCard extends StatelessWidget {
  const SectionCard({
    super.key,
    this.title,
    this.subtitle,
    this.trailing,
    required this.child,
    this.padding = const EdgeInsets.all(20),
  });

  final String? title;
  final String? subtitle;
  final Widget? trailing;
  final Widget child;
  final EdgeInsetsGeometry padding;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final hasHeader = title != null || subtitle != null || trailing != null;
    return Card(
      child: Padding(
        padding: padding,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            if (hasHeader) ...<Widget>[
              Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: <Widget>[
                        if (title != null)
                          Text(title!, style: theme.textTheme.titleMedium),
                        if (subtitle != null) ...<Widget>[
                          const SizedBox(height: 3),
                          Text(subtitle!, style: theme.textTheme.bodySmall),
                        ],
                      ],
                    ),
                  ),
                  if (trailing != null) ...<Widget>[
                    const SizedBox(width: 12),
                    trailing!,
                  ],
                ],
              ),
              const SizedBox(height: 14),
              const Divider(),
              const SizedBox(height: 16),
            ],
            child,
          ],
        ),
      ),
    );
  }
}

class StatusChip extends StatelessWidget {
  const StatusChip({super.key, required this.label, this.display});

  final String label;
  final String? display;

  @override
  Widget build(BuildContext context) {
    final text = display ?? enumLabel(label);
    final tone = _toneFor(label);
    final (Color background, Color foreground) = switch (tone) {
      _ChipTone.success => (AppColors.greenSoft, AppColors.green),
      _ChipTone.warning => (AppColors.amberSoft, AppColors.amber),
      _ChipTone.danger => (AppColors.redSoft, AppColors.red),
      _ChipTone.info => (AppColors.blueSoft, AppColors.blue),
      _ChipTone.neutral => (const Color(0xFFEFEEE9), AppColors.muted),
    };
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 4),
      decoration: BoxDecoration(
        color: background,
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(
        text,
        style: TextStyle(
          color: foreground,
          fontSize: 11.5,
          fontWeight: FontWeight.w700,
          letterSpacing: 0.2,
        ),
      ),
    );
  }
}

enum _ChipTone { neutral, success, warning, danger, info }

_ChipTone _toneFor(String label) {
  final value = label.toUpperCase();
  bool has(List<String> needles) => needles.any(value.contains);
  if (has(<String>[
    'FAILED',
    'DEFAULT',
    'DELINQUENT',
    'ENFORCED',
    'LIQUIDATED',
    'OVERDUE',
    'CANCELLED',
    'ERROR',
    'BLOCKED',
  ])) {
    return _ChipTone.danger;
  }
  if (has(<String>[
    'PARTIALLY',
    'PENDING',
    'DRAFT',
    'SCHEDULED',
    'RESCHEDULED',
    'AVAILABLE',
    'ON HOLD',
    'NOTICE',
    'RESTRUCTURED',
    'SETTLING',
    'REQUESTED',
    'RUNNING',
    'SUSPENDED',
    'PLANNED',
    'UNSPECIFIED',
  ])) {
    return _ChipTone.warning;
  }
  if (has(<String>[
    'ACTIVE',
    'DELIVERED',
    'COMPLETED',
    'SETTLED',
    'REPAID',
    'PLEDGED',
    'PAID',
    'BALANCED',
    'PUBLISHED',
    'APPROVED',
    'RELEASED',
    'DONE',
  ])) {
    return _ChipTone.success;
  }
  if (has(<String>['TRANSFERRED', 'SUPERSEDED', 'FUNDED', 'HYBRID', 'OPEN'])) {
    return _ChipTone.info;
  }
  return _ChipTone.neutral;
}

class CodeBadge extends StatelessWidget {
  const CodeBadge({
    super.key,
    required this.value,
    this.label,
    this.copyable = false,
    this.copyLabel = 'Değer',
    this.copyValue,
    this.mono = true,
  });

  final String value;
  final String? label;
  final bool copyable;
  final String copyLabel;
  final String? copyValue;
  final bool mono;

  @override
  Widget build(BuildContext context) {
    final text = value.trim().isEmpty ? '—' : value.trim();
    return Container(
      padding: const EdgeInsets.fromLTRB(10, 6, 6, 6),
      decoration: BoxDecoration(
        color: const Color(0xFFF7F5F0),
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: AppColors.border),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          Flexible(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                if (label != null)
                  Text(
                    label!.toUpperCase(),
                    style: const TextStyle(
                      fontSize: 9.5,
                      fontWeight: FontWeight.w700,
                      letterSpacing: 0.8,
                      color: AppColors.muted,
                    ),
                  ),
                Text(
                  text,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    fontFamily: mono ? 'monospace' : null,
                    fontSize: mono ? 12 : 13,
                    fontWeight: FontWeight.w600,
                    color: AppColors.ink,
                  ),
                ),
              ],
            ),
          ),
          if (copyable)
            IconButton(
              tooltip: '$copyLabel kopyala',
              visualDensity: VisualDensity.compact,
              iconSize: 16,
              padding: EdgeInsets.zero,
              constraints: const BoxConstraints(minWidth: 30, minHeight: 30),
              onPressed: () => copyWithFeedback(
                context,
                copyValue ?? text,
                label: copyLabel,
              ),
              icon: const Icon(Icons.copy_rounded),
            )
          else
            const SizedBox(width: 4),
        ],
      ),
    );
  }
}

class ReasonRow extends StatelessWidget {
  const ReasonRow({
    super.key,
    required this.reasonCode,
    this.policyVersion = '',
  });

  final String reasonCode;
  final String policyVersion;

  @override
  Widget build(BuildContext context) {
    final raw = formatReason(reasonCode);
    return Wrap(
      spacing: 8,
      runSpacing: 8,
      children: <Widget>[
        CodeBadge(
          label: 'Karar nedeni',
          value: reasonLabel(reasonCode),
          copyable: reasonCode.trim().isNotEmpty,
          copyLabel: 'Karar kodu',
          copyValue: raw,
          mono: false,
        ),
        if (reasonCode.trim().isNotEmpty)
          CodeBadge(
            label: 'API kodu',
            value: raw,
            copyable: true,
            copyLabel: 'Karar kodu',
            mono: true,
          ),
        if (policyVersion.trim().isNotEmpty)
          CodeBadge(
            label: 'Politika',
            value: policyVersion.trim(),
            copyable: true,
            copyLabel: 'Politika sürümü',
            mono: false,
          ),
      ],
    );
  }
}

class InlineBanner extends StatelessWidget {
  const InlineBanner({
    super.key,
    required this.message,
    this.icon = Icons.info_outline_rounded,
    this.tone = BannerTone.info,
  });

  final String message;
  final IconData icon;
  final BannerTone tone;

  @override
  Widget build(BuildContext context) {
    final (Color background, Color foreground) = switch (tone) {
      BannerTone.info => (AppColors.blueSoft, AppColors.blue),
      BannerTone.warning => (AppColors.amberSoft, AppColors.amber),
      BannerTone.success => (AppColors.greenSoft, AppColors.green),
      BannerTone.danger => (AppColors.redSoft, AppColors.red),
    };
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
      decoration: BoxDecoration(
        color: background,
        borderRadius: BorderRadius.circular(10),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Icon(icon, size: 18, color: foreground),
          const SizedBox(width: 8),
          Expanded(
            child: Text(
              message,
              style: TextStyle(
                color: foreground,
                fontSize: 12.5,
                fontWeight: FontWeight.w600,
                height: 1.35,
              ),
            ),
          ),
        ],
      ),
    );
  }
}

enum BannerTone { info, warning, success, danger }

class ApiErrorPanel extends StatelessWidget {
  const ApiErrorPanel({super.key, required this.error, this.onRetry});

  final Object error;
  final VoidCallback? onRetry;

  @override
  Widget build(BuildContext context) {
    final apiError = error is ApiException ? error as ApiException : null;
    final title = apiError == null
        ? 'İstek tamamlanamadı'
        : reasonLabel(apiError.reasonCode ?? apiError.code);
    final rawCode = apiError?.title;
    final message = apiError?.message ?? error.toString();
    final violations = apiError?.fieldViolations ?? const <FieldViolation>[];
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: AppColors.redSoft,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: const Color(0xFFEBC4BF)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              const Icon(
                Icons.error_outline_rounded,
                size: 20,
                color: AppColors.red,
              ),
              const SizedBox(width: 8),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    SelectableText(
                      title,
                      style: const TextStyle(
                        color: AppColors.red,
                        fontWeight: FontWeight.w700,
                        fontSize: 13.5,
                      ),
                    ),
                    if (rawCode != null && rawCode.isNotEmpty) ...<Widget>[
                      const SizedBox(height: 2),
                      SelectableText(
                        rawCode,
                        style: const TextStyle(
                          color: AppColors.red,
                          fontSize: 11,
                          fontFamily: 'monospace',
                        ),
                      ),
                    ],
                    const SizedBox(height: 4),
                    SelectableText(
                      message,
                      style: const TextStyle(
                        color: AppColors.ink,
                        fontSize: 13,
                        height: 1.35,
                      ),
                    ),
                  ],
                ),
              ),
              if (onRetry != null)
                TextButton(
                  onPressed: onRetry,
                  child: const Text('Tekrar dene'),
                ),
            ],
          ),
          if (violations.isNotEmpty) ...<Widget>[
            const SizedBox(height: 10),
            for (final violation in violations)
              Padding(
                padding: const EdgeInsets.only(bottom: 4),
                child: Text(
                  '${violation.field}: ${violation.description}',
                  style: const TextStyle(fontSize: 12, color: AppColors.red),
                ),
              ),
          ],
          if (apiError?.requestId != null ||
              apiError?.idempotencyKey != null) ...<Widget>[
            const SizedBox(height: 8),
            Wrap(
              spacing: 12,
              runSpacing: 4,
              children: <Widget>[
                if (apiError?.requestId != null)
                  Text('request_id: ${apiError!.requestId}', style: _metaStyle),
                if (apiError?.idempotencyKey != null)
                  Text(
                    'idempotency_key: ${apiError!.idempotencyKey}',
                    style: _metaStyle,
                  ),
              ],
            ),
          ],
        ],
      ),
    );
  }

  static const TextStyle _metaStyle = TextStyle(
    fontSize: 11,
    color: AppColors.muted,
    fontFamily: 'monospace',
  );
}

class EmptyState extends StatelessWidget {
  const EmptyState({
    super.key,
    required this.icon,
    required this.title,
    required this.message,
    this.action,
  });

  final IconData icon;
  final String title;
  final String message;
  final Widget? action;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 28),
      decoration: BoxDecoration(
        color: const Color(0xFFFAF9F5),
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: AppColors.border),
      ),
      child: Column(
        children: <Widget>[
          Container(
            width: 44,
            height: 44,
            decoration: const BoxDecoration(
              color: AppColors.brandSoft,
              shape: BoxShape.circle,
            ),
            child: Icon(icon, color: AppColors.brand, size: 22),
          ),
          const SizedBox(height: 12),
          Text(
            title,
            style: theme.textTheme.titleMedium,
            textAlign: TextAlign.center,
          ),
          const SizedBox(height: 4),
          ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 520),
            child: Text(
              message,
              style: theme.textTheme.bodySmall,
              textAlign: TextAlign.center,
            ),
          ),
          if (action != null) ...<Widget>[const SizedBox(height: 14), action!],
        ],
      ),
    );
  }
}

class InfoEntry {
  const InfoEntry(this.label, this.value);

  const InfoEntry.widget(this.label, Widget widget) : value = widget;

  final String label;
  final Object value;

  Widget get widget => value is Widget ? value as Widget : Text('$value');
}

class InfoGrid extends StatelessWidget {
  const InfoGrid({super.key, required this.entries, this.minItemWidth = 190});

  final List<InfoEntry> entries;
  final double minItemWidth;

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(
      builder: (context, constraints) {
        final width = constraints.maxWidth;
        final columns = width >= minItemWidth * 3 + 32
            ? 3
            : width >= minItemWidth * 2 + 16
            ? 2
            : 1;
        const spacing = 16.0;
        final itemWidth = (width - spacing * (columns - 1)) / columns;
        return Wrap(
          spacing: spacing,
          runSpacing: 14,
          children: <Widget>[
            for (final entry in entries)
              SizedBox(
                width: itemWidth,
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    Text(
                      entry.label.toUpperCase(),
                      style: const TextStyle(
                        fontSize: 10,
                        fontWeight: FontWeight.w700,
                        letterSpacing: 0.8,
                        color: AppColors.muted,
                      ),
                    ),
                    const SizedBox(height: 4),
                    DefaultTextStyle.merge(
                      style: const TextStyle(
                        fontSize: 13.5,
                        fontWeight: FontWeight.w600,
                        color: AppColors.ink,
                      ),
                      child: entry.widget,
                    ),
                  ],
                ),
              ),
          ],
        );
      },
    );
  }
}

class BusyLabel extends StatelessWidget {
  const BusyLabel({super.key, required this.label});

  final String label;

  @override
  Widget build(BuildContext context) {
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: <Widget>[
        const SizedBox(
          width: 14,
          height: 14,
          child: CircularProgressIndicator(strokeWidth: 2),
        ),
        const SizedBox(width: 8),
        Text(label),
      ],
    );
  }
}

class InlineSpinner extends StatelessWidget {
  const InlineSpinner({super.key, this.size = 18});

  final double size;

  @override
  Widget build(BuildContext context) {
    return SizedBox(
      width: size,
      height: size,
      child: const CircularProgressIndicator(strokeWidth: 2),
    );
  }
}

/// One selectable option for [SelectField].
class SelectOption<T> {
  const SelectOption({required this.value, required this.label});

  final T value;
  final String label;
}

/// Dynamic single-choice field backed by a live list of options.
///
/// The widget rebuilds its inner form field whenever the selected value or
/// option count changes so the dropdown always reflects freshly loaded API
/// data without relying on stale form state.
class SelectField<T> extends StatelessWidget {
  const SelectField({
    super.key,
    required this.label,
    required this.value,
    required this.options,
    required this.onChanged,
    this.enabled = true,
    this.hint,
    this.helperText,
    this.prefixIcon,
  });

  final String label;
  final T? value;
  final List<SelectOption<T>> options;
  final ValueChanged<T?>? onChanged;
  final bool enabled;
  final String? hint;
  final String? helperText;
  final Widget? prefixIcon;

  @override
  Widget build(BuildContext context) {
    final hasValue =
        value != null && options.any((item) => item.value == value);
    final signature = <Object?>[
      label,
      hasValue ? value : null,
      options.length,
      options.isEmpty ? '' : options.map((item) => '${item.value}').join(','),
    ].join('|');
    return DropdownButtonFormField<T>(
      key: ValueKey<String>(signature),
      isExpanded: true,
      initialValue: hasValue ? value : null,
      decoration: InputDecoration(
        labelText: label,
        helperText: helperText,
        prefixIcon: prefixIcon,
        hintText: hint,
      ),
      hint: hint == null ? null : Text(hint!, overflow: TextOverflow.ellipsis),
      items: <DropdownMenuItem<T>>[
        for (final option in options)
          DropdownMenuItem<T>(
            value: option.value,
            child: Text(option.label, overflow: TextOverflow.ellipsis),
          ),
      ],
      onChanged: enabled ? onChanged : null,
    );
  }
}

/// Compact language selector persisted by [AppController].
class LanguageMenuButton extends StatelessWidget {
  const LanguageMenuButton({super.key, required this.controller});

  final AppController controller;

  @override
  Widget build(BuildContext context) {
    final code = controller.languageCode;
    return PopupMenuButton<String>(
      tooltip: context.s('Dili değiştir', 'Change language'),
      onSelected: controller.setLanguage,
      itemBuilder: (context) => <PopupMenuEntry<String>>[
        PopupMenuItem<String>(
          value: 'tr',
          child: Row(
            children: <Widget>[
              Icon(
                code == 'tr'
                    ? Icons.check_circle_rounded
                    : Icons.circle_outlined,
                size: 18,
              ),
              const SizedBox(width: 8),
              const Text('Türkçe'),
            ],
          ),
        ),
        PopupMenuItem<String>(
          value: 'en',
          child: Row(
            children: <Widget>[
              Icon(
                code == 'en'
                    ? Icons.check_circle_rounded
                    : Icons.circle_outlined,
                size: 18,
              ),
              const SizedBox(width: 8),
              const Text('English'),
            ],
          ),
        ),
      ],
      child: Container(
        height: 34,
        padding: const EdgeInsets.symmetric(horizontal: 10),
        decoration: BoxDecoration(
          border: Border.all(color: AppColors.border),
          borderRadius: BorderRadius.circular(9),
          color: Colors.white,
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            const Icon(Icons.translate_rounded, size: 16),
            const SizedBox(width: 5),
            Text(
              code == 'en' ? 'EN' : 'TR',
              style: const TextStyle(fontWeight: FontWeight.w700, fontSize: 12),
            ),
          ],
        ),
      ),
    );
  }
}
