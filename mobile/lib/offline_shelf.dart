part of 'api.dart';

// Expiring media permissions and the last private project view are kept in secure storage.
// Match the existing native download keys to the signed-in session, never a username.
const _shelves = {
  'music',
  'cinema',
  'projects',
  'learning',
  'hobbies',
  'toolbox',
};

extension OfflineShelf on LedgerApi {
  String _shelfKey(String app) =>
      'shelf.${sha256.convert(utf8.encode('$origin/$token/$app'))}';
  Future<void> _purgeRetiredShelves() async {
    final server = origin;
    final entries = {
      for (final app in ['books', 'newsroom']) app: _shelfKey(app),
    };
    for (final e in entries.entries) {
      final clips = clearVoiceCache(this, e.key);
      try {
        final saved = await LedgerApi.storage.read(key: e.value);
        if (saved != null) {
          final member = jsonDecode(saved)['access']?['member'];
          if (member is String && member.isNotEmpty) {
            await clearRetiredAudio(server, member, e.key);
            if (e.key == 'books') {
              final key = sha256.convert(utf8.encode('books/$member/edits'));
              await LedgerApi.storage.delete(key: key.toString());
            }
          }
          await LedgerApi.storage.delete(key: e.value);
        }
      } catch (_) {
        // A locked key store can be retried at the next launch.
      }
      await clips;
    }
  }

  Future<bool> noConnection() async {
    try {
      // This is only a hint. A slow platform channel must not hold the first
      // authorized screen back when the API itself can tell us more.
      final state = await Connectivity().checkConnectivity().timeout(
        const Duration(milliseconds: 600),
      );
      return state.length == 1 && state.first == ConnectivityResult.none;
    } catch (_) {
      return false;
    }
  }

  Future<void> forgetShelf(String app) async {
    if (!_shelves.contains(app) || token.isEmpty) return;
    _disabledShelves.add(app);
    if (app == 'learning') {
      unawaited(clearVoiceCache(this, app));
    }
    try {
      await LedgerApi.storage.delete(key: _shelfKey(app));
    } catch (_) {}
  }

  Future<void> clearShelves() async {
    await Future.wait(_shelves.map(forgetShelf));
  }

  bool _allowed(Json grant) =>
      grant['pinEnabled'] == false &&
      grant['locked'] == false &&
      grant['restricted'] == false;
  Future<void> saveShelf(String app, Json grant, Json data) async {
    if (token.isEmpty ||
        !_shelves.contains(app) ||
        _disabledShelves.contains(app) ||
        !_allowed(grant)) {
      return;
    }
    final key = _shelfKey(app);
    final auth = {
      for (final k in [
        'member',
        'device',
        'expiresAt',
        'sessionUntil',
        'age',
        'quotaMB',
        'restricted',
        'pinEnabled',
        'locked',
      ])
        k: grant[k],
    };
    try {
      final content = jsonEncode({'access': auth, 'library': data});
      await LedgerApi.storage.write(key: key, value: content);
      if (key != _shelfKey(app) || _disabledShelves.contains(app)) {
        await LedgerApi.storage.delete(key: key);
      }
    } catch (_) {
      /* Download playback in the current session still works. */
    }
  }

  Future<Json?> readShelf(String app) async {
    if (token.isEmpty ||
        _disabledShelves.contains(app) ||
        !_shelves.contains(app)) {
      return null;
    }
    final key = _shelfKey(app);
    try {
      final stored = await LedgerApi.storage.read(key: key);
      if (stored == null ||
          _shelfKey(app) != key ||
          _disabledShelves.contains(app)) {
        return null;
      }
      final result =
          (stored.length < 65536
                  ? jsonDecode(stored)
                  : await compute(jsonDecode, stored))
              as Json;
      if (_shelfKey(app) != key || _disabledShelves.contains(app)) return null;
      final grant = result['access'] as Json;
      final expiry = DateTime.tryParse(
        grant['sessionUntil'] ?? grant['expiresAt'] ?? '',
      );
      if (!_allowed(grant) ||
          expiry == null ||
          !expiry.isAfter(DateTime.now())) {
        return null;
      }
      return result;
    } catch (_) {
      return null;
    }
  }

  Future<Json> enterLibrary(
    String app,
    Future<Json> Function() getAccess, {
    bool keepFinance = false,
  }) async {
    final session = token;
    try {
      if (offlineStart && await noConnection()) {
        throw const ApiFailure('Offline', 0, true);
      }
      if (!keepFinance) await post('v1/security/lock', {});
      final grant = await getAccess();
      if (session != token) throw const ApiFailure('Session changed.');
      if (_allowed(grant)) {
        _disabledShelves.remove(app);
      } else {
        // Block reads synchronously. Secure storage cleanup must not delay the PIN screen.
        unawaited(forgetShelf(app));
      }
      offlineStart = false;
      return grant;
    } on ApiFailure catch (e) {
      if (!e.network || session != token) rethrow;
      final cached = await readShelf(app);
      if (cached == null) {
        throw ApiFailure(
          app == 'projects'
              ? 'No private project available offline. Reconnect to refresh access.'
              : 'No available downloads for this session. Reconnect to refresh access.',
          0,
          true,
        );
      }
      offlineStart = true;
      return {...cached['access'] as Json, 'localIndex': cached['library']};
    }
  }
}
