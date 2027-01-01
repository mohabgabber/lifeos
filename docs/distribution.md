# Sharing a LifeOS build

Original LifeOS material is copyright © 2027 Mohab Gabber. For licensing questions contact [Mohab Gabber](mailto:mohab.gabber@aktyvus.org). Read the [license](../LICENSE), [notice](../NOTICE) and [third-party review](../THIRD_PARTY.md) first. Commercial use is prohibited. The terms cover modified versions and access over a network.

## Before sharing

1. Publish the exact source in a public, unauthenticated repository. Include instructions, dependency versions, build scripts, the original notices and a dated change record listing each modified file, its changes and authors. Preserve the exact version indefinitely. Keep secrets and household data outside the checkout.
2. Verify each third-party dependency and asset can be distributed in the proposed build. The source check below cannot establish these rights.
3. Build from a clean checkout of that commit. Confirm the repository, commit and complete tree match, including any generated or downloaded material needed to reproduce the build. Retain a separate public archive if the repository is moved or retired.
4. Keep the same license. Label forks and unofficial builds clearly. Test the source links while signed out, on every platform you plan to distribute.

## Source links

The first-party public build jobs use their public GitHub repository and full commit ID. They check anonymous access to the matching license, notice and changelog before publishing the server image. They never infer a public location from a private remote. Local development checks use fixtures without uploading files.

For an independent server, configure the public repository in the [operator guide](../deployment/README.md). A release image with a baked-in source address keeps that address. The authenticated download portal and the packaged browser extension include the matching commit link and the full terms. Load the packaged extension for distribution. The unpacked source directory is for development.

For independent Flutter builds on Windows or Android, add the following flag to the build command after replacing the placeholders with the actual public location and 40-character commit ID.

```text
--dart-define=LIFEOS_SOURCE_URL=https://github.com/OWNER/lifeos/tree/COMMIT
```

Check **Settings → Preferences → App updates** for the source link and bundled terms. Development builds without a public URL keep the license available offline. Do not share builds with missing or incorrect source links. If the license or notices are edited, update the matching copies under `mobile/assets/legal/` before building.

## Verification

Run `python3 -B ci/test_source_review.py` for local checks. Run `python3 -B ci/source_review.py --public` only in the intended public build environment. It uses the explicit public visibility flag and GitHub-provided repository and revision. The automated checks supplement the full distribution review.
