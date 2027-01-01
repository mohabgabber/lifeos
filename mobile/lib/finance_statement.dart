import 'dart:convert';
import 'dart:isolate';
import 'dart:math' as math;
import 'dart:ui' as ui;
import 'dart:typed_data';

import 'package:archive/archive.dart';
import 'package:crypto/crypto.dart';
import 'package:pdfrx/pdfrx.dart' as pdf;
import 'package:xml/xml.dart';

import 'api.dart';

const _tooLarge = ApiFailure(
  'Use a statement under 8 MiB with up to 1,000 rows. Export a shorter period or use CSV.',
);

String _csvLine(List<String> row) =>
    row.map((v) => '"${v.replaceAll('"', '""')}"').join(',');

Upload _table(List<List<String>> table) {
  if (table.length < 2) {
    throw const ApiFailure(
      'No readable expense rows. Select CSV or a workbook with a header and dated entries.',
    );
  }
  if (table.length > 1001) {
    throw _tooLarge;
  }
  final text = table.map(_csvLine).join('\n');
  final bytes = Uint8List.fromList(utf8.encode(text));
  if (bytes.length > 512 * 1024) {
    throw _tooLarge;
  }
  return (name: 'statement.csv', bytes: bytes);
}

// Never evaluate formulas. Cached values require the user's explicit consent.
typedef SheetChoice = ({String sheet, int header, bool cached});
typedef SheetPreview = ({List<String> names, bool formulas});

({Upload? file, SheetPreview? preview}) _workbook(
  Uint8List bytes,
  SheetChoice? choice,
  bool interactive,
) {
  final archive = ZipDecoder().decodeBytes(bytes);
  final names = <String>{};
  int expanded = 0;
  for (final file in archive.files) {
    final name = file.name.toLowerCase();
    if (!names.add(name) ||
        file.size < 0 ||
        name.contains('..') ||
        file.isSymbolicLink ||
        name.contains('vbaproject') ||
        name.startsWith('xl/externallinks/')) {
      throw const ApiFailure(
        'Export a plain workbook without macros, duplicate entries or external links.',
      );
    }
    if ((expanded += file.size) > 12000000) {
      throw _tooLarge;
    }
  }
  if (archive.files.length > 256 ||
      archive.files.any((v) => v.size > 4000000)) {
    throw _tooLarge;
  }
  XmlDocument read(String name) {
    final part = archive.findFile(name);
    if (part == null || !part.isFile) {
      throw const FormatException();
    }
    final raw = utf8.decode(part.content);
    if (raw.length > 4000000 ||
        raw.contains('<!DOCTYPE') ||
        raw.contains('<!ENTITY')) {
      throw const FormatException();
    }
    return XmlDocument.parse(raw);
  }

  final workbook = read('xl/workbook.xml');
  final sheets = workbook
      .findAllElements('sheet')
      .where((s) => [null, 'visible'].contains(s.getAttribute('state')))
      .toList();
  final sheetNames = sheets
      .map((s) => s.getAttribute('name') ?? 'Sheet 1')
      .toList();
  if (sheets.isEmpty ||
      sheetNames.toSet().length != sheets.length ||
      sheetNames.any((v) => v.isEmpty || v.length > 128)) {
    throw const ApiFailure(
      'Choose a workbook with visible, uniquely named sheets.',
    );
  }
  if (interactive && choice == null) {
    final formulas = archive.files.any(
      (f) =>
          f.isFile &&
          f.name.startsWith('xl/worksheets/') &&
          f.name.endsWith('.xml') &&
          RegExp(r'<f[\s/>]').hasMatch(utf8.decode(f.content)),
    );
    return (file: null, preview: (names: sheetNames, formulas: formulas));
  }
  if (choice == null && sheets.length != 1) {
    throw const ApiFailure('Select the worksheet to preview.');
  }
  final sheet = sheets[choice == null ? 0 : sheetNames.indexOf(choice.sheet)];
  final link = read('xl/_rels/workbook.xml.rels')
      .findAllElements('Relationship')
      .singleWhere((r) => r.getAttribute('Id') == sheet.getAttribute('r:id'));
  if (link.getAttribute('TargetMode') == 'External') {
    throw const FormatException();
  }
  final path = link.getAttribute('Target')!;
  if (!RegExp(r'^(?:/xl/)?worksheets/sheet\d+\.xml$').hasMatch(path)) {
    throw const FormatException();
  }
  final strings = archive.findFile('xl/sharedStrings.xml') == null
      ? <String>[]
      : read('xl/sharedStrings.xml')
            .findAllElements('si')
            .map((v) => v.innerText)
            .toList();
  final xml = read(path.startsWith('/') ? path.substring(1) : 'xl/$path');
  final rows = <List<String>>[];
  final date1904 = workbook
      .findAllElements('workbookPr')
      .any((e) => ['1', 'true'].contains(e.getAttribute('date1904')));
  int total = 0;
  int rowIndex = 0;
  for (final r in xml.findAllElements('row')) {
    rowIndex = int.tryParse(r.getAttribute('r') ?? '') ?? rowIndex + 1;
    if (rowIndex < (choice?.header ?? 1)) {
      continue;
    }
    if (['1', 'true'].contains(r.getAttribute('hidden'))) {
      throw const ApiFailure('Unhide all statement rows before importing.');
    }
    final used = <int>{};
    final cells = List<String>.filled(
      rows.isEmpty ? 128 : rows.first.length,
      '',
    );
    int last = 0;
    for (final c in r.findElements('c')) {
      if (c.getElement('f') != null &&
          (choice?.cached != true ||
              (c.getElement('v')?.innerText ?? '').isEmpty)) {
        throw const ApiFailure(
          'Recalculate and save the workbook, then allow cached values or export a CSV.',
        );
      }
      final ref = RegExp(r'^([A-Z]{1,2})\d+$')
          .firstMatch(c.getAttribute('r') ?? '')!;
      final col = ref[1]!.codeUnits.fold(0, (n, v) => n * 26 + v - 64);
      if (!used.add(col)) {
        throw const FormatException();
      }
      final kind = c.getAttribute('t');
      if (kind == 'e') {
        throw const ApiFailure(
          'A cell contains an Excel error. Fix it before importing.',
        );
      }
      String value = c.getElement('v')?.innerText ?? '';
      if (kind == 's') {
        value = strings[int.parse(value)];
      }
      if (kind == 'inlineStr') {
        value = c.getElement('is')?.innerText ?? '';
      }
      if (value.isEmpty) {
        continue;
      }
      if (col > cells.length ||
          value.length > 4000 ||
          (total += value.length) > 512 * 1024) {
        throw _tooLarge;
      }
      if (rows.isNotEmpty &&
          [
            'date',
            'transaction date',
            'posting date',
            'booking date',
          ].contains(rows.first[col - 1].trim().toLowerCase()) &&
          [null, 'n'].contains(kind)) {
        final n = double.tryParse(value);
        if (n != null &&
            n.isFinite &&
            n >= (date1904 ? 0 : 61) &&
            n < (date1904 ? 2957004 : 2958466)) {
          value = (date1904 ? DateTime.utc(1904) : DateTime.utc(1899, 12, 30))
              .add(Duration(days: n.floor()))
              .toIso8601String()
              .substring(0, 10);
        }
      }
      cells[col - 1] = value;
      if (last < col) {
        last = col;
      }
    }
    if (last == 0) {
      continue;
    }
    rows.add(rows.isEmpty ? cells.take(last).toList() : cells);
    if (rows.length > 1001) {
      throw _tooLarge;
    }
  }
  return (file: _table(rows), preview: null);
}

// Only an explicitly marked debit can be an expense. A trailing balance,
// credit or ambiguous amount must never be interpreted as a debit.
List<List<String>> statementDebits(Iterable<String> lines) {
  final result = <List<String>>[
    ['Date', 'Description', 'Amount', 'Currency'],
  ];
  final pattern = RegExp(
    r'^(\d{4}[-/]\d{1,2}[-/]\d{1,2}|\d{1,2}[-/]\d{1,2}[-/]\d{4})\s+(.{1,180}?)\s+(?:([A-Z]{3})\s+)?(-?)(\d{1,3}(?:,\d{3})*|\d+)\.(\d{2,3})\s*(DR|CR|DEBIT|CREDIT)?$',
    caseSensitive: false,
  );
  for (final line in lines) {
    if (line.length > 300) {
      continue;
    }
    final m = pattern.firstMatch(line.trim());
    if (m == null) {
      continue;
    }
    String date = m[1]!;
    final parts = date.split(RegExp(r'[-/]'));
    if (parts.first.length != 4) {
      final a = int.parse(parts.first), b = int.parse(parts[1]);
      if (a <= 12 && b <= 12 && a != b) {
        continue;
      }
      final month = a > 12 ? b : a, day = a > 12 ? a : b;
      date =
          "${parts[2]}-${month.toString().padLeft(2, '0')}-${day.toString().padLeft(2, '0')}";
    }
    if (m[6]!.length == 3 &&
        !{'KWD', 'BHD', 'JOD', 'OMR', 'TND'}.contains(m[3]?.toUpperCase())) {
      continue;
    }
    if (RegExp(
      r'\b(balance|opening balance|closing balance|brought forward)\b',
      caseSensitive: false,
    ).hasMatch(m[2]!)) {
      continue;
    }
    final marker = m[7]?.toUpperCase();
    if (marker == 'CR' ||
        marker == 'CREDIT' ||
        (m[4] != '-' && marker != 'DR' && marker != 'DEBIT')) {
      continue;
    }
    if (RegExp(r'\d[,.]\d{2,3}(?:\s|$)').hasMatch(m[2]!)) {
      continue;
    }
    result.add([
      date,
      m[2]!,
      "${m[5]!.replaceAll(',', '')}.${m[6]}",
      m[3]?.toUpperCase() ?? '',
    ]);
    if (result.length > 1001) {
      throw _tooLarge;
    }
  }
  return result;
}

Future<List<List<String>>> _parseStatementLines(List<String> lines) =>
    Isolate.run(() => statementDebits(lines));

Future<Upload> _sheetUpload(Uint8List bytes, SheetChoice choice) =>
    Isolate.run(() => _workbook(bytes, choice, true).file!);
Future<({Upload? file, SheetPreview? preview})> _inspectBook(
  Uint8List bytes,
  bool interactive,
) => Isolate.run(() => _workbook(bytes, null, interactive));

Future<Upload?> stageStatement(
  Upload file, {
  Future<SheetChoice?> Function(SheetPreview)? chooseSheet,
  Future<bool> Function(int)? approveScan,
  Future<String> Function(Upload)? scanPage,
}) async {
  if (file.bytes.length > 8 * 1024 * 1024) {
    throw _tooLarge;
  }
  final ext = file.name.toLowerCase().split('.').last;
  if (ext == 'csv') {
    if (file.bytes.length > 512 * 1024) {
      throw const ApiFailure('Export a CSV up to 512 KiB.');
    }
    return file;
  }
  try {
    if (ext == 'xlsx') {
      final inspected = await _inspectBook(file.bytes, chooseSheet != null);
      if (inspected.file != null) return inspected.file;
      final selected = await chooseSheet!(inspected.preview!);
      return selected == null ? null : await _sheetUpload(file.bytes, selected);
    }
    if (ext != 'pdf') {
      throw const ApiFailure('Choose a CSV, XLSX or PDF statement.');
    }
    await pdf.pdfrxFlutterInitialize();
    final doc = await pdf.PdfDocument.openData(
      file.bytes,
      sourceName: sha256.convert(file.bytes).toString(),
    );
    try {
      if (doc.pages.length > 50) {
        throw const ApiFailure('Choose a PDF with up to 50 pages.');
      }
      final lines = <String>[];
      final scanned = <pdf.PdfPage>[];
      int characters = 0;
      for (final page in doc.pages) {
        final text = (await page.loadText())?.fullText ?? '';
        if (text.trim().length < 16) {
          scanned.add(page);
          continue;
        }
        if ((characters += text.length) > 1000000) {
          throw _tooLarge;
        }
        lines.addAll(const LineSplitter().convert(text));
      }
      if (scanned.isNotEmpty) {
        if (scanned.length > 20 || scanPage == null || approveScan == null) {
          throw const ApiFailure('Choose up to 20 scanned pages or use CSV.');
        }
        if (!await approveScan(scanned.length)) return null;
        for (final page in scanned) {
          final scale = math.min(
            2100 / page.width,
            math.sqrt(5400000 / (page.width * page.height)),
          );
          final raster = await page.render(
            fullWidth: page.width * scale,
            fullHeight: page.height * scale,
          );
          if (raster == null) {
            throw const ApiFailure('Unable to read a scanned page.');
          }
          try {
            final image = await raster.createImage();
            try {
              final bytes = await image.toByteData(
                format: ui.ImageByteFormat.png,
              );
              if (bytes == null || bytes.lengthInBytes > 10 << 20) {
                throw _tooLarge;
              }
              final text = await scanPage((
                name: 'page.png',
                bytes: bytes.buffer.asUint8List(
                  bytes.offsetInBytes,
                  bytes.lengthInBytes,
                ),
              ));
              if ((characters += text.length) > 1000000) throw _tooLarge;
              lines.addAll(const LineSplitter().convert(text));
            } finally {
              image.dispose();
            }
          } finally {
            raster.dispose();
          }
        }
      }
      final rows = await _parseStatementLines(lines);
      if (rows.length == 1) {
        throw const ApiFailure(
          'No marked debits found. Use a text PDF with ISO dates and negative or DR amounts, or export a CSV statement.',
        );
      }
      return _table(rows);
    } finally {
      await doc.dispose();
    }
  } on ApiFailure {
    rethrow;
  } catch (_) {
    throw const ApiFailure(
      'Unable to extract a simple statement. Export a CSV with dates, descriptions and positive expense amounts.',
    );
  }
}

Future<Upload> statementUpload(Upload file) async =>
    (await stageStatement(file))!;
