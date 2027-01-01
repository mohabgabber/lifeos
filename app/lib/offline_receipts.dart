part of 'main.dart';

const _receiptBlock = 1 << 20;

Json _scanAccess(Json meta, DateTime lease) => {
  'app': 'receipts',
  'id': meta['id'],
  'key': meta['secret'],
  'size': meta['size'],
  'until': lease.millisecondsSinceEpoch,
};

// The encrypted journal keeps only metadata and the independent file key.
// A photo never enters preferences, device backups or media playback grants.
Future<void> writeReceiptBlocks(
  Json meta,
  Uint8List bytes,
  DateTime lease,
  bool Function() valid,
) async {
  final grant = _scanAccess(meta, lease);
  const bridge = LedgerApi.scanChannel;
  try {
    if (!valid() ||
        bytes.isEmpty ||
        bytes.length > 10 * 1024 * 1024 ||
        bytes.length != meta['size']) {
      throw const ApiFailure('Choose a receipt up to 10 MiB.');
    }
    if (await bridge.invokeMethod<bool>('prepare', grant) != true) {
      throw const ApiFailure('Unable to save the scan.');
    }
    for (int offset = 0; offset < bytes.length; offset += _receiptBlock) {
      if (!valid()) throw const ApiFailure('Reopen Finance to continue.');
      final block = Uint8List.sublistView(
        bytes,
        offset,
        math.min(bytes.length, offset + _receiptBlock),
      );
      if (await bridge.invokeMethod<bool>('store', {
            ...grant,
            'part': offset ~/ _receiptBlock,
            'bytes': block,
          }) !=
          true) {
        throw const ApiFailure('Unable to save the scan.');
      }
    }
  } catch (_) {
    try {
      await bridge.invokeMethod('delete', {
        'app': 'receipts',
        'id': meta['id'],
      });
    } catch (_) {
      /* Pruned when the encrypted journal opens again. */
    }
    throw ApiFailure(
      _t('Receipt storage is unavailable. Reopen Finance to try again.'),
    );
  }
}

Future<Upload> readReceiptBlocks(
  Json meta,
  DateTime lease,
  bool Function() valid,
) async {
  final grant = _scanAccess(meta, lease);
  final int size = meta['size'];
  if (size < 1 || size > 10 * 1024 * 1024) {
    throw const ApiFailure('Invalid receipt size.');
  }
  final out = Uint8List(size);
  try {
    for (int offset = 0; offset < size; offset += _receiptBlock) {
      if (!valid()) throw const ApiFailure('Reopen Finance to continue.');
      final data = await LedgerApi.scanChannel.invokeMethod<Uint8List>(
        'bookBlock',
        {...grant, 'part': offset ~/ _receiptBlock},
      );
      if (data == null ||
          data.length != math.min(_receiptBlock, size - offset)) {
        throw const ApiFailure('Missing receipt data.');
      }
      out.setRange(offset, offset + data.length, data);
    }
    if (!valid() || sha256.convert(out).toString() != meta['sha256']) {
      throw const ApiFailure('Receipt checksum failed.');
    }
    return (name: meta['name'] as String, bytes: out);
  } catch (_) {
    throw ApiFailure(
      _t(
        'The receipt could not be verified. The local copy is still available.',
      ),
    );
  }
}

extension _SavedReceipts on _DashboardState {
  Future<void> storeReceipt(Upload upload, Map<String, String> fields) async {
    if (!canQueue || fields['scanDevice'] != api.syncDevice) {
      throw const ApiFailure('Reopen Finance to continue.');
    }
    final id = sha256.convert(utf8.encode(fields['scanKey']!)).toString();
    final random = math.Random.secure();
    final meta = <String, dynamic>{
      'id': id,
      'name': upload.name,
      'size': upload.bytes.length,
      'fields': fields,
      'secret': base64.encode(List.generate(32, (_) => random.nextInt(256))),
      'sha256': sha256.convert(upload.bytes).toString(),
      'created': DateTime.now().toUtc().toIso8601String(),
    };
    await readOutbox(scan: meta, bytes: upload.bytes);
    if (!canQueue || !localReceipts.any((r) => r['id'] == id)) {
      throw ApiFailure(
        _t('Receipt storage is unavailable. Reopen Finance to try again.'),
      );
    }
  }

  Future<void> resumeReceipt(Json meta) async {
    final guard = scopeGuard();
    final revision = ++_uploadRevision;
    final fields = Map<String, String>.from(meta['fields'] as Json);
    bool current() => guard() && !masked && revision == _uploadRevision;
    bool valid() =>
        current() &&
        canQueue &&
        api.syncDevice == fields['scanDevice'] &&
        data['sync']?['scanWrites'] == true &&
        localReceipts.any((r) => r['id'] == meta['id']);
    if (!valid()) return;
    await run(() async {
      final upload = await readReceiptBlocks(meta, lease!, valid);
      if (!valid()) return;
      final result = await api.upload('documents', upload, fields);
      if (!valid()) return;
      final Json document = result['document'];
      if (!owns(document) || document['sha256'] != meta['sha256']) {
        throw ApiFailure(
          _t(
            'The receipt could not be verified. The local copy is still available.',
          ),
        );
      }
      await readOutbox(removeScan: meta['id']);
      if (current()) await finishReceipt(upload, result, true, current);
    });
  }

  List<Widget> receiptShelf() {
    if (!canQueue || localReceipts.isEmpty) return [];
    return [
      section(_t('Receipts on this device'), [
        Text(
          _t(
            'Read when connected. Nothing posts until you review and confirm. Signing out removes local copies.',
          ),
          style: muted,
        ),
        for (final item in localReceipts) ...[
          const Divider(),
          Text(item['name'], style: labelStyle),
          Text(
            '${_localStamp(DateTime.parse(item['created']))} · ${((item['size'] as int) + 1023) ~/ 1024} KB',
            style: muted,
          ),
          Wrap(
            spacing: 8,
            children: [
              TextButton.icon(
                onPressed: loading || data['sync']?['scanWrites'] != true
                    ? null
                    : () => resumeReceipt(item),
                icon: const Icon(Icons.document_scanner_outlined),
                label: Text(_t('Read receipt')),
              ),
              TextButton(
                onPressed: loading
                    ? null
                    : () async {
                        final guard = scopeGuard();
                        final ok = await confirm(
                          context,
                          _t('Discard'),
                          _t(
                            'Remove this local receipt? A copy already uploaded will stay in Documents.',
                          ),
                          proceed: _t('Discard'),
                        );
                        if (ok && guard() && canQueue) {
                          await run(() => readOutbox(removeScan: item['id']));
                        }
                      },
                child: Text(_t('Discard')),
              ),
            ],
          ),
        ],
      ]),
    ];
  }
}
