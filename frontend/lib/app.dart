import 'package:material_ui/material_ui.dart';

import 'state/app_controller.dart';
import 'theme/app_theme.dart';
import 'views/app_shell.dart';
import 'views/connection_view.dart';

class TrancheApp extends StatefulWidget {
  const TrancheApp({super.key, this.controller});

  /// Optional controller injection for widget tests. When omitted, the app
  /// creates its own controller and tries the configured API URL on startup.
  final AppController? controller;

  @override
  State<TrancheApp> createState() => _TrancheAppState();
}

class _TrancheAppState extends State<TrancheApp> {
  late final AppController _controller;
  late final bool _ownsController;

  @override
  void initState() {
    super.initState();
    _ownsController = widget.controller == null;
    _controller = widget.controller ?? AppController();
    if (_ownsController) {
      _controller.connect();
    }
  }

  @override
  void dispose() {
    if (_ownsController) {
      _controller.dispose();
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'Tranche',
      debugShowCheckedModeBanner: false,
      theme: buildAppTheme(),
      home: ListenableBuilder(
        listenable: _controller,
        builder: (context, _) {
          if (_controller.connected) {
            return AppShell(controller: _controller);
          }
          return ConnectionView(controller: _controller);
        },
      ),
    );
  }
}
