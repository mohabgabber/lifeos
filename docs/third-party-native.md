# Native binary review

Use [the source inventory](../THIRD_PARTY.md) together with evidence from each release lane. Collect after packaging, from a clean build at one commit. The tool reads the supplied files and local Gradle cache without running the application, contacting providers or modifying the build. Keep the output private until upstream text, identifiers and URLs have been reviewed. It cannot authenticate which commit produced a build.

## Windows

Run from the repository root after preparing the installer. Include each fetched prerequisite, the actual installer and all NuGet package directories used by this build. In PowerShell, set `$installer` to the generated setup path.

```powershell
$base = "mobile/build/windows/x64"
$deps = "$env:LOCALAPPDATA/LifeOS-Build"
py -B tools/rights_native.py --revision (git rev-parse HEAD) --windows "$base/runner/Release" --nuget "$base/packages" --nuget "$base/plugins/webview_flutter_windows/packages" --extra "$deps/wireguard-amd64-1.1.1.msi" --extra "$deps/MicrosoftEdgeWebView2RuntimeInstallerX64.exe" --extra $installer --output "$env:TEMP/lifeos-windows-review"
```

Inspect every DLL, EXE and MSI hash and retained notice in the report. Compare against installer inputs and an extracted setup. Check Microsoft redistributable grants for the actual toolchain, [WebView2](https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/distribution) and DLLs. Separate build-only NuGet headers from redistributed libraries. Collect native PDFium, graphics, codec, ONNX Runtime and speech dependency notices independently.

For libmpv the report records embedded build markers. [mpv describes its GPL and LGPL configurations](https://github.com/mpv-player/mpv/blob/master/Copyright). [FFmpeg lists its distribution considerations](https://ffmpeg.org/legal.html). Inspect the complete build recipe, linked libraries and all applicable terms. Provide corresponding source, license texts and a way to use a compatible modified library where required. Check installer and update behavior against that arrangement. Markers alone cannot establish compliance.

## Android

Run on the build machine before deleting Gradle caches. Supply the full release APK and its matching Android Gradle Plugin dependency report. If the signed APK is produced elsewhere, retain the unsigned hash and compare the signed package contents, including ABI splits, separately.

```sh
python3 -B tools/rights_native.py --revision "$(git rev-parse HEAD)" \
  --apk mobile/build/app/outputs/flutter-apk/app-release.apk \
  --metadata mobile/build/app/intermediates/metadata_library_dependencies_report/release/collectReleaseDependencies/dependencies.pb \
  --output "$RUNNER_TEMP/lifeos-android-review"
```

The collector reads Maven coordinates and hashes from the release report, matches exact cached AAR/JAR bytes, extracts embedded notices including classes.jar, and records available POM declarations. It inventories APK native libraries, DEX, version markers and the Flutter notice archive. Missing metadata, inherited terms and transformed artifacts require review. Validate the report layout whenever changing Gradle plugins. Reconcile against the resolved release runtime classpath, [Google service notices](https://developers.google.com/android/guides/opensource), final APK, native toolchain and Flutter plugins. A cached artifact alone does not establish inclusion.

## Decision

Each new output directory contains `inventory.json` and `notices.txt`. Keep the exact binaries and corresponding source evidence associated with the hashes. A zero metadata-gap count does not imply approval. Include reviewed supplemental notices with the deliverables before signing. Repeat collection after repackaging. Hold external distribution of any artifact whose rights or corresponding source remain unresolved.
