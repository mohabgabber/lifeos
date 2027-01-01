part of 'hobbies.dart';

const _notesDigest =
    '8fca5ebd9db1c4a57f24f820af6ffee52d960d889585c0eb048b716faa748e41';
const _notesSize = 2256;

Map<String, CampaignPack> decodeFieldNotes(List<int> bytes) {
  if (bytes.length != _notesSize ||
      sha256.convert(bytes).toString() != _notesDigest) {
    throw const ApiFailure('The puzzle file is incomplete. Download it again.');
  }
  final Json data = jsonDecode(utf8.decode(bytes));
  if (data['schema'] != 1 || data.length != originalCampaigns.length + 1) {
    throw const FormatException();
  }
  final all = <String, CampaignPack>{};
  for (final p in originalCampaigns) {
    final List row = data[p.id];
    final extra = CampaignScene(
      row[0],
      row[1],
      row[2],
      List<String>.from(row[3]),
      List<int>.from(row[4]),
      row[5],
      row[6],
      row[7],
    );
    final pack = CampaignPack(
      p.id,
      p.name,
      p.genre,
      p.icon,
      p.color,
      [...p.scenes, extra],
      p.fork,
      p.routes,
      p.ends,
    );
    if (!pack.valid) {
      throw const FormatException();
    }
    all[p.id] = pack;
  }
  return all;
}

class _CampaignArchive extends ChangeNotifier {
  _CampaignArchive(this.api, this.book);
  final LedgerApi api;
  final ExperienceBook book;
  Map<String, CampaignPack> packs = const {};
  int received = 0;
  bool busy = true, closed = false;
  String problem = '';
  String get key => '${book.key}-field-notes-v1';
  bool get active => !closed && book.active();
  @override
  void dispose() {
    closed = true;
    super.dispose();
  }

  Future<void> prepare({bool fetch = false}) async {
    if (fetch && busy || !active) {
      return;
    }
    busy = true;
    problem = '';
    notifyListeners();
    final origin = api.origin, token = api.token;
    bool current() => active && token == api.token && origin == api.origin;
    try {
      final stored = await LedgerApi.storage.read(key: key);
      if (!current()) {
        return;
      }
      final bytes = <int>[];
      if (stored != null) {
        try {
          if (stored.length > 2 * _notesSize) {
            throw const FormatException();
          }
          bytes.addAll(base64Decode(stored));
          if (bytes.length >= _notesSize) {
            packs = decodeFieldNotes(bytes);
          }
        } catch (_) {
          bytes.clear();
          problem = 'The saved puzzle pack needs a fresh download.';
        }
      }
      received = bytes.length;
      if (!fetch || packs.isNotEmpty) {
        return;
      }
      final url = Uri.parse(
        '$origin/api/v1/content/field-notes-v1?v=$_notesDigest',
      );
      if (url.scheme != 'https' || url.origin != origin || token.isEmpty) {
        throw const ApiFailure('Reconnect to download the extra chapters.');
      }
      await api.transfers.run<void>(
        'hobbies',
        'download',
        'Field notes',
        (job) async {
          while (bytes.length < _notesSize) {
            final start = bytes.length,
                end = math.min(start + 1024, _notesSize) - 1;
            await job.checkpoint(start);
            if (!job.live || !current()) {
              return;
            }
            final req = http.Request('GET', url)
              ..followRedirects = false
              ..headers.addAll({
                'Authorization': 'Bearer $token',
                'Range': 'bytes=$start-$end',
                'X-Ledger': '1',
                'X-Client': Platform.isWindows ? 'windows' : 'android',
              });
            final response = await api.client
                .send(req)
                .timeout(const Duration(seconds: 12));
            if (response.statusCode != 206 ||
                response.headers['content-range'] !=
                    'bytes $start-$end/$_notesSize' ||
                response.headers['etag'] != '"$_notesDigest"') {
              await response.stream.listen(null).cancel();
              throw const ApiFailure(
                'These chapters are unavailable. Reconnect or update LifeOS, then retry.',
              );
            }
            final part = <int>[];
            await for (final chunk in response.stream.timeout(
              const Duration(seconds: 12),
            )) {
              if (!job.live || !current()) {
                return;
              }
              if (start + part.length + chunk.length > end + 1) {
                throw const FormatException();
              }
              part.addAll(chunk);
            }
            if (start + part.length != end + 1) {
              throw const FormatException();
            }
            bytes.addAll(part);
            if (!job.live || !current()) {
              return;
            }
            Map<String, CampaignPack>? verified;
            if (bytes.length == _notesSize) {
              try {
                verified = decodeFieldNotes(bytes);
              } catch (_) {
                await LedgerApi.storage.delete(key: key);
                received = 0;
                rethrow;
              }
            }
            await LedgerApi.storage.write(key: key, value: base64Encode(bytes));
            if (!current()) {
              return;
            }
            received = bytes.length;
            if (verified != null) {
              packs = verified;
            }
            notifyListeners();
            await job.checkpoint(received);
          }
        },
        total: _notesSize,
        chunks: true,
        valid: current,
        resource: 'field-notes-v1',
        revision: _notesDigest,
      );
    } catch (e) {
      problem = e is ApiFailure
          ? reason(e)
          : 'Download interrupted. Check storage and connection, then resume.';
    } finally {
      busy = false;
      if (active) {
        notifyListeners();
      }
    }
  }
}
