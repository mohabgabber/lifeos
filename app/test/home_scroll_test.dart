import 'dart:async';

import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart' show LifeOSApp;
import 'package:flutter/material.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';

import 'widget_test.dart' show FakeApi;

class _LateHome extends FakeApi {
  _LateHome() : super(loggedIn: true);
  final continuation = Completer<Json>();
  int polls = 0;
  int briefings = 0;
  int cardLoads = 0;

  @override
  Future<Json> request(
    String path, {
    String method = 'GET',
    Json? body,
    String? key,
    bool authenticated = true,
  }) async {
    if (path == 'v1/preferences') {
      return {
        'locale': 'en',
        'defaultApp': 'home',
        'favorites': <String>[],
        'appOrder': [
          'shield',
          'health',
          'learning',
          'music',
          'cinema',
          'toolbox',
          'markets',
          'daily',
          'projects',
          'finance',
          'hobbies',
          'careers',
          'forecasts',
        ],
        'motion': 'reduced',
      };
    }
    if (path == 'v1/continue-cinema') {
      polls++;
      if (polls == 1) return continuation.future;
      return {};
    }
    if (path == 'v1/handoff') {
      if (body?['op'] == 'list') {
        cardLoads++;
        return {'widgets': [], 'items': []};
      }
      if (body?['op'] == 'brief') briefings++;
      return {};
    }
    return super.request(
      path,
      method: method,
      body: body,
      key: key,
      authenticated: authenticated,
    );
  }
}

void main() {
  testWidgets(
    'Home holds its visible apps while a continuation arrives and disappears above the viewport',
    (tester) async {
      await tester.binding.setSurfaceSize(const Size(320, 560));
      addTearDown(() => tester.binding.setSurfaceSize(null));
      FlutterSecureStorage.setMockInitialValues({});
      final api = _LateHome();
      await tester.pumpWidget(LifeOSApp(api: api));
      await tester.pumpAndSettle();
      final home = find.byType(CustomScrollView).first;
      final list = find
          .descendant(of: home, matching: find.byType(Scrollable))
          .first;
      final position = tester.state<ScrollableState>(list).position;
      expect(api.polls, 1);
      expect(api.briefings, 1);
      expect(api.cardLoads, 1);
      position.jumpTo(position.maxScrollExtent - 20);
      await tester.pumpAndSettle();
      final bottomDistance = position.extentAfter;
      final offset = position.pixels;
      expect(offset, greaterThan(650));
      api.continuation.complete({
        'id': 'fake',
        'title': 'Late video',
        'position': 42,
      });
      await tester.pumpAndSettle();
      expect(position.pixels, greaterThan(offset));
      expect(position.extentAfter, closeTo(bottomDistance, .1));
      await tester.pump(const Duration(seconds: 10));
      await tester.pumpAndSettle();
      expect(position.pixels, closeTo(offset, .1));
      expect(position.extentAfter, closeTo(bottomDistance, .1));
      position.jumpTo(0);
      await tester.pumpAndSettle();
      expect(api.briefings, 1);
      expect(api.cardLoads, 1);
      expect(api.polls, 2);
      await tester.pumpWidget(const SizedBox.shrink());
    },
    variant: TargetPlatformVariant.only(TargetPlatform.android),
  );
}
