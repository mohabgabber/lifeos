import 'dart:convert';
import 'dart:typed_data';

import 'package:archive/archive.dart';
import 'package:lifeos/api.dart';
import 'package:lifeos/finance_statement.dart';
import 'package:flutter_test/flutter_test.dart';

Uint8List statementBook({
  String formula = '',
  String hidden = '',
  bool use1904 = false,
}) {
  final book = Archive();
  book.addFile(
    ArchiveFile.string(
      'xl/workbook.xml',
      '<workbook xmlns:r="urn:rel"><workbookPr date1904="${use1904 ? 1 : 0}"/><sheets><sheet r:id="a"/></sheets></workbook>',
    ),
  );
  book.addFile(
    ArchiveFile.string(
      'xl/_rels/workbook.xml.rels',
      '<Relationships><Relationship Id="a" Target="worksheets/sheet1.xml"/></Relationships>',
    ),
  );
  book.addFile(
    ArchiveFile.string(
      'xl/worksheets/sheet1.xml',
      '''<worksheet><sheetData>
   <row><c r="A1" t="inlineStr"><is><t>Date</t></is></c><c r="B1" t="inlineStr"><is><t>Amount</t></is></c></row>
   <row $hidden><c r="A2"><v>${use1904 ? 0 : 61}</v></c><c r="B2">$formula<v>23</v></c></row></sheetData></worksheet>''',
    ),
  );
  return Uint8List.fromList(ZipEncoder().encode(book));
}

void main() {
  test('interactive Excel import uses confirmed cached results without executing formulas', () async {
    final bytes = statementBook(formula: '<f>1+22</f>');
    final result = await stageStatement(
      (name: 'demo.xlsx', bytes: bytes),
      chooseSheet: (v) async {
        expect(v.formulas, isTrue);
        return (sheet: v.names.single, header: 1, cached: true);
      },
    );
    expect(utf8.decode(result!.bytes), contains('"23"'));
    expect(
      await stageStatement((
        name: 'demo.xlsx',
        bytes: bytes,
      ), chooseSheet: (_) async => null),
      isNull,
    );
  });
  test(
    'Statement import supports plain values and either workbook date system',
    () async {
      for (final old in [true, false]) {
        final result = await statementUpload((
          name: 'test.xlsx',
          bytes: statementBook(use1904: old),
        ));
        expect(
          utf8.decode(result.bytes),
          contains(old ? '1904-01-01' : '1900-03-01'),
        );
      }
    },
  );
  test('Statement import rejects formulas and hidden rows', () async {
    for (final bytes in [
      statementBook(formula: '<f>1+22</f>'),
      statementBook(hidden: 'hidden="1"'),
    ]) {
      await expectLater(
        statementUpload((name: 'test.xlsx', bytes: bytes)),
        throwsA(isA<ApiFailure>()),
      );
    }
  });
  test('Statement dates skip ambiguous rows and balances, and preserve three-decimal currencies', () {
    final rows = statementDebits([
      '19/01/2026 Shop EGP 15.00 DR',
      '01/19/2026 Service KWD 1.125 DEBIT',
      '03/04/2026 Service 25.00 DR',
      '2026-01-05 Opening balance EGP 100.00 DR',
      '2026-01-05 Store EGP 12.345 DR',
    ]);
    expect(rows.skip(1), [
      ['2026-01-19', 'Shop', '15.00', 'EGP'],
      ['2026-01-19', 'Service', '1.125', 'KWD'],
    ]);
  });
  test('PDF staging excludes credits and balances', () {
    final rows = statementDebits([
      '2026-12-01 Bookshop EGP 1,050.50 DR',
      '2026-12-02 Coffee -34.99',
      '2026-12-03 Payroll USD 100.00 CR',
      '2026-12-03 Other -100.00 3,900.00',
      '2026-12-04 Balance 300.00',
      '2026-12-05 Ambiguous 99.00 3,900.00 DR',
    ]);
    expect(rows.skip(1), [
      ['2026-12-01', 'Bookshop', '1050.50', 'EGP'],
      ['2026-12-02', 'Coffee', '34.99', ''],
    ]);
  });
}
