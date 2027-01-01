part of 'main.dart';

const _profile = 'v1/profile';

class _HeaderPhoto extends StatefulWidget {
  const _HeaderPhoto({super.key, required this.api, required this.person});
  final LedgerApi api;
  final Json person;
  @override
  State<_HeaderPhoto> createState() => _HeaderPhotoState();
}

class _HeaderPhotoState extends State<_HeaderPhoto> {
  MemoryImage? photo;
  @override
  void initState() {
    super.initState();
    if ((widget.person['avatarVersion'] as int? ?? 0) > 0) unawaited(fetch());
  }

  Future<void> fetch() async {
    try {
      final bytes = await ArtDisk.read(
        widget.api,
        "avatar/${widget.person['avatarVersion']}",
        widget.api.profileAvatar,
      );
      if (mounted) setState(() => photo = MemoryImage(bytes));
    } catch (_) {
      /* Retain initials if the authenticated image cannot be loaded. */
    }
  }

  @override
  void dispose() {
    photo?.evict();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => CircleAvatar(
    radius: 16,
    backgroundColor: lilac,
    foregroundImage: photo,
    onForegroundImageError: photo == null ? null : (_, _) {},
    child: Text(
      (widget.person['name'] as String).characters
          .take(1)
          .toString()
          .toUpperCase(),
      style: TextStyle(fontWeight: FontWeight.bold, fontSize: 14, color: bg),
    ),
  );
}

Future<void> _verifyEmail(LedgerApi api, String text) async {
  final token = readToken(text, 'verify-email', api.origin);
  if (token.isEmpty) {
    throw const ApiFailure('Paste the verification link from your new inbox.');
  }
  final response = await api.request(
    '$_profile/email/confirm',
    method: 'POST',
    body: {'token': token},
    authenticated: false,
  );
  if (response['ok'] != true) {
    throw const ApiFailure('Email confirmation failed.');
  }
}

Future<void> _validateAvatar(Uint8List bytes) => _validatePrivateImage(bytes);

Future<void> _validatePrivateImage(
  Uint8List bytes, {
  bool progressPhoto = false,
}) async {
  final maxEdge = progressPhoto ? 8192 : 4096;
  if (bytes.length > (progressPhoto ? 10 : 2) * 1024 * 1024) {
    throw ApiFailure(
      progressPhoto ? 'Use an image up to 10 MiB.' : 'Use an image up to 2 MB.',
    );
  }
  const signature = [137, 80, 78, 71, 13, 10, 26, 10];
  if (bytes.length < signature.length ||
      !(bytes[0] == 255 && bytes[1] == 216 && bytes[2] == 255 ||
          signature.indexed.every((e) => bytes[e.$1] == e.$2))) {
    throw const ApiFailure('Choose a JPEG or PNG image.');
  }
  final buffer = await ui.ImmutableBuffer.fromUint8List(bytes);
  try {
    final descriptor = await ui.ImageDescriptor.encoded(buffer);
    try {
      final width = descriptor.width, height = descriptor.height;
      if (width < 1 ||
          height < 1 ||
          width > maxEdge ||
          height > maxEdge ||
          width * height > (progressPhoto ? 20000000 : 12000000)) {
        throw ApiFailure(
          progressPhoto
              ? 'Use an image up to 8,192 pixels per side and 20 megapixels.'
              : 'Use an image up to 4,096 pixels per side and 12 megapixels.',
        );
      }
    } finally {
      descriptor.dispose();
    }
  } on ApiFailure {
    rethrow;
  } catch (_) {
    throw const ApiFailure(
      'Unable to open this image. Choose a valid JPEG or PNG.',
    );
  } finally {
    buffer.dispose();
  }
}

extension _MemberProfile on _SettingsHubState {
  Future<void> profileSettings({bool email = false}) async {
    if (!sessionActive) return;
    final current = scopeGuard();
    await detailNavigator.push<void>(
      MaterialPageRoute(
        builder: (_) =>
            _ProfilePage(home: this, current: current, email: email),
      ),
    );
  }
}

class _ProfilePage extends StatefulWidget {
  const _ProfilePage({
    required this.home,
    required this.current,
    required this.email,
  });
  final bool email;
  final _SettingsHubState home;
  final bool Function() current;
  @override
  State<_ProfilePage> createState() => _ProfileState();
}

class _ProfileState extends _SessionPage<_ProfilePage> {
  _SettingsHubState get home => widget.home;
  @override
  LedgerApi get api => home.api;
  @override
  bool get sessionActive => mounted && widget.current() && super.sessionActive;
  @override
  Future<void> logout() => home.signOut();
  @override
  String endpoint(String cursor) => _profile;
  MemoryImage? avatar;
  int imageRevision = 0;
  bool loadingImage = false, busy = false;
  String imageError = '';
  @override
  void dispose() {
    imageRevision++;
    avatar?.evict();
    super.dispose();
  }

