# LifeOS for Windows and Android

Start with a [working HTTPS server](../deployment/README.md). Native applications share the Flutter project in this directory. The browser companion has a separate Manifest V3 package.

**Preview availability.** This checkout does not promise a published installer. If your operator has staged signed releases, sign in to that server's portal for downloads. The first owner can use a local development build to enroll the household.

## Build preparation

Use Flutter 3.47.5 and the bundled Dart SDK. In this directory run:

```sh
flutter doctor
flutter pub get
flutter devices
```

Keep the parent checkout intact for shared assets. Use the HTTPS address shown by your operator. On Android, you can also scan the server address from **Connect your phone** on the signed-in download portal. Verify the displayed hostname and port before continuing. The QR code contains no sign-in information. The client retains its saved server on upgrade. Before switching installations, finish pending work and sign out. Pair separate servers independently.

## Windows

Use a Windows x64 workstation with Visual Studio and the Desktop development with C++ workload, including CMake and the Windows SDK. Enable developer mode for plugin symlinks if necessary.

```powershell
flutter run -d windows
flutter build windows --release
```

Keep the executable, libraries and data directory together. A local build does not create a signed installer. For an upgrade, use a verified installer signed by the same publisher and check that the displayed version is newer.

## Android

Use Android SDK 37, JDK 21 and an Android 11+ device or emulator. Enable USB debugging on a development device and select its identifier from `flutter devices`.

```sh
flutter run -d DEVICE_ID
```

For a release build, set `LEDGER_KEYSTORE` to a private keystore path and supply `LEDGER_KEY_ALIAS`, `LEDGER_STORE_PASSWORD` and `LEDGER_KEY_PASSWORD` in a protected signing environment. Keep credentials out of source and logs. Use a unique increasing build number and preserve the signing certificate for future updates.

```sh
flutter build apk --release --build-number="$BUILD_NUMBER"
```

Verify the resulting APK signature and manifest before distribution. An existing installation requires compatible application identity, signing certificate and a newer build. Android requires installation confirmation. Back up your signing key separately.

See the [distribution guide](../docs/distribution.md) to include the exact source link when sharing a client build.

## Browser companion

From the repository root, locate `backend/extension/daily`. For a development installation, open Chrome's extensions manager, enable developer mode and select **Load unpacked**. Choose the directory containing `manifest.json` and keep it in place. Open the extension, authorize the intended server and complete sign-in. Disconnect on shared computers.

## Updates

In Settings, open Preferences and App updates. Choose Stable for ordinary use. Beta opts this device into prereleases on the selected server. Switching back waits for a newer Stable build. The manual installer export and portal continue to use Stable. Review the [server release layout](../deployment/README.md#updates).

## Checks

```sh
flutter analyze
flutter test
```

Check a new installation, upgrades, account switching, interrupted downloads and offline reconnects on each device you intend to support. Use synthetic data. See [privacy](../docs/privacy.md) and [security reporting](../SECURITY.md).

---

Copyright © 2027 Mohab Gabber · [mohab.gabber@aktyvus.org](mailto:mohab.gabber@aktyvus.org)
