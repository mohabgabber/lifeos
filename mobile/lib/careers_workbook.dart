import 'dart:convert';
import 'dart:typed_data';

import 'package:archive/archive.dart';
import 'package:xml/xml.dart';

import 'api.dart';
import 'careers_analysis.dart';

/// These labels and their order mirror the cross-platform Meridian template.
/// Only constant numeric Assumptions cells are imported, never executable
/// formulas, external links, embedded objects, or user-provided outputs.
const _inputs = {
  'fx': 'EGP per USD',
  'exposure': 'USD debt · m',
  'insurance': 'Insurance gain · EGP m',
  'rent': 'Rent uplift · EGP m',
  'maintenance': 'Catch-up capex · EGP m',
  'multiple': 'EV / EBITDA',
  'stake': 'Stake · %',
  'wacc': 'WACC · %',
  'terminal': 'Terminal growth · %',
  'tax': 'Tax rate · %',
  'synergy': 'Gross synergies · EGP m',
  'leakage': 'Annual leakage · EGP m',
  'integration': 'Integration · EGP m',
  'growth': 'Sales growth · %',
};
const meridianBytes = 8000000;
Json meridianInputs(Uint8List bytes) {
  if (bytes.length > meridianBytes) {
    throw const ApiFailure('Choose a Meridian workbook under 8 MB.');
  }
  try {
    final archive = ZipDecoder().decodeBytes(bytes);
    if (archive.files.length > 512) throw const FormatException();
    XmlDocument part(String path) {
      final file = archive.findFile(path);
      if (file == null || file.size > 1000000 || !file.isFile) {
        throw const FormatException();
      }
      final raw = utf8.decode(file.content);
      if (raw.contains('<!DOCTYPE') ||
          raw.contains('<!ENTITY') ||
          raw.length > 1000000) {
        throw const FormatException();
      }
      return XmlDocument.parse(raw);
    }

    final sheet = part('xl/workbook.xml')
        .findAllElements('sheet')
        .singleWhere((s) => s.getAttribute('name') == 'Assumptions');
    final id = sheet.getAttribute('r:id');
    if (id == null) throw const FormatException();
    final link = part('xl/_rels/workbook.xml.rels')
        .findAllElements('Relationship')
        .singleWhere((r) => r.getAttribute('Id') == id);
    final path = link.getAttribute('Target')!;
    if (!RegExp(r'^(?:/xl/)?worksheets/sheet\d+\.xml$').hasMatch(path)) {
      throw const FormatException();
    }
    final data = part(path.startsWith('/') ? path.substring(1) : 'xl/$path');
    final values = {
      for (final cell in data.findAllElements('c'))
        cell.getAttribute('r'): cell,
    };
    final strings = archive.findFile('xl/sharedStrings.xml') == null
        ? <String>[]
        : part('xl/sharedStrings.xml')
              .findAllElements('si')
              .map((s) => s.innerText)
              .toList();
    final parsed = <String, dynamic>{};
    for (final (i, e) in _inputs.entries.indexed) {
      final name = values['A${i + 2}']!, number = values['B${i + 2}']!;
      final label = name.getAttribute('t') == 's'
          ? strings[int.parse(name.innerText)]
          : name.innerText;
      if (label != e.value ||
          number.getElement('f') != null ||
          ![null, 'n'].contains(number.getAttribute('t'))) {
        throw const FormatException();
      }
      final x = double.parse(number.getElement('v')!.innerText);
      final (_, _, lo, hi, _) = MeridianModel.fields[e.key]!;
      if (!x.isFinite || x < lo || x > hi) {
        throw ApiFailure('${e.value} must be between $lo and $hi.');
      }
      parsed[e.key] = x;
    }
    return parsed;
  } on ApiFailure {
    rethrow;
  } catch (_) {
    throw const ApiFailure(
      'Use the original Assumptions sheet from a Meridian export. Enter numbers only in column B.',
    );
  }
}

