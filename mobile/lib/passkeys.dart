part of 'main.dart';

const _passkeys = '$_security/passkeys';

Future<Json> _credential(LedgerApi api, Json start, String action) async {
  if (api.authenticating ||
      start['publicKey'] is! Json ||
      start['requestId'] == null) {
    throw const ApiFailure('This server did not provide a passkey request.');
  }
  api.authenticating = true;
  try {
    final result = await const MethodChannel('ledger/passkeys')
        .invokeMethod<String>(action, {
          'publicKey': jsonEncode(start['publicKey']),
        });
    if (result == null) throw const ApiFailure('Passkey cancelled.');
    return {'requestId': start['requestId'], 'credential': jsonDecode(result)};
  } finally {
    api.authenticating = false;
  }
}

extension _PasskeyAuth on _SessionState {
  Future<void> passkeyLogin() async {
    final original = api.origin;
    final start = await api.request(
      '$_passkeys/login/start',
      method: 'POST',
      body: {},
      authenticated: false,
    );
    if (!mounted || route != 'login' || original != api.origin) return;
    final credential = await _credential(api, start, 'login');
    if (!mounted || route != 'login' || original != api.origin) return;
    final response = await api.request(
      '$_passkeys/login/finish',
      method: 'POST',
      body: credential,
      authenticated: false,
    );
    if (!mounted || route != 'login' || original != api.origin) return;
    if (response['needsCode'] == true) {
      change('passkeyCode');
      form['requestId'] = response['requestId'];
      return;
    }
    await signedIn(response);
  }

  Future<void> signedIn(Json data) async {
    if (data['token'] is! String || data['token'].isEmpty) {
      throw const ApiFailure('Missing mobile session.');
    }
    await api.persist(data['token']);
    if (mounted) await open();
  }
}

class _Passkeys extends StatefulWidget {
  const _Passkeys({
    required this.home,
    required this.current,
    required this.totp,
  });
  final _SettingsHubState home;
  final bool Function() current;
  final bool totp;
  @override
  State<_Passkeys> createState() => _PasskeysState();
}

class _PasskeysState extends _SessionPage<_Passkeys> {
  _SettingsHubState get home => widget.home;
  @override
  LedgerApi get api => home.api;
  @override
  bool get sessionActive => mounted && widget.current() && super.sessionActive;
  @override
  Future<void> logout() => home.signOut();
  @override
  String endpoint(String cursor) => _passkeys;

  Future<void> manage([Json? existing]) async {
    if (!sessionActive) return;
    final remove = existing != null;
    final saved = await home.edit(
      remove ? 'Remove passkey' : 'Add passkey',
      {},
      (context, f, rebuild) => [
        section(remove ? existing['name'] : 'Android Credential Manager', [
          if (!remove)
            input(
              f,
              'name',
              'Passkey name',
              check: (v) =>
                  v.trim().runes.length > 80 ? 'Use up to 80 characters' : null,
            )
          else
            Text(
              'This passkey will no longer sign in to this account.',
              style: muted,
            ),
          input(f, 'currentPassword', 'Current password', secret: true),
          if (widget.totp)
            input(f, 'code', 'Authenticator or recovery code', secret: true),
        ]),
      ],
      (f) async {
        if (!sessionActive) return;
        if (existing != null) {
          await api.post('$_passkeys/remove', {...f, 'id': existing['id']});
        } else {
          final start = await api.post('$_passkeys/register/start', f);
          if (!sessionActive) return;
          final body = await _credential(api, start, 'register');
          if (sessionActive) await api.post('$_passkeys/register/finish', body);
        }
      },
      button: remove ? 'Remove passkey' : 'Create passkey',
      reloadOnSave: false,
    );
    if (saved && sessionActive) await load();
  }

  @override
  Widget build(BuildContext context) {
    if (!sessionActive) return const SizedBox.shrink();
    final keys = rows(result['passkeys']);
    final enabled = result['enabled'] == true;
    return Scaffold(
      appBar: AppBar(title: Text(_t('Passkeys'))),
      body: SafeArea(
        child: ListView(
          padding: const EdgeInsets.all(16),
          children: [
            progress,
            if (!fetching && error == null)
              section('Sign in with a passkey', [
                Text(
                  enabled
                      ? 'Android verifies your identity for ${result['rpId'] ?? api.origin}. Two-step verification still applies.'
                      : result['reason'] ??
                            'Passkeys are unavailable on this server.',
                  style: muted,
                ),
                gap(),
                if (enabled && keys.length < 10)
                  actionButton(
                    'Add passkey',
                    Icons.key_outlined,
                    () => manage(),
                  ),
                if (keys.isEmpty) empty('No saved passkeys.'),
                for (final key in keys) ...[
                  const Divider(),
                  Text(key['name'], style: labelStyle),
                  if (key['createdAt'] != null)
                    pair('Created', _overrideStamp(key['createdAt'])),
                  if (key['lastUsedAt'] != null)
                    pair('Last sign-in', _overrideStamp(key['lastUsedAt'])),
                  TextButton(
                    onPressed: () => manage(key),
                    child: Text(
                      'Remove passkey',
                      style: TextStyle(color: coral),
                    ),
                  ),
                ],
              ]),
          ],
        ),
      ),
    );
  }
}
