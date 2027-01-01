import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart' show LifeOSApp;
import 'package:lifeos/private_module.dart';
import 'package:flutter/material.dart';
import 'package:flutter/foundation.dart' show defaultTargetPlatform;
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';

import 'widget_test.dart' show FakeApi;

class _ShieldApi extends FakeApi {
  _ShieldApi() : super(loggedIn: true);
  final grants = <String>[];
  bool lockMesh = false;

  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    if (path == 'v1/shield/access' || path == 'v1/mesh/access') {
      final app = path.split('/')[1];
      grants.add(app);
      return {
        'member': 'person',
        'device': 'session',
        'locked': app == 'mesh' && lockMesh,
        'pinEnabled': app == 'mesh' && lockMesh,
        'expiresAt': DateTime.now()
            .add(const Duration(hours: 1))
            .toIso8601String(),
      };
    }
    if (path == 'v1/shield/status') {
      return {'online': false, 'devices': [], 'report': <String, dynamic>{}};
    }
    if (path == 'v1/mesh/status') {
      throw const ApiFailure('Fixture network offline');
    }
    return {'ok': true};
  }
}

void main() {
  const privacy = MethodChannel('lifeos/mesh-privacy');
  const shield = MethodChannel('lifeos/shield');
  final platforms = TargetPlatformVariant(<TargetPlatform>{
    TargetPlatform.android,
    TargetPlatform.windows,
  });
  Future<void> setup(
    WidgetTester tester,
    _ShieldApi api,
    List<String> events, {
    bool protect = true,
  }) async {
    final desktop = defaultTargetPlatform == TargetPlatform.windows;
    await tester.binding.setSurfaceSize(
      desktop ? const Size(1440, 850) : const Size(360, 780),
    );
    addTearDown(() => tester.binding.setSurfaceSize(null));
    FlutterSecureStorage.setMockInitialValues({});
    final messenger = tester.binding.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(privacy, (call) async {
      events.add(call.method);
      return protect;
    });
    messenger.setMockMethodCallHandler(shield, (call) async => {'up': false});
    addTearDown(() {
      messenger.setMockMethodCallHandler(privacy, null);
      messenger.setMockMethodCallHandler(shield, null);
    });
    await tester.pumpWidget(LifeOSApp(api: api));
    await tester.pumpAndSettle();
  }

  testWidgets(
    'One Shield keeps both grants and its navigation through tabs, alerts and shortcuts',
    (tester) async {
      final api = _ShieldApi();
      final events = <String>[];
      await setup(tester, api, events);
      api.launchApp!('shield');
      await tester.pumpAndSettle();
      expect(api.grants, ['shield']);
      expect(events, isEmpty);
      final shell = tester.element(find.text('VPN').first);
      final vpn = tester.state<ModuleSession>(find.byType(PrivateModule));
      Future<void> select(String label) async {
        await tester.tap(find.text(label).first);
        await tester.pumpAndSettle();
        expect(tester.element(find.text('VPN').first), same(shell));
      }

      await select('Mesh');
      final mesh = tester.state<ModuleSession>(find.byType(PrivateModule));
      expect(mesh.widget.name, 'mesh');
      await select('Chat');
      expect(find.text('Mesh chat'), findsOneWidget);
      await select('VPN');
      expect(
        tester.state<ModuleSession>(find.byType(PrivateModule)),
        same(vpn),
      );
      api.launchApp!('mesh/chat');
      await tester.pumpAndSettle();
      expect(find.text('Mesh chat'), findsOneWidget);
      expect(
        tester.state<ModuleSession>(find.byType(PrivateModule)),
        same(mesh),
      );
      api.visitNotice({'app': 'shield', 'event': 'shield-settings'});
      await tester.pumpAndSettle();
      expect(
        tester.state<ModuleSession>(find.byType(PrivateModule)),
        same(vpn),
      );
      expect(find.text('Settings'), findsAtLeastNWidgets(2));
      await select('Mesh');
      expect(api.grants, ['shield', 'mesh']);
      expect(events, ['protect']);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
      expect(events, ['protect', 'release']);
    },
    variant: platforms,
  );

  testWidgets(
    'Chat shortcut opens only its protected PIN gate and can switch back to VPN',
    (tester) async {
      final api = _ShieldApi()..lockMesh = true;
      final events = <String>[];
      await setup(tester, api, events);
      api.launchApp!('mesh/chat');
      await tester.pumpAndSettle();
      expect(events, ['protect']);
      expect(api.grants, ['mesh']);
      expect(find.text('Mesh PIN'), findsOneWidget);
      expect(find.text('Mesh chat'), findsNothing);
      await tester.tap(find.text('VPN').first);
      await tester.pumpAndSettle();
      expect(api.grants, ['mesh', 'shield']);
      expect(find.text('Mesh PIN'), findsNothing);
      await tester.tap(find.text('Mesh').first);
      await tester.pumpAndSettle();
      expect(find.text('Mesh PIN'), findsOneWidget);
      expect(api.grants, ['mesh', 'shield']);
      await tester.pumpWidget(const SizedBox.shrink());
    },
    variant: platforms,
  );

  testWidgets('No Mesh access before capture protection', (tester) async {
    final api = _ShieldApi();
    final events = <String>[];
    await setup(tester, api, events, protect: false);
    api.launchApp!('mesh');
    await tester.pumpAndSettle();
    expect(events, ['protect']);
    expect(api.grants, isEmpty);
    expect(
      find.text('Screen capture protection is unavailable.'),
      findsOneWidget,
    );
    await tester.tap(find.text('VPN').first);
    await tester.pumpAndSettle();
    expect(api.grants, ['shield']);
    await tester.pumpWidget(const SizedBox.shrink());
  }, variant: platforms);
}
