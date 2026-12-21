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
  final _advanceAmount = TextEditingController(text: '1');
  String _advanceUnit = 'hours';
  bool _advanceBusy = false;
  Object? _advanceError;

  final _runName = TextEditingController(text: 'Demo scenario run');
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
    _advanceAmount.dispose();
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

  Future<void> _advanceClock() async {
    final api = widget.controller.api;
    if (api == null) return;
    final amount = int.tryParse(_advanceAmount.text.trim());
    if (amount == null || amount <= 0) {
      setState(
        () => _advanceError = const ApiException(
          statusCode: null,
          code: 'INVALID_DURATION',
          message: 'Advance amount must be a positive whole number.',
        ),
      );
      return;
    }
    final multiplier = switch (_advanceUnit) {
      'seconds' => 1,
      'minutes' => 60,
      'hours' => 3600,
      _ => 86400,
    };
    setState(() {
      _advanceBusy = true;
      _advanceError = null;
    });
    try {
      final clock = await api.advanceVirtualClock(
        Duration(seconds: amount * multiplier),
      );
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
          code: 'INVALID_SEED',
          message: 'Seed must be a whole number.',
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
          code: 'SIM_RUN_ID_REQUIRED',
          message: 'Enter a simulation run id.',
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
        title: 'Simulation is hidden while demo mode is off',
        message: 'Simulation controls are only shown when the server runs with TRANCHE_DEMO_MODE=true. Restart the API with demo mode on to use the virtual clock and simulation runs.',
      );
    }
    return RoleGate(
      controller: controller,
      requiredRole: Role.operator,
      featureName: 'Simulation view',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          const PageHeader(
            eyebrow: 'Demo workspace',
            title: 'Simulation view',
            description:
                'Advance the persisted virtual clock, move simulation runs through their lifecycle, and store invariant reports. '
                'The full synthetic scenario engine is tracked in issue #13.',
          ),
          const SizedBox(height: 16),
          const InlineBanner(
            icon: Icons.science_outlined,
            message: 'Demo mode is enabled on this API. Sim runs store their scenario name, seed, clock time, and invariant report; this screen does not generate participants yet.',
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
      title: 'Virtual clock',
      subtitle: 'The API persists one virtual clock. Each advance adds a positive duration and increments tick by one.',
      trailing: OutlinedButton.icon(
        onPressed: _clockBusy ? null : _loadClock,
        icon: _clockBusy
            ? const InlineSpinner(size: 15)
            : const Icon(Icons.refresh_rounded, size: 16),
        label: const Text('Reload clock'),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          if (_clockError != null)
            ApiErrorPanel(error: _clockError!, onRetry: _loadClock)
          else if (clock == null)
            const EmptyState(
              icon: Icons.schedule_rounded,
              title: 'Loading virtual clock',
              message: 'Reading the persisted virtual clock from GET /v1/runtime/clock.',
            )
          else ...<Widget>[
            InfoGrid(
              entries: <InfoEntry>[
                InfoEntry('Now at', formatTimestamp(clock.nowAt)),
                InfoEntry('Tick', '${clock.tick}'),
                InfoEntry('Updated at', formatTimestamp(clock.updatedAt)),
              ],
            ),
            const SizedBox(height: 14),
            Wrap(
              spacing: 12,
              runSpacing: 12,
              crossAxisAlignment: WrapCrossAlignment.end,
              children: <Widget>[
                SizedBox(
                  width: 150,
                  child: TextField(
                    controller: _advanceAmount,
                    enabled: !_advanceBusy,
                    keyboardType: TextInputType.number,
                    decoration: const InputDecoration(labelText: 'Advance by'),
                  ),
                ),
                SizedBox(
                  width: 150,
                  child: DropdownButtonFormField<String>(
                    isExpanded: true,
                    initialValue: _advanceUnit,
                    decoration: const InputDecoration(labelText: 'Unit'),
                    items: const <DropdownMenuItem<String>>[
                      DropdownMenuItem(
                        value: 'seconds',
                        child: Text('Seconds'),
                      ),
                      DropdownMenuItem(
                        value: 'minutes',
                        child: Text('Minutes'),
                      ),
                      DropdownMenuItem(value: 'hours', child: Text('Hours')),
                      DropdownMenuItem(value: 'days', child: Text('Days')),
                    ],
                    onChanged: _advanceBusy
                        ? null
                        : (value) {
                            if (value != null) {
                              setState(() => _advanceUnit = value);
                            }
                          },
                  ),
                ),
                FilledButton.icon(
                  onPressed: _advanceBusy ? null : _advanceClock,
                  icon: _advanceBusy
                      ? const InlineSpinner(size: 16)
                      : const Icon(Icons.fast_forward_rounded, size: 18),
                  label: Text(_advanceBusy ? 'Advancing' : 'Advance clock'),
                ),
              ],
            ),
            if (_advanceError != null) ...<Widget>[
              const SizedBox(height: 12),
              ApiErrorPanel(error: _advanceError!),
            ],
            const SizedBox(height: 8),
            Text(
              'Durations are sent as protobuf JSON strings, such as "3600s". The API rejects zero, negative, or sub-microsecond durations.',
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
      title: 'Simulation runs',
      subtitle: 'Create a PENDING run, move it to RUNNING, then finish it as COMPLETED or FAILED with an invariant report JSON.',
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
                  decoration: const InputDecoration(labelText: 'Run name'),
                ),
              ),
              SizedBox(
                width: 130,
                child: TextField(
                  controller: _runSeed,
                  enabled: !_createBusy,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Seed'),
                ),
              ),
              SizedBox(
                width: 230,
                child: TextField(
                  controller: _runScenario,
                  enabled: !_createBusy,
                  decoration: const InputDecoration(
                    labelText: 'Scenario',
                    helperText: 'For example: regular, late_payments',
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 14),
          FilledButton.icon(
            onPressed: _createBusy ? null : _createRun,
            icon: _createBusy
                ? const InlineSpinner(size: 16)
                : const Icon(Icons.add_task_rounded, size: 18),
            label: Text(_createBusy ? 'Creating' : 'Create sim run'),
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
                    labelText: 'Sim run id lookup',
                    prefixIcon: Icon(Icons.fingerprint_rounded, size: 18),
                  ),
                  onSubmitted: (_) => _loadRun(),
                ),
              ),
              const SizedBox(width: 10),
              OutlinedButton.icon(
                onPressed: _loadBusy ? null : _loadRun,
                icon: const Icon(Icons.search_rounded, size: 17),
                label: const Text('Load run'),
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
              title: 'No simulation run loaded',
              message: 'Create a run above or load one by id to start, finish, and inspect its invariant report.',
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
                InfoEntry('Clock at', formatTimestamp(run.clockAt)),
                InfoEntry('Started at', formatTimestamp(run.startedAt)),
                InfoEntry('Finished at', formatTimestamp(run.finishedAt)),
                InfoEntry('Created at', formatTimestamp(run.createdAt)),
                InfoEntry(
                  'Sim run id',
                  CodeBadge(
                    value: run.id,
                    copyable: true,
                    label: 'Run',
                    copyLabel: 'Sim run id',
                  ),
                ),
              ],
            ),
            const SizedBox(height: 14),
            Wrap(
              spacing: 10,
              runSpacing: 10,
              children: <Widget>[
                FilledButton.icon(
                  onPressed:
                      _startBusy || run.status != 'SIM_RUN_STATUS_PENDING'
                      ? null
                      : _startRun,
                  icon: _startBusy
                      ? const InlineSpinner(size: 16)
                      : const Icon(Icons.play_arrow_rounded, size: 18),
                  label: const Text('Start run'),
                ),
              ],
            ),
            const SizedBox(height: 16),
            const Divider(),
            const SizedBox(height: 14),
            Wrap(
              spacing: 12,
              runSpacing: 12,
              crossAxisAlignment: WrapCrossAlignment.end,
              children: <Widget>[
                SizedBox(
                  width: 210,
                  child: DropdownButtonFormField<String>(
                    isExpanded: true,
                    initialValue: _finishStatus,
                    decoration: const InputDecoration(
                      labelText: 'Finish status',
                    ),
                    items: const <DropdownMenuItem<String>>[
                      DropdownMenuItem(
                        value: 'SIM_RUN_STATUS_COMPLETED',
                        child: Text('Completed'),
                      ),
                      DropdownMenuItem(
                        value: 'SIM_RUN_STATUS_FAILED',
                        child: Text('Failed'),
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
                      labelText: 'Invariant report JSON',
                      alignLabelWithHint: true,
                    ),
                  ),
                ),
                FilledButton.icon(
                  onPressed:
                      _finishBusy || run.status != 'SIM_RUN_STATUS_RUNNING'
                      ? null
                      : _finishRun,
                  icon: _finishBusy
                      ? const InlineSpinner(size: 16)
                      : const Icon(Icons.flag_outlined, size: 18),
                  label: const Text('Finish run'),
                ),
              ],
            ),
            if (_runActionError != null) ...<Widget>[
              const SizedBox(height: 12),
              ApiErrorPanel(error: _runActionError!),
            ],
            const SizedBox(height: 16),
            Text(
              'Invariant report',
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
