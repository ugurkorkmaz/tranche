import 'package:material_ui/material_ui.dart';

import '../core/api_exception.dart';
import '../core/formatting.dart';
import '../core/jwt.dart';
import '../core/models.dart';
import '../core/money.dart';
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

  final _studioSeed = TextEditingController(text: '42');
  final _studioPeriods = TextEditingController(text: '6');
  final _studioParticipants = TextEditingController(text: '6');
  String _studioScenario = 'baseline';
  final Set<String> _studioCampaignIds = <String>{};
  bool _studioSelectionInitialized = false;
  bool _studioBusy = false;
  Object? _studioError;
  List<CampaignStudioResultInfo>? _studioResults;

  @override
  void initState() {
    super.initState();
    _runLookup = TextEditingController(
      text: widget.controller.recentSimRuns.isEmpty
          ? ''
          : widget.controller.recentSimRuns.first.id,
    );
    _selectDefaultStudioCampaigns(widget.controller);
    _loadClock();
  }

  void _selectDefaultStudioCampaigns(AppController controller) {
    if (_studioSelectionInitialized) return;
    final active = controller.campaigns
        .where((item) => item.status == 'CAMPAIGN_STATUS_ACTIVE')
        .map((item) => item.id)
        .toList(growable: false);
    if (active.isEmpty) return;
    _studioCampaignIds
      ..clear()
      ..addAll(active);
    _studioSelectionInitialized = true;
  }

  @override
  void dispose() {
    _runName.dispose();
    _runSeed.dispose();
    _runScenario.dispose();
    _runLookup.dispose();
    _report.dispose();
    _studioSeed.dispose();
    _studioPeriods.dispose();
    _studioParticipants.dispose();
    super.dispose();
  }

  Future<void> _runStudio() async {
    final api = widget.controller.api;
    if (api == null) return;
    final activeIds = widget.controller.campaigns
        .where((item) => item.status == 'CAMPAIGN_STATUS_ACTIVE')
        .map((item) => item.id)
        .toSet();
    final selected = _studioCampaignIds
        .where(activeIds.contains)
        .toList(growable: false);
    if (selected.isEmpty) {
      setState(
        () => _studioError = const ApiException(
          statusCode: null,
          code: 'REQUEST_VALIDATION_FAILED',
          message: 'En az bir aktif kampanya seçin.',
        ),
      );
      return;
    }
    final seed = int.tryParse(_studioSeed.text.trim());
    final periods = int.tryParse(_studioPeriods.text.trim());
    final participants = int.tryParse(_studioParticipants.text.trim());
    if (seed == null ||
        periods == null ||
        periods <= 0 ||
        participants == null ||
        participants <= 0) {
      setState(
        () => _studioError = const ApiException(
          statusCode: null,
          code: 'REQUEST_VALIDATION_FAILED',
          message:
              'Seed, dönem ve katılımcı sayısı geçerli tam sayılar olmalıdır.',
        ),
      );
      return;
    }
    setState(() {
      _studioBusy = true;
      _studioError = null;
    });
    try {
      final results = await api.runCampaignStudio(
        campaignIds: selected,
        scenarios: <String>[_studioScenario],
        seed: seed,
        periods: periods,
        participants: participants,
      );
      if (!mounted) return;
      setState(() {
        _studioBusy = false;
        _studioResults = results;
      });
    } on Exception catch (error) {
      if (!mounted) return;
      setState(() {
        _studioBusy = false;
        _studioError = error;
      });
    }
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
    if (!_studioSelectionInitialized) {
      final active = controller.campaigns
          .where((item) => item.status == 'CAMPAIGN_STATUS_ACTIVE')
          .toList(growable: false);
      if (active.isNotEmpty) {
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (!mounted || _studioSelectionInitialized) return;
          setState(() {
            _studioCampaignIds
              ..clear()
              ..addAll(active.map((item) => item.id));
            _studioSelectionInitialized = true;
          });
        });
      }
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
            message: 'Demo modu açık. Sanal saat ve çalıştırma kayıtları ana veritabanında, kampanya stüdyosu karşılaştırmaları ise ayrı simülasyon veritabanında çalışır.',
          ),
          const SizedBox(height: 16),
          _buildStudioCard(),
          const SizedBox(height: 16),
          _buildClockCard(),
          const SizedBox(height: 16),
          _buildRunsCard(),
        ],
      ),
    );
  }

  Widget _buildStudioCard() {
    final controller = widget.controller;
    final activeCampaigns = controller.campaigns
        .where((item) => item.status == 'CAMPAIGN_STATUS_ACTIVE')
        .toList(growable: false);
    final selected = _studioCampaignIds
        .where((id) => activeCampaigns.any((item) => item.id == id))
        .toList(growable: false);
    final results = _studioResults;
    return SectionCard(
      title: 'Kampanya Simülasyon Stüdyosu',
      subtitle: 'Kampanya kataloğunuzdaki ürünleri aynı senaryo, seed ve dönem varsayımlarıyla çalıştırın; nakit, rezerv, köprü ve koruma sonuçlarını yan yana karşılaştırın.',
      trailing: OutlinedButton.icon(
        onPressed: controller.listsBusy ? null : controller.refreshLists,
        icon: controller.listsBusy
            ? const InlineSpinner(size: 14)
            : const Icon(Icons.refresh_rounded, size: 16),
        label: const Text('Kampanyaları yenile'),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (activeCampaigns.isEmpty)
            const InlineBanner(
              tone: BannerTone.warning,
              message: 'Aktif kampanya yok. Operatör > Kampanyalar sekmesinden kampanya oluşturup aktifleştirin veya “Örnek kampanyalar” düğmesini kullanın.',
            )
          else ...<Widget>[
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    'Karşılaştırılacak kampanyalar (${selected.length}/${activeCampaigns.length})',
                    style: Theme.of(context).textTheme.titleSmall,
                  ),
                ),
                TextButton(
                  onPressed: _studioBusy
                      ? null
                      : () => setState(() {
                          _studioCampaignIds
                            ..clear()
                            ..addAll(activeCampaigns.map((item) => item.id));
                        }),
                  child: const Text('Tümünü seç'),
                ),
                TextButton(
                  onPressed: _studioBusy
                      ? null
                      : () => setState(_studioCampaignIds.clear),
                  child: const Text('Temizle'),
                ),
              ],
            ),
            const SizedBox(height: 8),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: <Widget>[
                for (final campaign in activeCampaigns)
                  FilterChip(
                    label: Text(
                      '${campaign.code} · ${campaign.name} · ${campaign.termMonths} ay',
                    ),
                    selected: _studioCampaignIds.contains(campaign.id),
                    onSelected: _studioBusy
                        ? null
                        : (value) {
                            setState(() {
                              if (value) {
                                _studioCampaignIds.add(campaign.id);
                              } else {
                                _studioCampaignIds.remove(campaign.id);
                              }
                            });
                          },
                  ),
              ],
            ),
          ],
          const SizedBox(height: 14),
          Wrap(
            spacing: 12,
            runSpacing: 12,
            crossAxisAlignment: WrapCrossAlignment.end,
            children: <Widget>[
              SizedBox(
                width: 280,
                child: SelectField<String>(
                  label: 'Senaryo',
                  value: _studioScenario,
                  enabled: !_studioBusy,
                  options: const <SelectOption<String>>[
                    SelectOption(
                      value: 'baseline',
                      label: 'Düzenli ödeme (baseline)',
                    ),
                    SelectOption(
                      value: 'delay_wave',
                      label: 'Gecikme dalgası (delay_wave)',
                    ),
                    SelectOption(
                      value: 'early_exit',
                      label: 'Erken çıkış (early_exit)',
                    ),
                    SelectOption(
                      value: 'transfer_revision',
                      label: 'Devir ve revizyon (transfer_revision)',
                    ),
                    SelectOption(
                      value: 'stress',
                      label: 'Stres senaryosu (stress)',
                    ),
                  ],
                  onChanged: (value) {
                    if (value == null) return;
                    setState(() => _studioScenario = value);
                  },
                ),
              ),
              SizedBox(
                width: 120,
                child: TextField(
                  controller: _studioSeed,
                  enabled: !_studioBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Seed'),
                ),
              ),
              SizedBox(
                width: 120,
                child: TextField(
                  controller: _studioPeriods,
                  enabled: !_studioBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Dönem'),
                ),
              ),
              SizedBox(
                width: 150,
                child: TextField(
                  controller: _studioParticipants,
                  enabled: !_studioBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(
                    labelText: 'Katılımcı sayısı',
                  ),
                ),
              ),
              FilledButton.icon(
                onPressed:
                    _studioBusy || activeCampaigns.isEmpty || selected.isEmpty
                    ? null
                    : _runStudio,
                icon: _studioBusy
                    ? const InlineSpinner(size: 16)
                    : const Icon(Icons.play_arrow_rounded, size: 18),
                label: Text(
                  _studioBusy ? 'Senaryo çalışıyor…' : 'Simülasyonu çalıştır',
                ),
              ),
            ],
          ),
          if (_studioError != null) ...<Widget>[
            const SizedBox(height: 12),
            ApiErrorPanel(error: _studioError!, onRetry: _runStudio),
          ],
          if (results != null) ...<Widget>[
            const SizedBox(height: 16),
            const Divider(),
            const SizedBox(height: 14),
            Text(
              'Karşılaştırma sonuçları (${results.length})',
              style: Theme.of(context).textTheme.titleMedium,
            ),
            const SizedBox(height: 10),
            if (results.isEmpty)
              Text(
                'Sonuç dönmedi.',
                style: Theme.of(context).textTheme.bodySmall,
              )
            else
              for (final result in results) ...<Widget>[
                _StudioResultCard(result: result),
                const SizedBox(height: 12),
              ],
          ],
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

