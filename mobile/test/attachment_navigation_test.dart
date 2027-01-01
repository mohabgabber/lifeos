import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:lifeos/api.dart';
import 'package:lifeos/learning.dart';

import 'learning_test.dart' show SchoolFixture;

class _Library extends SchoolFixture {
  final pending = <Completer<Json>>[];
  final files = <String>[];
  final positions = <String>[];
  Completer<void>? delayedSave;

  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    if (path == 'v1/learning/stream') {
      files.add(body['slot']);
      final ticket = Completer<Json>();
      pending.add(ticket);
      return ticket.future;
    }
    if (path == 'v1/learning/resume') {
      positions.add(body['lesson']);
      await delayedSave?.future;
      return {
        'version': (body['version'] as int) + 1,
        'lesson': body['lesson'],
      };
    }
    final result = await super.post(path, body, key: key);
    if (path == 'v1/learning/catalog') {
      (result['items'] as List).add(<String, dynamic>{
        'kind': 'course',
        'id': 'second',
        'data': <String, dynamic>{
          'title': 'Other course',
          'summary': '',
          'lessons': 1,
          'cards': 1,
          'questions': 0,
        },
      });
    }
    if (path == 'v1/learning/open') {
      final other = body['id'] == 'second';
      final files = other ? ['other.pdf'] : ['first.pdf', 'second.pdf', ''];
      final titles = other ? ['Other title'] : ['Alpha', 'Beta', 'Gamma'];
      result['id'] = body['id'];
      result['cursor'] = <String, dynamic>{'version': 1};
      result['header'] = <String, dynamic>{
        'snapshot': body['id'],
        'mimes': <String, dynamic>{
          for (final file in files)
            if (file.isNotEmpty) file: 'application/pdf',
        },
      };
      result['assets'] = <Json>[
        for (final file in files)
          if (file.isNotEmpty)
            {'slot': file, 'id': file, 'size': 1200, 'mime': 'application/pdf'},
      ];
      result['course']['title'] = other ? 'Other course' : 'Tiling';
      result['course']['lessons'] = <Json>[
        for (final (i, file) in files.indexed)
          {
            'id': titles[i],
            'title': titles[i],
            'section': 'Exercises',
            'text': 'Study ${titles[i]}',
            'file': file,
          },
      ];
    }
    return result;
  }
}

void main() {
  setUp(() => FlutterSecureStorage.setMockInitialValues({}));
  for (final desktop in [false, true]) {
    testWidgets(
      "Attachment isolation and dismissal on ${desktop ? 'Windows' : 'Android'}",
      (t) async {
        await t.binding.setSurfaceSize(
          desktop ? const Size(1520, 1000) : const Size(390, 850),
        );
        addTearDown(() => t.binding.setSurfaceSize(null));
        final api = _Library();
        await t.pumpWidget(
          MaterialApp(
            home: LearningScreen(
              api: api,
              exit: () async {},
              logout: () async {},
              clear: null,
            ),
          ),
        );
        await t.pumpAndSettle();
        Future<void> tap(Finder f, {bool wait = true}) async {
          await t.ensureVisible(f);
          await t.pump();
          await t.tap(f);
          if (wait) {
            await t.pumpAndSettle();
          } else {
            await t.pump();
            await t.pump(const Duration(milliseconds: 100));
          }
        }

        Future<void> seek(String title) async {
          if (!desktop) await tap(find.byTooltip('Show lessons'));
          final search = find.byWidgetPredicate(
            (w) =>
                w is TextField && w.decoration?.hintText == 'Lessons and notes',
          );
          await t.enterText(search, title);
          await t.pumpAndSettle();
          await tap(
            find
                .ancestor(of: find.text(title), matching: find.byType(ListTile))
                .first,
          );
          await t.pump(const Duration(milliseconds: 350));
          await t.pumpAndSettle();
        }

        void check(String title, String? pdf) {
          expect(find.textContaining('Study $title'), findsOneWidget);
          expect(
            find.text('PDF attachment'),
            pdf == null ? findsNothing : findsOneWidget,
          );
          for (final file in ['first.pdf', 'second.pdf', 'other.pdf']) {
            expect(
              find.textContaining(file),
              pdf == file ? findsOneWidget : findsNothing,
            );
          }
          expect(t.takeException(), isNull);
        }

        await tap(find.text('Tiling'));
        check('Alpha', 'first.pdf');
        for (int i = 0; i < 2; i++) {
          await seek('Beta');
          check('Beta', 'second.pdf');
          await seek('Gamma');
          check('Gamma', null);
          await seek('Alpha');
          check('Alpha', 'first.pdf');
        }
        expect(api.files, isEmpty);
        for (int i = 0; i < 4; i++) {
          await tap(find.text('PDF attachment'), wait: false);
          expect(find.byType(CloseButton), findsOneWidget);
          expect(api.files.last, 'first.pdf');
          if (i.isEven) {
            await t.tap(find.byType(CloseButton));
          } else if (desktop) {
            await t.sendKeyEvent(LogicalKeyboardKey.escape);
          } else {
            await t.binding.handlePopRoute();
          }
          await t.pumpAndSettle();
          check('Alpha', 'first.pdf');
        }
        await seek('Beta');
        await tap(find.text('PDF attachment'), wait: false);
        for (final job in api.pending.take(4)) {
          job.completeError(const ApiFailure('Stale page'));
        }
        await t.pump();
        expect(find.textContaining('Stale page'), findsNothing);
        await t.tap(find.byType(CloseButton));
        await t.pumpAndSettle();
        await seek('Gamma');
        check('Gamma', null);
        await tap(find.byType(BackButton).first);
        await tap(find.text('Other course'));
        api.pending.last.completeError(const ApiFailure('Stale page'));
        await t.pumpAndSettle();
        check('Other title', 'other.pdf');
        expect(find.textContaining('Stale page'), findsNothing);
        await tap(find.byType(BackButton).first);
        await tap(find.text('Tiling'));
        api.delayedSave = Completer<void>();
        await seek('Beta');
        await seek('Gamma');
        api.delayedSave!.complete();
        await t.pumpAndSettle();
        check('Gamma', null);
        expect(api.positions.last, 'Gamma');
        await t.pumpWidget(const SizedBox());
      },
      variant: TargetPlatformVariant.only(
        desktop ? TargetPlatform.windows : TargetPlatform.android,
      ),
    );
  }
}
