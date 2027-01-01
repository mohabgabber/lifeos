import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:flutter/services.dart';
import 'package:flutter/foundation.dart' show Factory;
import 'package:flutter/gestures.dart'
    show EagerGestureRecognizer, OneSequenceGestureRecognizer;
import 'package:webview_flutter/webview_flutter.dart';
import 'package:webview_flutter_windows/webview_flutter_windows.dart' as edge;
import 'package:file_picker/file_picker.dart';

import 'app_material.dart';
import 'private_module.dart';

class CareerLab extends StatefulWidget {
  const CareerLab({
    super.key,
    required this.room,
    required this.exit,
    required this.tool,
    required this.track,
    required this.changed,
  });
  final String tool, track;
  final void Function(String) changed;
  final ModuleSession room;
  final void Function(String) exit;
  @override
  State<CareerLab> createState() => CareerLabState();
}

class CareerLabState extends State<CareerLab> {
  final nonce = base64Url.encode(
    List.generate(24, (_) => Random.secure().nextInt(256)),
  );
  edge.WebviewController? win;
  WebViewController? phone;
  bool failed = false, ready = false, started = false;
  late final int epoch = widget.room.epoch;
  bool get authorized =>
      mounted &&
      widget.room.active &&
      !widget.room.expired &&
      epoch == widget.room.epoch;
  Timer? timer;
  @override
  void initState() {
    super.initState();
    unawaited(start());
    timer = Timer(const Duration(seconds: 35), () {
      if (mounted && !ready) setState(() => failed = true);
    });
  }

  @override
  void dispose() {
    timer?.cancel();
    if (pending?.isCompleted == false) pending!.complete(false);
    unawaited(win?.dispose());
    super.dispose();
  }

  Future<void> js(String s) async {
    if (!authorized) return;
    if (phone != null) {
      await phone!.runJavaScript(s);
    } else {
      await win?.executeScript(s);
    }
  }

  Future<void> send(String data, String name) async {
    await js('window.$name=""');
    for (int i = 0; i < data.length; i += 180000) {
      await js(
        'window.$name+=${jsonEncode(data.substring(i, min(i + 180000, data.length)))};void 0',
      );
    }
  }

  Future<void> handle(String raw) async {
    if (!authorized || raw.length > 24000000) return;
    try {
      final msg = jsonDecode(raw);
      if (msg['nonce'] != nonce) return;
      final action = msg['action'] as String;
      if (action == 'ready' && !started) {
        started = true;
        final bytes = await rootBundle.load('assets/hobbies/careers_lab.gz');
        final assets = utf8.decode(gzip.decode(Uint8List.sublistView(bytes)));
        await send(base64Encode(utf8.encode(assets)), 'packed');
        await js(
          '''(()=>{const assets=JSON.parse(new TextDecoder().decode(Uint8Array.from(atob(window.packed),x=>x.charCodeAt(0))));delete window.packed;
 const style=document.createElement("style");style.textContent=assets.css;document.head.appendChild(style);
 window.careerKernel=assets.kernel.replace("<script>",'<script nonce="$nonce">');
 window.careerEmbedded=true;window.careerTool=${jsonEncode(widget.tool)};window.careerTrack=${jsonEncode(widget.track)};
 const script=document.createElement("script");script.nonce="$nonce";script.textContent=assets.code;document.body.appendChild(script)})()''',
        );
        return;
      }
      if (action == 'loaded') {
        setState(() => ready = true);
        return;
      }
      if (action == 'exit' || action == 'stay') {
        if (pending != null) {
          if (!pending!.isCompleted) pending!.complete(action == 'exit');
        } else if (action == 'exit' && msg['name'] is String) {
          widget.exit(msg['name']);
        }
        return;
      }
      if (action == 'download') {
        final name = msg['name'] as String;
        if (!RegExp(
          r'^[a-zA-Z0-9 ._-]{1,150}\.(?:xlsx|pptx|pdf|csv|json|ipynb|txt|md|py)$',
          caseSensitive: false,
        ).hasMatch(name)) {
          return;
        }
        final bytes = base64Decode(msg['data']);
        await FilePicker.saveFile(
          fileName: name,
          bytes: bytes,
          mimeType: 'application/octet-stream',
        );
        return;
      }
      if (!const {
        'document',
        'workspace',
        'incubate',
        'negotiation',
        'bank',
        'submit',
        'save',
      }.contains(action)) {
        return;
      }
      final key = msg['key'] as int;
      try {
        final response = await widget.room.call(
          action,
          Map<String, dynamic>.from(msg['data']),
        );
        if (!authorized) return;
        if (action == 'document' && msg['data']['content'] != null) {
          widget.changed(msg['data']['key']);
        }
        if (!const {'workspace', 'document'}.contains(action)) {
          widget.changed('profile');
        }
        final b = base64Encode(utf8.encode(jsonEncode(response)));
        await send(b, 'payload$key');
        await js(
          'jobDone($key,JSON.parse(new TextDecoder().decode(Uint8Array.from(atob(window.payload$key),x=>x.charCodeAt(0)))));delete window.payload$key;',
        );
      } catch (e) {
        await js('jobDone($key,{},${jsonEncode(e.toString())})');
      }
    } catch (_) {
      if (mounted) setState(() => failed = true);
    }
  }