  @override
  Future<void> load({List<String> pages = const ['']}) async {
    final revision = ++imageRevision;
    avatar?.evict();
    avatar = null;
    imageError = '';
    loadingImage = false;
    await super.load(pages: pages);
    if (sessionActive &&
        revision == imageRevision &&
        result['hasAvatar'] == true) {
      await updateAvatar();
    }
  }

  Future<void> updateAvatar() async {
    final revision = ++imageRevision;
    setState(() {
      avatar?.evict();
      avatar = null;
      loadingImage = result['hasAvatar'] == true;
      imageError = '';
    });
    if (!loadingImage) return;
    try {
      final bytes = await ArtDisk.read(
        api,
        "avatar/${result['avatarVersion']}",
        api.profileAvatar,
      );
      if (sessionActive && revision == imageRevision) {
        setState(() => avatar = MemoryImage(bytes));
      }
    } catch (e) {
      if (!sessionActive || revision != imageRevision || api.locked(e)) return;
      if (e is ApiFailure && e.code == 401) {
        await logout();
        return;
      }
      setState(() => imageError = reason(e));
    } finally {
      if (sessionActive && revision == imageRevision) {
        setState(() => loadingImage = false);
      }
    }
  }

  Future<void> change(String action) async {
    if (!sessionActive || busy || fetching) return;
    setState(() => busy = true);
    MemoryImage? preview;
    try {
      final confirmEmail = action == 'email/confirm';
      final title = switch (action) {
        'avatar' => 'Choose photo',
        'remove' => 'Remove photo',
        'email/start' => 'Change email',
        'email/cancel' => 'Cancel email change',
        _ => 'Verify new email',
      };
      if (action == 'avatar') {
        final picked = await pickFile();
        if (!sessionActive || picked == null) return;
        await _validateAvatar(picked.bytes);
        if (!sessionActive) return;
        preview = MemoryImage(picked.bytes);
      }
      Json? updated;
      final saved = await home.edit(
        title,
        {},
        (context, f, rebuild) => [
          if (preview != null) ...[
            Center(child: CircleAvatar(radius: 52, backgroundImage: preview)),
            gap(),
            Text('LifeOS crops your image to the center.', style: muted),
            gap(),
          ],
          if (action == 'email/start') ...[
            Text(
              'A verification link will be sent to the new address. Keep using the current address until the link is confirmed.',
              style: muted,
            ),
            gap(),
            input(
              f,
              'email',
              'New email address',
              keyboard: TextInputType.emailAddress,
            ),
          ],
          if (action == 'email/cancel') ...[
            Text(
              "The link sent to ${result['pending']?['email']} will stop working.",
              style: muted,
            ),
            gap(),
          ],
          if (confirmEmail) ...[
            Text(
              'Verifying your email signs you out on every device. Sync any pending Finance changes before continuing.',
              style: muted,
            ),
            gap(),
            input(f, 'token', 'Verification link or code', secret: true),
          ] else ...[
            input(f, 'currentPassword', 'Current password', secret: true),
            input(
              f,
              'code',
              'Authenticator or recovery code',
              secret: true,
              optional: true,
              hint: 'If two-step verification is on',
            ),
          ],
        ],
        (f) async {
          if (!sessionActive) return;
          if (confirmEmail) {
            await _verifyEmail(api, f['token']);
            return;
          }
          final path = action == 'remove' ? 'avatar' : action;
          updated = await api.post('$_profile/$path', {
            ...f,
            if (action == 'remove') 'remove': true,
            if (preview != null) 'image': base64Encode(preview.bytes),
          });
        },
        button: action == 'email/start' ? 'Send verification link' : title,
        reloadOnSave: false,
      );
      if (!sessionActive || !saved) return;
      if (confirmEmail) {
        await logout();
      } else if (updated != null) {
        setState(() => result = updated!);
        home.refreshProfileHeader();
        if (preview != null || action == 'remove') {
          await Future.wait([updateAvatar(), home.reload()]);
        }
      }
    } catch (e) {
      if (sessionActive) await fail(e);
    } finally {
      preview?.evict();
      if (sessionActive) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final Json? request = result['pending'];
    return Scaffold(
      appBar: AppBar(
        title: Text(_t(widget.email ? 'Email address' : 'Profile photo')),
        actions: [
          IconButton(
            tooltip: _t('Refresh'),
            onPressed: busy || fetching ? null : () => load(),
            icon: const Icon(Icons.refresh),
          ),
        ],
      ),
      body: SafeArea(
        child: SingleChildScrollView(
          padding: const EdgeInsets.all(16),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              progress,
              if (result.isNotEmpty) ...[
                if (!widget.email)
                  section(_t('Profile photo'), [
                    Center(
                      child: CircleAvatar(
                        radius: 48,
                        backgroundColor: edge,
                        backgroundImage: avatar,
                        child: loadingImage
                            ? const CircularProgressIndicator()
                            : avatar != null
                            ? null
                            : Icon(Icons.person_outline, size: 44, color: dim),
                      ),
                    ),
                    if (imageError.isNotEmpty)
                      TextButton(
                        onPressed: busy ? null : updateAvatar,
                        child: Text('$imageError Retry'),
                      ),
                    gap(),
                    Text(
                      'JPEG or PNG up to 2 MB. Maximum 4,096 pixels per side and 12 megapixels.',
                      style: muted,
                    ),
                    gap(),
                    actionButton(
                      result['hasAvatar'] == true
                          ? 'Replace photo'
                          : 'Choose photo',
                      Icons.add_photo_alternate_outlined,
                      busy ? null : () => change('avatar'),
                    ),
                    if (result['hasAvatar'] == true)
                      TextButton(
                        onPressed: busy ? null : () => change('remove'),
                        child: Text(_t('Remove photo')),
                      ),
                  ]),
                if (widget.email)
                  section(_t('Sign-in email'), [
                    Text(result['email'] ?? '', style: labelStyle),
                    gap(),
                    if (request != null) ...[
                      Text(
                        "Awaiting confirmation · ${request['email']}",
                        style: TextStyle(color: amber),
                      ),
                      Text(
                        "Delivery · ${titleCase(request['delivery'] ?? 'queued')}   ·   Expires ${_overrideStamp(request['expiresAt'])}",
                        style: muted,
                      ),
                      if (request['delivery'] == 'failed')
                        Text(
                          'Cancel this request and try again.',
                          style: muted,
                        ),
                      gap(),
                      actionButton(
                        'Verify new email',
                        Icons.mark_email_read_outlined,
                        busy ? null : () => change('email/confirm'),
                      ),
                      TextButton(
                        onPressed: busy ? null : () => change('email/cancel'),
                        child: Text(_t('Cancel email change')),
                      ),
                    ] else
                      actionButton(
                        'Change email',
                        Icons.alternate_email,
                        busy ? null : () => change('email/start'),
                      ),
                  ]),
              ],
            ],
          ),
        ),
      ),
    );
  }
}
