# Installing LifeOS

> Historical implementation notes. For current native clients, supported services and upgrades use the [LifeOS handbook](docs/index.html) and [upgrade guide](docs/upgrade.md). The web portal handles sign-in and downloads only.

## Android

Builds 1.15.1 and 1.16.0 cannot read their installed build number. Install 1.18.1 or newer directly over the existing app from the usual HTTPS server at /api/app.apk. Check the displayed version before installing. Keep the installed app and its data. No uninstall or reset is necessary.

After the first signed-in release check, Android schedules an hourly background check and an immediate job when the open app detects an upgrade. The scheduler needs a network and sufficient storage. It can use mobile data. Android may defer a job in battery saver or after a force stop. The scheduler keeps the server origin and published release details without storing a sign-in token.

The job downloads only the configured HTTPS server's /api/app.apk, refuses redirects, and validates the announced length, SHA-256, application ID, version and installed signer. On 1.17.1 and later it requests 4 MiB ranges. If connectivity drops, a later job resumes the partial file for that build and digest. The next different build replaces incomplete data. The server also renews the download deadline while bytes are moving for earlier clients. The app stages one newer verified build in private cache. Android may evict the cached file and the next check can download it again.

Allow notifications to receive the high-importance update alert. Tap it to start installation. The installer checks the package again and may ask for permission to install apps from this source. Android always controls approval. If notifications are off, tap the update banner or open Android updates in Settings. An APK installed before this release still uses its existing update workflow.

## Web

Sign in over HTTPS. On Home choose Install app. In supported desktop browsers an installation prompt opens. The installed window starts at Home. To keep it on the Windows taskbar, right-click its running icon and choose Pin to taskbar. Browsers with a different install flow show instructions instead.

The installation manifest, worker and icons require a session. Returning visitors can reuse versioned application code. The worker starts navigation in parallel with startup and never saves protected HTML, account responses or decrypted recordings. If the server is offline a neutral retry screen is shown. An installed shortcut does not bypass sign-in, a PIN or network checks.

## Release review

Use this checklist for each update. Record the platforms, target revision, checks performed, observed results and unresolved gaps together.

- Review each changed screen on phone and desktop, including a narrow pane, a wide window and enlarged text. Check for duplicate branding, clipping, uneven margins, stretched controls, empty and loading states, and useful failure feedback. Check keyboard focus, mouse hover, touch, reduced motion and contrast.
- Exercise Back, keyboard navigation and actions, reopening, app switching, deliberate offline access and reconnect. Check active audio, interrupted transfers, action retries, progress conflicts, device locks and account changes.
- In a Windows Academy session move quickly between Research and Flashcards. Dismiss with Escape, click, navigate and switch windows. Verify only one hint appears, it vanishes and the shortcut still works. Open a long EPUB, use the mouse wheel, resize, close and click the shelf again.
- Compare cold and warm launch, memory, background CPU, requests and transferred bytes, long lists and foreground recovery with the previous build under the same conditions. Record device and dataset alongside numbers.
- Include automated regressions, visual comparisons, account boundaries, cross-device behavior, upgrade and migration coverage. Identify checks that still need physical devices or production-scale data.
- Match the published web revision and both native manifests to the intended source. Verify sizes, digests, signatures, version and health before reporting the release live.