  Future<void> start() async {
    const bg = Color(0xff080f19);
    final html =
        '''<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
 <meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'nonce-$nonce' 'wasm-unsafe-eval' blob: https://cdn.jsdelivr.net/pyodide/v0.29.3/full/; connect-src https://cdn.jsdelivr.net/pyodide/v0.29.3/full/; frame-src data:; worker-src blob:;style-src 'unsafe-inline';img-src data: blob:;form-action 'none';base-uri 'none'">
 <style>*{box-sizing:border-box}body{margin:0;background:#080f19}button,input,select,textarea{font:inherit}button{cursor:pointer}</style><div id="root"></div>
 <script nonce="$nonce">window.labSend=data=>{const v=JSON.stringify({...data,nonce:"$nonce"});if(window.LabChannel)window.LabChannel.postMessage(v);else window.chrome.webview.postMessage(v)};labSend({action:"ready"})</script>''';
    try {
      if (Platform.isWindows) {
        final view = edge.WebviewController();
        await view.initialize();
        if (!mounted) {
          await view.dispose();
          return;
        }
        win = view;
        await view.setDevToolsEnabled(false);
        await view.setPopupWindowPolicy(edge.WebviewPopupWindowPolicy.deny);
        await view.setBackgroundColor(bg);
        view.webMessage.listen((msg) {
          if (msg is String) unawaited(handle(msg));
        });
        await view.loadStringContent(html);
      } else {
        final view = phone = WebViewController();
        await view.setJavaScriptMode(JavaScriptMode.unrestricted);
        await view.setBackgroundColor(bg);
        await view.addJavaScriptChannel(
          'LabChannel',
          onMessageReceived: (msg) => unawaited(handle(msg.message)),
        );
        await view.setNavigationDelegate(
          NavigationDelegate(
            onNavigationRequest: (r) => r.isMainFrame
                ? NavigationDecision.prevent
                : NavigationDecision.navigate,
          ),
        );
        await view.loadHtmlString(html);
      }
      if (mounted) setState(() {});
    } catch (_) {
      if (mounted) setState(() => failed = true);
    }
  }

  Completer<bool>? pending;

  Future<bool> beforeLeave() async {
    if (!ready || failed) return true;
    if (pending != null) return false;
    final ack = pending = Completer<bool>();
    try {
      await js(
        'window.leaveLabs().catch(()=>window.labSend({action:"stay"}));void 0',
      ).timeout(const Duration(seconds: 5));
      return await ack.future.timeout(const Duration(seconds: 50));
    } catch (_) {
      return false;
    } finally {
      pending = null;
    }
  }

  @override
  void didUpdateWidget(CareerLab oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (ready && oldWidget.tool != widget.tool) {
      unawaited(js('window.showCareerTool(${jsonEncode(widget.tool)});void 0'));
    }
  }

  @override
  Widget build(BuildContext context) => Stack(
    fit: StackFit.expand,
    children: [
      if (win != null)
        edge.Webview(win!)
      else if (phone != null)
        WebViewWidget(
          controller: phone!,
          gestureRecognizers: {
            Factory<OneSequenceGestureRecognizer>(EagerGestureRecognizer.new),
          },
        ),
      if (failed)
        const Center(
          child: Text('Unable to open the lab. Close it and try again.'),
        )
      else if (!ready)
        const Center(child: CircularProgressIndicator()),
    ],
  );
}
