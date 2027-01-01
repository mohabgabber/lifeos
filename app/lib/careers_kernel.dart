import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart' show Factory;
import 'package:flutter/gestures.dart'
    show EagerGestureRecognizer, OneSequenceGestureRecognizer;
import 'package:flutter/services.dart';
import 'package:webview_flutter/webview_flutter.dart';
import 'package:webview_flutter_windows/webview_flutter_windows.dart' as edge;

import 'app_material.dart';
import 'workspace_tool.dart';

Future<void> runCareersKernel(
  BuildContext context,
  List<Map<String, dynamic>> cells,
  List<Map<String, dynamic>> series,
  Map<String, dynamic> spec,
) async {
  await openWorkspaceTool(context, _Runner(cells, series, spec));
}

class _Runner extends StatefulWidget {
  const _Runner(this.cells, this.series, this.spec);
  final List<Map<String, dynamic>> cells, series;
  final Map<String, dynamic> spec;
  @override
  State<_Runner> createState() => _KernelState();
}

// Imported notebooks never supply markup, executable webview scripts, bridge
// messages, device paths or saved HTML output. Only the worker evaluates cells.
class _KernelState extends State<_Runner> {
  edge.WebviewController? desktop;
  WebViewController? phone;
  String? problem;
  @override
  void initState() {
    super.initState();
    unawaited(start());
  }

  @override
  void dispose() {
    unawaited(desktop?.dispose());
    super.dispose();
  }

  Future<void> start() async {
    edge.WebviewController? creating;
    try {
      final source = await rootBundle.loadString(
        'assets/hobbies/careers_runner.html',
      );
      final worker = await rootBundle.loadString(
        'assets/hobbies/careers_worker.js',
      );
      final params = [
        for (final key in [
          'start',
          'end',
          'symbol',
          'lookback',
          'cost',
          'mode',
        ])
          '$key = ${jsonEncode(widget.spec[key])}',
      ].join('\n');
      // Pack the columns once to stay below WebView2's NavigateToString limit.
      const columns = [
        'date',
        'value',
        'GBP',
        'CHF',
        'JPY',
        'AUD',
        'CAD',
        'SEK',
      ];
      final input = jsonEncode({
        'params': params,
        'columns': columns,
        'series': [
          for (final row in widget.series)
            [for (final key in columns) row[key]],
        ],
        'cells': [
          for (final c in widget.cells)
            if (['code', 'markdown'].contains(c['cell_type']))
              {'cell_type': c['cell_type'], 'source': c['source']},
        ],
      });
      final html = source
          .replaceFirst('__PAYLOAD__', base64Encode(utf8.encode(input)))
          .replaceFirst('__WORKER__', base64Encode(utf8.encode(worker)));
      if (!mounted) return;
      if (html.length > (Platform.isWindows ? 990000 : 1950000)) {
        setState(
          () => problem = 'This notebook exceeds the embedded viewer size. Split it into smaller notebooks and try again.',
        );
        return;
      }
      if (Platform.isWindows) {
        final view = creating = edge.WebviewController();
        await view.initialize();
        await view.setDevToolsEnabled(false);
        await view.setPopupWindowPolicy(edge.WebviewPopupWindowPolicy.deny);
        await view.setBackgroundColor(const Color(0xff0a1320));
        await view.loadStringContent(html);
        if (!mounted) {
          await view.dispose();
          return;
        }
        setState(() => desktop = view);
      } else {
        final view = WebViewController();
        await view.setJavaScriptMode(JavaScriptMode.unrestricted);
        await view.setBackgroundColor(const Color(0xff0a1320));
        await view.setNavigationDelegate(
          NavigationDelegate(
            onNavigationRequest: (_) => NavigationDecision.prevent,
          ),
        );
        await view.loadHtmlString(html);
        if (mounted) setState(() => phone = view);
      }
    } catch (_) {
      if (mounted) {
        setState(
          () => problem = 'Unable to open Python on this device. Export the notebook to run it in Jupyter.',
        );
      }
      if (creating?.value.isInitialized == true) await creating?.dispose();
    }
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(
      leading: const CloseButton(),
      title: const Text('Research notebook'),
    ),
    body: SafeArea(
      child: problem != null
          ? Center(child: Text(problem!))
          : desktop != null
          ? edge.Webview(desktop!)
          : phone != null
          ? WebViewWidget(
              controller: phone!,
              gestureRecognizers: {
                Factory<OneSequenceGestureRecognizer>(
                  EagerGestureRecognizer.new,
                ),
              },
            )
          : const Center(child: CircularProgressIndicator()),
    ),
  );
}
