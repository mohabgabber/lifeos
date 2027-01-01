part of 'api.dart';

const _desktopKeys = {'desktopShortcut', 'railMode', 'railWidth'};
Set<String> _localKeys(Json p) => {
  ..._desktopKeys,
  'offlineMB',
};
Json _clientSettings(Json p) => {
  for (final k in _localKeys(p))
    if (p[k] != null) k: p[k],
};
Json _accountSettings(Json p, http.Request req) {
  final next = Json.of(p);
  _localKeys(p).forEach(next.remove);
  next.remove('syncAppearance');
  next.remove('syncNotifications');
  req.headers['X-LifeOS-Local'] = 'device';
  final restore = next.remove('restoreLayout');
  if (restore is String) req.headers['X-LifeOS-Restore'] = restore;
  return next;
}

extension LocalDisplaySettings on LedgerApi {
  Future<Json> localDisplay(Json data, String? profile, Json? saved) async {
    if (profile == null || profile.isEmpty) return data;
    final deviceID = sha256.convert(utf8.encode('$origin/$profile'));
    final key = 'lifeos.layout.$deviceID';
    final changed = key != _profileKey;
    _profileKey = key;
    if (changed && !windowsClient) {
      phoneEnvironments = {};
      try {
        final env = await LedgerApi.storage.read(key: '$key.env');
        if (_profileKey == key && env != null) {
          phoneEnvironments = jsonDecode(env) as Json;
        }
      } catch (_) {
        /* Standard appearance if the secure store is locked. */
      }
    }
    if (saved != null) {
      final options = _clientSettings(saved);
      try {
        await LedgerApi.storage.write(key: key, value: jsonEncode(options));
      } catch (_) {
        throw const ApiFailure(
          'Unable to save settings to this device. Check secure storage and try again.',
        );
      }
      return _combineDisplay(data, options);
    }
    try {
      final raw = await LedgerApi.storage.read(key: key);
      if (raw != null) {
        return _combineDisplay(data, _clientSettings(jsonDecode(raw) as Json));
      }
    } catch (_) {
      /* A secure store may be locked temporarily. */
    }
    return data;
  }

  Json _combineDisplay(Json data, Json options) {
    return {...data,...options};
  }

  Future<void> savePhoneEnvironment(Json next) async {
    final key = _profileKey;
    if (windowsClient || key.isEmpty || token.isEmpty) {
      throw const ApiFailure('Refresh Home before changing your environment.');
    }
    await LedgerApi.storage.write(key: '$key.env', value: jsonEncode(next));
    if (_profileKey != key || token.isEmpty) return;
    phoneEnvironments = next;
    preferences.value = Json.of(preferences.value);
  }

  Future<Json> deviceLayoutCopy(String op, String id) async {
    if (_profileKey.isEmpty || id.isEmpty || !windowsClient) return {};
    final key = '$_profileKey.$id';
    try {
      if (op == 'create') {
        await LedgerApi.storage.write(
          key: key,
          value: jsonEncode({
            for (final k in _desktopKeys) k: preferences.value[k],
          }),
        );
      } else if (op == 'restore') {
        final raw = await LedgerApi.storage.read(key: key);
        if (raw == null) return {};
        final data = jsonDecode(raw) as Json;
        return {
          for (final k in _desktopKeys)
            if (data[k] != null) k: data[k],
        };
      } else if (op == 'remove') {
        await LedgerApi.storage.delete(key: key);
      }
    } catch (_) {
      /* An account snapshot still works without local keyboard overrides. */
    }
    return {};
  }
}
