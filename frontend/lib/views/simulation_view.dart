import 'package:material_ui/material_ui.dart';

import '../core/api_exception.dart';
import '../core/formatting.dart';
import '../core/jwt.dart';
import '../core/models.dart';
import '../state/app_controller.dart';
import '../theme/app_theme.dart';
import '../widgets/role_gate.dart';
import '../widgets/ui.dart';

class SimulationView extends StatefulWidget {
  const SimulationView({super.key, required this.controller});

  final AppController controller;

  @override
  State<SimulationView> createState() => _SimulationViewState();
}

class _SimulationViewState extends State<SimulationView> {
  ClockInfo? _clock;
  bool _clockBusy = false;
  Object? _clockError;
  bool _advanceBusy = false;
  Object? _advanceError;

  final _runName = TextEditingController(text: 'Demo senaryosu');
  final _runSeed = TextEditingController(text: '42');
  final _runScenario = TextEditingController(text: 'regular');
  bool _createBusy = false;
  Object? _createError;
  late final TextEditingController _runLookup;
  bool _loadBusy = false;
  Object? _loadError;
  SimRunInfo? _run;
  bool _startBusy = false;
  bool _finishBusy = false;
  Object? _runActionError;
  String _finishStatus = 'SIM_RUN_STATUS_COMPLETED';
  final _report = TextEditingController(text: '{\n  "balanced": true\n}');

  @override
  void initState() {
    super.initState();
    _runLookup = TextEditingController(
      text: widget.controller.recentSimRuns.isEmpty
          ? ''
          : widget.controller.recentSimRuns.first.id,
    );
    _loadClock();
  }

  @override
  void dispose() {
    _runName.dispose();
    _runSeed.dispose();
    _runScenario.dispose();
    _runLookup.dispose();
    _report.dispose();
    super.dispose();
  }

