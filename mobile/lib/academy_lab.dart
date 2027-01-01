import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math' as math;

import 'package:file_picker/file_picker.dart' show FilePicker;
import 'package:flutter/foundation.dart' show Factory;
import 'package:flutter/gestures.dart'
    show EagerGestureRecognizer, OneSequenceGestureRecognizer;
import 'package:flutter/services.dart';
import 'package:webview_flutter/webview_flutter.dart';
import 'package:webview_flutter_windows/webview_flutter_windows.dart' as edge;

import 'app_material.dart';
import 'workspace_tool.dart';

class AcademyLab extends StatelessWidget {
  const AcademyLab({
    super.key,
    required this.text,
    this.kind = '',
    this.lessonId = '',
    this.owner = '',
    this.buttonLabel = 'Open lab',
  });
  final String text, kind, lessonId, owner, buttonLabel;
  @override
  Widget build(BuildContext context) => TextButton.icon(
    onPressed: () =>
        openWorkspaceTool(context, _LabPage(text: text, kind: kind)),
    icon: const Icon(Icons.science_outlined),
    label: Text(buttonLabel),
  );
}

class _LabPage extends StatefulWidget {
  const _LabPage({required this.text, required this.kind});
  final String text, kind;
  @override
  State<_LabPage> createState() => _LabPageState();
}

class _LabPageState extends State<_LabPage> {
  final nonce = base64Url.encode(
    List.generate(24, (_) => math.Random.secure().nextInt(256)),
  );
  edge.WebviewController? desktop;
  WebViewController? phone;
  bool failed = false, busy = false;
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
        'assets/hobbies/academy_lab.mjs',
      );
      final data = base64.encode(
        utf8.encode(
          jsonEncode({
            'text': widget.text.substring(
              0,
              math.min(widget.text.length, 65536),
            ),
            'kind': widget.kind,
          }),
        ),
      );
      if (!mounted) return;
      // Only trusted app code becomes script. Course text remains a data string.
      final html =
          '''<!doctype html><html lang="en"><head><meta charset="utf-8">
        <meta name="viewport" content="width=device-width,initial-scale=1">
        <meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'nonce-$nonce'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'">
        <style>body{background:#0c1521;margin:auto;max-width:900px;padding:16px;color-scheme:dark}</style></head>
        <body><div id="host"></div>
        <script nonce="$nonce">
        ${source.replaceAll('export ', '')}
        const options=JSON.parse(new TextDecoder().decode(Uint8Array.from(atob('$data'),c=>c.charCodeAt(0))));
        window.lab=mountLab(document.getElementById('host'),options,(action,value)=>{
          const msg=JSON.stringify({nonce:'$nonce',action,value});
          if(window.LabChannel)window.LabChannel.postMessage(msg);
          else window.chrome.webview.postMessage(msg);
        });
        </script></body></html>''';
      if (Platform.isWindows) {
        final view = creating = edge.WebviewController();
        await view.initialize();
        await view.setDevToolsEnabled(false);
        await view.setPopupWindowPolicy(edge.WebviewPopupWindowPolicy.deny);
        await view.setBackgroundColor(const Color(0xff0c1521));
        view.webMessage.listen((msg) {
          if (msg is String) unawaited(receive(msg));
        });
        await view.loadStringContent(html);
        if (!mounted) {
          await view.dispose();
          return;
        }
        setState(() => desktop = view);
      } else {
        final view = WebViewController();
        await view.setJavaScriptMode(JavaScriptMode.unrestricted);
        await view.setBackgroundColor(const Color(0xff0c1521));
        await view.addJavaScriptChannel(
          'LabChannel',
          onMessageReceived: (msg) => unawaited(receive(msg.message)),
        );
        await view.setNavigationDelegate(
          NavigationDelegate(
            onNavigationRequest: (_) => NavigationDecision.prevent,
          ),
        );
        await view.loadHtmlString(html);
        if (mounted) setState(() => phone = view);
      }
    } catch (_) {
      if (mounted) setState(() => failed = true);
      if (creating?.value.isInitialized == true) await creating?.dispose();
    }
  }

  Future<void> run(String script) async {
    if (!mounted) return;
    if (Platform.isWindows) {
      await desktop?.executeScript(script);
    } else {
      await phone?.runJavaScript(script);
    }
  }

  Future<void> receive(String message) async {
    if (!mounted || busy || message.length > 600000) return;
    busy = true;
    try {
      final msg = jsonDecode(message);
      if (msg is! Map || msg['nonce'] != nonce || msg['value'] is! String) {
        return;
      }
      if (msg['action'] == 'open') {
        final file = (await FilePicker.pickFiles()).firstOrNull;
        if (file == null || !mounted) return;
        final length = await file.length();
        if (length == null || length > 4194304) {
          await run(
            "window.lab.report('Choose a file under 4 MiB. Clear large notebook outputs first.')",
          );
          return;
        }
        final source = utf8.decode(await file.readAsBytes());
        await run('window.lab.accept(${jsonEncode(source)})');
      } else if (msg['action'] == 'excel' ||
          msg['action'] == 'save' ||
          msg['action'] == 'notebook') {
        final excel = msg['action'] == 'excel';
        await FilePicker.saveFile(
          fileName: excel
              ? 'Academy.xlsx'
              : msg['action'] == 'notebook'
              ? 'Experiment.ipynb'
              : 'Experiment.json',
          bytes: excel
              ? base64.decode(msg['value'])
              : utf8.encode(msg['value']),
          mimeType: excel
              ? 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'
              : 'application/json',
        );
      }
    } catch (_) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(
            content: Text(
              'Could not access this file. Choose a local notebook or experiment.',
            ),
          ),
        );
      }
    } finally {
      busy = false;
    }
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(
      leading: const CloseButton(),
      title: const Text('Academy lab'),
    ),
    body: SafeArea(
      child: failed
          ? const Center(
              child: Text('The lab could not open. Check the device WebView.'),
            )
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
