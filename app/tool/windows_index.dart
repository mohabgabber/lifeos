import 'dart:convert';
import 'dart:io';

import 'package:lifeos/windows_blocks.dart';

Future<void> main(List<String> args) async {
  if (args.length == 2 && args.first == 'verify') {
    final manifest = jsonDecode(await File(args.last).readAsString());
    if (verifiedSetupMap(manifest) == null) {
      throw const FormatException('Signed Windows block index is invalid');
    }
    return;
  }
  final file = File(args.single);
  final map = encodeSetupMap(await indexSetup(file));
  decodeSetupMap(map, await file.length());
  stdout.writeln(map);
}