  Future<void> _loadClock() async {
    final api = widget.controller.api;
    if (api == null) return;
    setState(() {
      _clockBusy = true;
      _clockError = null;
    });
    try {
      final clock = await api.getVirtualClock();
      if (!mounted) return;
      setState(() {
        _clockBusy = false;
        _clock = clock;
      });
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _clockBusy = false;
        _clockError = error;
      });
    }
  }

  Future<void> _advanceClock(Duration duration) async {
    final api = widget.controller.api;
    if (api == null) return;
    if (duration <= Duration.zero) {
      setState(
        () => _advanceError = const ApiException(
          statusCode: null,
          code: 'REQUEST_VALIDATION_FAILED',
          message: 'İlerletme süresi pozitif olmalıdır.',
        ),
      );
      return;
    }
    setState(() {
      _advanceBusy = true;
      _advanceError = null;
    });
    try {
      final clock = await api.advanceVirtualClock(duration);
      if (!mounted) return;
      setState(() {
        _advanceBusy = false;
        _clock = clock;
      });
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _advanceBusy = false;
        _advanceError = error;
      });
    }
  }

  Future<void> _createRun() async {
    final api = widget.controller.api;
    if (api == null) return;
    final seed = int.tryParse(_runSeed.text.trim());
    if (seed == null) {
      setState(
        () => _createError = const ApiException(
          statusCode: null,
          code: 'REQUEST_VALIDATION_FAILED',
          message: 'Seed tam sayı olmalıdır.',
        ),
      );
      return;
    }
    setState(() {
      _createBusy = true;
      _createError = null;
      _runActionError = null;
    });
    try {
      final run = await api.createSimRun(
        name: _runName.text.trim(),
        seed: seed,
        scenario: _runScenario.text.trim(),
      );
      if (!mounted) return;
      setState(() {
        _createBusy = false;
        _run = run;
        _runLookup.text = run.id;
      });
      widget.controller.rememberSimRun(run);
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _createBusy = false;
        _createError = error;
      });
    }
  }

  Future<void> _loadRun() async {
    final api = widget.controller.api;
    if (api == null) return;
    final id = _runLookup.text.trim();
    if (id.isEmpty) {
      setState(
        () => _loadError = const ApiException(
          statusCode: null,
          code: 'REQUEST_VALIDATION_FAILED',
          message: 'Bir çalıştırma kimliği girin.',
        ),
      );
      return;
    }
    setState(() {
      _loadBusy = true;
      _loadError = null;
      _runActionError = null;
    });
    try {
      final run = await api.getSimRun(id);
      if (!mounted) return;
      setState(() {
        _loadBusy = false;
        _run = run;
      });
      widget.controller.rememberSimRun(run);
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _loadBusy = false;
        _loadError = error;
      });
    }
  }

  Future<void> _startRun() async {
    final api = widget.controller.api;
    final run = _run;
    if (api == null || run == null) return;
    setState(() {
      _startBusy = true;
      _runActionError = null;
    });
    try {
      final updated = await api.startSimRun(run.id);
      if (!mounted) return;
      setState(() {
        _startBusy = false;
        _run = updated;
      });
      widget.controller.rememberSimRun(updated);
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _startBusy = false;
        _runActionError = error;
      });
    }
  }

  Future<void> _finishRun() async {
    final api = widget.controller.api;
    final run = _run;
    if (api == null || run == null) return;
    setState(() {
      _finishBusy = true;
      _runActionError = null;
    });
    try {
      final updated = await api.finishSimRun(
        simRunId: run.id,
        status: _finishStatus,
        invariantReport: _report.text,
      );
      if (!mounted) return;
      setState(() {
        _finishBusy = false;
        _run = updated;
      });
      widget.controller.rememberSimRun(updated);
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _finishBusy = false;
        _runActionError = error;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final controller = widget.controller;
    if (!controller.demoMode) {
      return const EmptyState(
        icon: Icons.science_outlined,
        title: 'Demo modu kapalıyken simülasyon gizli',
        message: 'Simülasyon kontrolleri yalnızca sunucu TRANCHE_DEMO_MODE=true ile çalıştığında görünür. Demo modunu açmak için API sunucusunu bu ayarla yeniden başlatın.',
      );
    }
    return RoleGate(
      controller: controller,
      requiredRole: Role.operator,
      featureName: 'Simülasyon',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          const PageHeader(
            eyebrow: 'Demo alanı',
            title: 'Simülasyon',
            description: 'Sanal saati ilerletin, simülasyon çalıştırmaları oluşturup başlatın ve koruma raporunu görün. Sentetik senaryo motoru, ayrı bir simülasyon veritabanında `tranche simulate` komutuyla çalışır.',
          ),
          const SizedBox(height: 16),
          const InlineBanner(
            icon: Icons.science_outlined,
            message: 'Demo modu açık. Simülasyon çalıştırmaları senaryo adını, seed değerini, saat bilgisini ve koruma raporunu saklar.',
          ),
          const SizedBox(height: 16),
          _buildClockCard(),
          const SizedBox(height: 16),
          _buildRunsCard(),
        ],
      ),
    );
  }

  Widget _buildClockCard() {
    final clock = _clock;
    return SectionCard(
      title: 'Sanal saat',
      subtitle:
          'Her ilerletme pozitif bir süre ekler ve adım sayacını bir artırır.',
      trailing: OutlinedButton.icon(
        onPressed: _clockBusy ? null : _loadClock,
        icon: _clockBusy
            ? const InlineSpinner(size: 15)
            : const Icon(Icons.refresh_rounded, size: 16),
        label: const Text('Saati yenile'),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (_clockError != null)
            ApiErrorPanel(error: _clockError!, onRetry: _loadClock)
          else if (clock == null)
            const EmptyState(
              icon: Icons.schedule_rounded,
              title: 'Sanal saat yükleniyor',
              message: 'GET /v1/runtime/clock yanıtı bekleniyor.',
            )
          else ...<Widget>[
            InfoGrid(
              entries: <InfoEntry>[
                InfoEntry('Şu anki saat', formatTimestamp(clock.nowAt)),
                InfoEntry('Adım sayısı', '${clock.tick}'),
                InfoEntry('Son güncelleme', formatTimestamp(clock.updatedAt)),
              ],
            ),
            const SizedBox(height: 14),
            Wrap(
              spacing: 10,
              runSpacing: 10,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: <Widget>[
                OutlinedButton.icon(
                  onPressed: _advanceBusy
                      ? null
                      : () => _advanceClock(const Duration(hours: 1)),
                  icon: const Icon(Icons.fast_forward_rounded, size: 17),
                  label: const Text('+1 saat'),
                ),
                OutlinedButton.icon(
                  onPressed: _advanceBusy
                      ? null
                      : () => _advanceClock(const Duration(days: 1)),
                  icon: const Icon(Icons.fast_forward_rounded, size: 17),
                  label: const Text('+1 gün'),
                ),
                OutlinedButton.icon(
                  onPressed: _advanceBusy
                      ? null
                      : () => _advanceClock(const Duration(days: 30)),
                  icon: const Icon(Icons.fast_forward_rounded, size: 17),
                  label: const Text('+30 gün'),
                ),
                if (_advanceBusy) const InlineSpinner(),
              ],
            ),
            if (_advanceError != null) ...<Widget>[
              const SizedBox(height: 12),
              ApiErrorPanel(error: _advanceError!),
            ],
            const SizedBox(height: 10),
            Text(
              'Sanal saat, gerçek zamandan bağımsız olarak dönem ve vade hesaplarında kullanılır.',
              style: Theme.of(context).textTheme.bodySmall,
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildRunsCard() {
    final run = _run;
    return SectionCard(
      title: 'Simülasyon çalıştırmaları',
      subtitle: 'Bir çalıştırma oluşturun, başlatın ve tamamlayın. Her çalıştırma senaryo adını, seed değerini ve koruma raporunu saklar.',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (widget.controller.recentSimRuns.isNotEmpty) ...<Widget>[
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: <Widget>[
                for (final ref in widget.controller.recentSimRuns)
                  ActionChip(
                    avatar: const Icon(Icons.history_rounded, size: 16),
                    label: Text(ref.label),
                    onPressed: _loadBusy
                        ? null
                        : () {
                            _runLookup.text = ref.id;
                            _loadRun();
                          },
                  ),
              ],
            ),
            const SizedBox(height: 14),
          ],
          Wrap(
            spacing: 12,
            runSpacing: 12,
            children: <Widget>[
              SizedBox(
                width: 260,
                child: TextField(
                  controller: _runName,
                  enabled: !_createBusy,
                  decoration: const InputDecoration(
                    labelText: 'Çalıştırma adı',
                  ),
                ),
              ),
              SizedBox(
                width: 140,
                child: TextField(
                  controller: _runSeed,
                  enabled: !_createBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Seed'),
                ),
              ),
              SizedBox(
                width: 240,
                child: TextField(
                  controller: _runScenario,
                  enabled: !_createBusy,
                  decoration: const InputDecoration(
                    labelText: 'Senaryo',
                    helperText: 'Örn: regular, late_payments',
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 10),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: <Widget>[
              _ScenarioChip(
                label: 'Düzenli ödemeler',
                value: 'regular',
                current: _runScenario.text,
                enabled: !_createBusy,
                onSelected: (value) =>
                    setState(() => _runScenario.text = value),
              ),
              _ScenarioChip(
                label: 'Gecikmeler',
                value: 'late_payments',
                current: _runScenario.text,
                enabled: !_createBusy,
                onSelected: (value) =>
                    setState(() => _runScenario.text = value),
              ),
              _ScenarioChip(
                label: 'Erken çıkışlar',
                value: 'early_exits',
                current: _runScenario.text,
                enabled: !_createBusy,
                onSelected: (value) =>
                    setState(() => _runScenario.text = value),
              ),
            ],
          ),
          const SizedBox(height: 14),
          FilledButton.icon(
            onPressed: _createBusy ? null : _createRun,
            icon: _createBusy
                ? const InlineSpinner(size: 16)
                : const Icon(Icons.add_task_rounded, size: 18),
            label: Text(_createBusy ? 'Oluşturuluyor' : 'Çalıştırma oluştur'),
          ),
          if (_createError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _createError!),
          ],
          const SizedBox(height: 18),
          const Divider(),
          const SizedBox(height: 14),
          Row(
            crossAxisAlignment: CrossAxisAlignment.end,
            children: <Widget>[
              Expanded(
                child: TextField(
                  controller: _runLookup,
                  enabled: !_loadBusy,
                  decoration: const InputDecoration(
                    labelText: 'Çalıştırma kimliği ile yükle (gelişmiş)',
                    prefixIcon: Icon(Icons.fingerprint_rounded, size: 18),
                  ),
                  onSubmitted: (_) => _loadRun(),
                ),
              ),
              const SizedBox(width: 10),
              OutlinedButton.icon(
                onPressed: _loadBusy ? null : _loadRun,
                icon: const Icon(Icons.search_rounded, size: 17),
                label: const Text('Yükle'),
              ),
            ],
          ),
          if (_loadError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _loadError!, onRetry: _loadRun),
          ],
          const SizedBox(height: 14),
          if (run == null)
            const EmptyState(
              icon: Icons.science_outlined,
              title: 'Henüz simülasyon çalıştırması yok',
              message: 'Yukarıdan bir çalıştırma oluşturun; ardından başlatıp koruma raporuyla tamamlayabilirsiniz.',
            )
          else ...<Widget>[
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    '${run.name} · ${run.scenario}',
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                StatusChip(label: run.status),
              ],
            ),
            const SizedBox(height: 12),
            InfoGrid(
              entries: <InfoEntry>[
                InfoEntry('Seed', '${run.seed}'),
                InfoEntry('Saat', formatTimestamp(run.clockAt)),
                InfoEntry('Başlangıç', formatTimestamp(run.startedAt)),
                InfoEntry('Bitiş', formatTimestamp(run.finishedAt)),
                InfoEntry('Oluşturma', formatTimestamp(run.createdAt)),
                InfoEntry(
                  'Çalıştırma kimliği',
                  CodeBadge(
                    value: run.id,
                    copyable: true,
                    label: 'Çalıştırma',
                    copyLabel: 'Çalıştırma kimliği',
                  ),
                ),
              ],
            ),
            const SizedBox(height: 14),
            Wrap(
              spacing: 10,
              runSpacing: 10,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: <Widget>[
                FilledButton.icon(
                  onPressed:
                      _startBusy || run.status != 'SIM_RUN_STATUS_PENDING'
                      ? null
                      : _startRun,
                  icon: _startBusy
                      ? const InlineSpinner(size: 16)
                      : const Icon(Icons.play_arrow_rounded, size: 18),
                  label: Text(
                    _startBusy ? 'Başlatılıyor' : 'Çalıştırmayı başlat',
                  ),
                ),
                if (run.status == 'SIM_RUN_STATUS_COMPLETED')
                  const InlineBanner(
                    tone: BannerTone.success,
                    icon: Icons.check_circle_outline_rounded,
                    message: 'Bu çalıştırma tamamlandı.',
                  ),
                if (run.status == 'SIM_RUN_STATUS_FAILED')
                  const InlineBanner(
                    tone: BannerTone.danger,
                    icon: Icons.error_outline_rounded,
                    message: 'Bu çalıştırma başarısız olarak işaretlendi.',
                  ),
              ],
            ),
            const SizedBox(height: 16),
            const Divider(),
            const SizedBox(height: 14),
            if (run.status != 'SIM_RUN_STATUS_RUNNING')
              Text(
                run.status == 'SIM_RUN_STATUS_PENDING'
                    ? 'Çalıştırmayı önce başlatın; ardından sonucu ve koruma raporunu kaydedebilirsiniz.'
                    : 'Kapanmış bir çalıştırmaya yeni sonuç yazılamaz.',
                style: Theme.of(context).textTheme.bodySmall,
              )
            else ...<Widget>[
              Wrap(
                spacing: 12,
                runSpacing: 12,
                crossAxisAlignment: WrapCrossAlignment.end,
                children: <Widget>[
                  SizedBox(
                    width: 200,
                    child: DropdownButtonFormField<String>(
                      isExpanded: true,
                      initialValue: _finishStatus,
                      decoration: const InputDecoration(labelText: 'Sonuç'),
                      items: const <DropdownMenuItem<String>>[
                        DropdownMenuItem(
                          value: 'SIM_RUN_STATUS_COMPLETED',
                          child: Text('Tamamlandı'),
                        ),
                        DropdownMenuItem(
                          value: 'SIM_RUN_STATUS_FAILED',
                          child: Text('Başarısız'),
                        ),
                      ],
                      onChanged: _finishBusy
                          ? null
                          : (value) {
                              if (value != null) {
                                setState(() => _finishStatus = value);
                              }
                            },
                    ),
                  ),
                  SizedBox(
                    width: 320,
                    child: TextField(
                      controller: _report,
                      enabled: !_finishBusy,
                      minLines: 2,
                      maxLines: 4,
                      style: const TextStyle(
                        fontFamily: 'monospace',
                        fontSize: 12.5,
                      ),
                      decoration: const InputDecoration(
                        labelText: 'Koruma raporu (JSON)',
                        alignLabelWithHint: true,
                      ),
                    ),
                  ),
                  FilledButton.icon(
                    onPressed: _finishBusy ? null : _finishRun,
                    icon: _finishBusy
                        ? const InlineSpinner(size: 16)
                        : const Icon(Icons.flag_outlined, size: 18),
                    label: Text(
                      _finishBusy ? 'Kaydediliyor' : 'Çalıştırmayı bitir',
                    ),
                  ),
                ],
              ),
            ],
            if (_runActionError != null) ...<Widget>[
              const SizedBox(height: 12),
              ApiErrorPanel(error: _runActionError!),
            ],
            const SizedBox(height: 16),
            Text(
              'Koruma raporu',
              style: Theme.of(context).textTheme.titleMedium,
            ),
            const SizedBox(height: 8),
            Container(
              width: double.infinity,
              padding: const EdgeInsets.all(12),
              decoration: BoxDecoration(
                color: const Color(0xFFF7F5F0),
                borderRadius: BorderRadius.circular(10),
                border: Border.all(color: AppColors.border),
              ),
              child: SelectableText(
                run.invariantReport.trim().isEmpty
                    ? '{}'
                    : prettyJson(run.invariantReport),
                style: const TextStyle(
                  fontFamily: 'monospace',
                  fontSize: 12,
                  height: 1.4,
                ),
              ),
            ),
          ],
        ],
      ),
    );
  }
}

class _ScenarioChip extends StatelessWidget {
  const _ScenarioChip({
    required this.label,
    required this.value,
    required this.current,
    required this.enabled,
    required this.onSelected,
  });

  final String label;
  final String value;
  final String current;
  final bool enabled;
  final ValueChanged<String> onSelected;

  @override
  Widget build(BuildContext context) {
    return ChoiceChip(
      label: Text(label),
      selected: current == value,
      onSelected: enabled ? (_) => onSelected(value) : null,
    );
  }
}