class _StudioResultCard extends StatelessWidget {
  const _StudioResultCard({required this.result});

  final CampaignStudioResultInfo result;

  @override
  Widget build(BuildContext context) {
    final report = result.report;
    final currency = report?.currency ?? 'TRY';
    final scale = report?.scale ?? 2;
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: const Color(0xFFFAF9F5),
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: AppColors.border),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    Text(
                      '${result.campaignName} · ${result.campaignCode}',
                      style: Theme.of(context).textTheme.titleMedium,
                    ),
                    const SizedBox(height: 2),
                    Text(
                      '${scenarioLabel(result.scenario)} · ${result.scenario}',
                      style: Theme.of(context).textTheme.bodySmall,
                    ),
                  ],
                ),
              ),
              StatusChip(
                label: result.passed ? 'BALANCED' : 'FAILED',
                display: result.passed ? 'Koruma tamam' : 'Başarısız',
              ),
            ],
          ),
          if (result.error.isNotEmpty) ...<Widget>[
            const SizedBox(height: 10),
            InlineBanner(tone: BannerTone.danger, message: result.error),
          ],
          if (report != null) ...<Widget>[
            const SizedBox(height: 12),
            InfoGrid(
              minItemWidth: 170,
              entries: <InfoEntry>[
                InfoEntry(
                  'Ödeme',
                  '${report.totals.payments} (${report.totals.delayedPayments} gecikme)',
                ),
                InfoEntry(
                  'Erken çıkış',
                  '${report.totals.earlyExits} · ${formatMinorUnits(report.totals.exitsPaid, currency, scale)}',
                ),
                InfoEntry(
                  'Devir / revizyon',
                  '${report.totals.transfers} / ${report.totals.revisions}',
                ),
                InfoEntry(
                  'Teslimat',
                  '${report.totals.allocations} plan · ${formatMinorUnits(report.totals.payouts, currency, scale)}',
                ),
                InfoEntry(
                  'Rezerv kullanımı',
                  formatMinorUnits(report.totals.reserveUsed, currency, scale),
                ),
                InfoEntry(
                  'Köprü kullanımı',
                  formatMinorUnits(report.totals.bridgeDrawn, currency, scale),
                ),
                InfoEntry(
                  'Köprü ücreti',
                  formatMinorUnits(
                    report.totals.bridgeFeesPaid,
                    currency,
                    scale,
                  ),
                ),
                InfoEntry(
                  'Nakit girişi',
                  formatMinorUnits(report.totals.cashIn, currency, scale),
                ),
                InfoEntry(
                  'Rapor parmak izi',
                  CodeBadge(
                    value: report.fingerprint.isEmpty
                        ? result.fingerprint
                        : report.fingerprint,
                    copyable: true,
                    label: 'Rapor',
                    copyLabel: 'Rapor parmak izi',
                  ),
                ),
              ],
            ),
            const SizedBox(height: 12),
            SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: DataTable(
                headingRowHeight: 36,
                dataRowMinHeight: 40,
                dataRowMaxHeight: 48,
                columnSpacing: 20,
                columns: const <DataColumn>[
                  DataColumn(label: Text('Dönem')),
                  DataColumn(label: Text('Ödeme')),
                  DataColumn(label: Text('Gecikme')),
                  DataColumn(label: Text('Nakit girişi')),
                  DataColumn(label: Text('Teslimat')),
                  DataColumn(label: Text('Rezerv')),
                  DataColumn(label: Text('Köprü')),
                  DataColumn(label: Text('Kapanış nakdi')),
                  DataColumn(label: Text('Koruma')),
                ],
                rows: <DataRow>[
                  for (final period in report.periodResults)
                    DataRow(
                      cells: <DataCell>[
                        DataCell(Text('${period.period}. dönem')),
                        DataCell(Text('${period.payments}')),
                        DataCell(Text('${period.delayedPayments}')),
                        DataCell(
                          Text(
                            formatMinorUnits(period.cashIn, currency, scale),
                          ),
                        ),
                        DataCell(
                          Text(
                            formatMinorUnits(period.payouts, currency, scale),
                          ),
                        ),
                        DataCell(
                          Text(
                            formatMinorUnits(
                              period.reserveUsed,
                              currency,
                              scale,
                            ),
                          ),
                        ),
                        DataCell(
                          Text(
                            formatMinorUnits(
                              period.bridgeDrawn,
                              currency,
                              scale,
                            ),
                          ),
                        ),
                        DataCell(
                          Text(
                            formatMinorUnits(
                              period.closingCash,
                              currency,
                              scale,
                            ),
                          ),
                        ),
                        DataCell(
                          StatusChip(
                            label: period.allInvariantsPassed
                                ? 'BALANCED'
                                : 'FAILED',
                            display: period.allInvariantsPassed
                                ? 'Dengede'
                                : 'Sorun',
                          ),
                        ),
                      ],
                    ),
                ],
              ),
            ),
          ] else if (result.error.isEmpty) ...<Widget>[
            const SizedBox(height: 10),
            Text(
              'Rapor içeriği çözümlenemedi.',
              style: Theme.of(context).textTheme.bodySmall,
            ),
          ],
        ],
      ),
    );
  }
}