Uint8List meridianXlsx(MeridianModel model) {
  const ns = 'http://schemas.openxmlformats.org/spreadsheetml/2006/main';
  const rel =
      'http://schemas.openxmlformats.org/officeDocument/2006/relationships';
  const pkg = 'http://schemas.openxmlformats.org/package/2006';
  const sheets = ['Valuation', 'Assumptions', 'DCF'];
  final archive = Archive();
  void add(String file, String xml) => archive.addFile(
    ArchiveFile.string(file, '<?xml version="1.0" encoding="UTF-8"?>$xml'),
  );
  String each(String Function(int, String) fn) =>
      sheets.indexed.map((t) => fn(t.$1 + 1, t.$2)).join();
  final sheetsXml = each(
    (n, s) => '<sheet name="$s" sheetId="$n" r:id="rId$n"/>',
  );
  final relationships = each(
    (n, s) =>
        '<Relationship Id="rId$n" Type="$rel/worksheet" Target="worksheets/sheet$n.xml"/>',
  );
  final overrides = each(
    (n, s) =>
        '<Override PartName="/xl/worksheets/sheet$n.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>',
  );
  add(
    '[Content_Types].xml',
    '<Types xmlns="$pkg/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>$overrides</Types>',
  );
  add(
    '_rels/.rels',
    '<Relationships xmlns="$pkg/relationships"><Relationship Id="rId1" Type="$rel/officeDocument" Target="xl/workbook.xml"/></Relationships>',
  );
  add(
    'xl/workbook.xml',
    '<workbook xmlns="$ns" xmlns:r="$rel"><sheets>$sheetsXml</sheets><calcPr fullCalcOnLoad="1"/></workbook>',
  );
  add(
    'xl/_rels/workbook.xml.rels',
    '<Relationships xmlns="$pkg/relationships">$relationships<Relationship Id="rId4" Type="$rel/styles" Target="styles.xml"/></Relationships>',
  );
  add('xl/styles.xml', '''<styleSheet xmlns="$ns">
 <fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><color rgb="FF9AFFDA"/><sz val="11"/><name val="Calibri"/></font></fonts>
 <fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FF0F2636"/><bgColor indexed="64"/></patternFill></fill></fills>
 <borders count="1"><border/></borders>
 <cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>
 <cellXfs count="3"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="0" fontId="1" fillId="2" borderId="0" xfId="0" applyFill="1" applyFont="1"/><xf numFmtId="4" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/></cellXfs>
 <cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>
 </styleSheet>''');
  String text(String ref, String label, {bool head = false}) =>
      '<c r="$ref" t="inlineStr" s="${head ? 1 : 0}"><is><t>${const HtmlEscape().convert(label)}</t></is></c>';
  String cell(String ref, num value, [String? formula]) =>
      '<c r="$ref" s="2">${formula == null ? '' : '<f>$formula</f>'}<v>$value</v></c>';
  String row(int n, List<String> cells) => '<row r="$n">${cells.join()}</row>';
  void write(int index, List<String> header, List<String> lines) {
    final labels = row(1, [
      for (final (j, v) in header.indexed)
        text('${'ABCDEF'[j]}1', v, head: true),
    ]);
    add(
      'xl/worksheets/sheet$index.xml',
      '<worksheet xmlns="$ns"><sheetViews><sheetView workbookViewId="0"><pane xSplit="1" ySplit="1" topLeftCell="B2" activePane="bottomRight" state="frozen"/></sheetView></sheetViews><cols><col min="1" max="1" width="39" customWidth="1"/><col min="2" max="6" width="18" customWidth="1"/></cols><sheetData>$labels${lines.join()}</sheetData></worksheet>',
    );
  }

  write(
    2,
    ['Project Meridian · Inputs', 'Value'],
    [
      for (final (i, e) in _inputs.entries.indexed)
        row(i + 2, [
          text('A${i + 2}', e.value),
          cell('B${i + 2}', model[e.key]),
        ]),
    ],
  );
  final base = MeridianModel({});
  final metrics = [
    ('EGP per USD', base['fx'], model['fx'], 'Assumptions!B2'),
    ('USD debt · m', base['exposure'], model['exposure'], 'Assumptions!B3'),
    (
      'Recurring EBITDA',
      base.ebitda,
      model.ebitda,
      '540-Assumptions!B4-Assumptions!B5',
    ),
    ('EV / EBITDA', base['multiple'], model['multiple'], 'Assumptions!B7'),
    ('Enterprise value', base.enterprise, model.enterprise, 'C4*C5'),
    ('Net debt', base.netDebt, model.netDebt, 'C2*C3+190-200'),
    ('Maximum bid', base.bid, model.bid, 'C6-C7-Assumptions!B6'),
    ('Stake price', base.price, model.price, 'C8*Assumptions!B8/100'),
    ('Standalone DCF', base.dcf!, model.dcf!, 'SUM(DCF!B8:F8)+DCF!B9'),
    (
      'Synergy PV',
      base.synergyPV,
      model.synergyPV,
      '(Assumptions!B12-Assumptions!B13)*(100-Assumptions!B11)/Assumptions!B9-Assumptions!B14',
    ),
  ];
  write(
    1,
    ['FrostBridge Logistics · EGP m', 'Base', 'Scenario', 'Change'],
    [
      for (final (i, (label, b, v, fn)) in metrics.indexed)
        row(i + 2, [
          text('A${i + 2}', label),
          cell('B${i + 2}', b),
          cell('C${i + 2}', v, fn),
          cell('D${i + 2}', v - b, 'C${i + 2}-B${i + 2}'),
        ]),
    ],
  );
  String formula(int year, int n) {
    final c = 'BCDEF'[year], prev = year == 0 ? '3600' : '${'ABCDE'[year]}2';
    return [
      '$prev*(1+Assumptions!B15/100)',
      '${c}2*Valuation!C4/3600',
      '${c}2*0.04',
      '${c}2*0.05',
      '(${c}2-$prev)*0.12',
      '(${c}3-${c}4)*(1-Assumptions!B11/100)+${c}4-${c}5-${c}6',
      '${c}7/(1+Assumptions!B9/100)^${year + 1}',
    ][n];
  }

  final forecast = model.forecasts;
  const names = [
    'Revenue',
    'EBITDA',
    'D&A',
    'Capex',
    'Δ working capital',
    'Free cash flow',
    'Present value',
  ];
  write(
    3,
    ['Free cash flow · EGP m', 'Y1', 'Y2', 'Y3', 'Y4', 'Y5'],
    [
      for (final (n, label) in names.indexed)
        row(n + 2, [
          text('A${n + 2}', label),
          for (final (year, record) in forecast.indexed)
            cell('${'BCDEF'[year]}${n + 2}', record[label], formula(year, n)),
        ]),
      row(9, [
        text('A9', 'Terminal PV'),
        cell(
          'B9',
          model.terminalPV!,
          'F2*((1+Assumptions!B10/100)*((Valuation!C4/3600-0.04)*(1-Assumptions!B11/100)-0.01)-Assumptions!B10/100*0.12)/(Assumptions!B9/100-Assumptions!B10/100)/(1+Assumptions!B9/100)^5',
        ),
      ]),
    ],
  );
  return Uint8List.fromList(ZipEncoder().encode(archive));
}
