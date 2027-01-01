# Music, podcasts and radio

## Live radio

Radio opens on worldwide Popular. The directory, saved presets and retro dial exclude stations identified as Egyptian or Arabic-language by country, language, name or tags. Pre-existing recordings remain in your library. A direct stream without identifying metadata cannot be classified by its audio.

Open Radio in Music. Modern searches the [Radio Browser](https://docs.radio-browser.info/) directory by station, country, language and genre. Retro tunes through stations by dragging the dial and playing on release. Each preset represents an internet stream. Custom stations need a direct public HTTPS audio stream on port 443. HLS playlists and plain HTTP streams are excluded. Playback streams through LifeOS. Song titles depend on station metadata.

Alarms post to the notification wall. Automatic playback requires Music to be running, unlocked and idle. Authorized scheduled recordings run on the server and appear in Transfers. Completed recordings count toward Music storage. Access, quota, station reachability and supported audio format still apply.

Open Music from the app switcher. An owner can change member access and quotas from Music settings. Restricted members need an explicit grant. A separate PIN is optional. Switching tabs or briefly backgrounding the phone keeps the current screen and playback. A protected library still respects the PIN expiry and manual lock. Its track details stay off the lock screen. Background audio and headset controls depend on platform support. Enable lock-screen controls in an unprotected library to share track details with the system player.

## Storage

Back up the database and the existing `LIFEOS_SECURITY_KEY` separately. Metadata and file parts are authenticated with separate app and owner keys derived from it. Losing or replacing the key without a migration makes stored files unreadable. The total Music ceiling is `LIFEOS_MUSIC_LIMIT_MB`, default 8192 MiB. Default member quota is 2048 MiB. Original uploads are limited to 1 GiB and covers to 4 MiB. Pending uploads reserve capacity. Resume by selecting the same file, or discard it. Download and backup capacity should include the masters plus any playback copies. Test restores as storage grows.

Tag changes affect the library. The uploaded bytes remain intact. Share only after reviewing the tags and cover. Shared playlists require household-visible tracks. Rule-based playlists use private history. M3U exports list recording references without credentials. Disabling history stops new song history. Clearing history removes listening events, playback positions, played counts and saved queues. Favorites and bookmarks remain.

Local audio is encrypted. Open Music with a connection first. Offline authorization lasts up to 30 minutes and ends sooner for a shorter session or PIN grant. The browser needs the app tab open, and limits each offline track to 256 MiB. Select automatic additions inside an album or playlist to fetch new files on library refresh. Keep Wi-Fi-only enabled on metered connections. Browsers without connectivity information require confirmation for a manual Wi-Fi download and defer automatic transfers. Gaps between tracks depend on codec, browser, network and device buffering.

## Optional audio encoder

Supply a separate random `MUSIC_WORKER_KEY` of at least 32 characters to both services through the deployment secret store. Merge `deployment/compose/music.yaml` with the base Compose configuration. The app must retain its database and proxy networks and additionally join the private `audio-encoding` network. Set `LIFEOS_MUSIC_WORKER=http://audio-encoder:8090` on the app. Never publish the worker port. The encoder uses a private temporary filesystem and the FFmpeg worker image shared with Cinema. It accepts only the configured service key and fixed bitrate profiles. A failed derivative is safe to retry. The original is always available without this service for supported codecs.

## Podcasts

Paste one HTTPS feed link per line. Music trims duplicates, adds each subscription independently and queues the initial listing on the server. The server checks feeds hourly even when Music is closed. A PIN-protected library requires a valid grant. Changes to member access take effect before results are committed. The server reads feeds incrementally and handles large catalogs in batches. Private subscriptions and links with query parameters stay out of OPML exports. Keep path-based secrets marked private.

Open a show to view its episodes. Playing an episode streams through an authenticated server relay with range support where available. Playback does not require an import or an offline copy. Choose an explicit save or download action to keep the audio. The shared notification wall groups new-episode alerts and respects quiet hours. Unsubscribing retains imported episodes. Use the episode editor to import timestamped text or JSON containing `summary`, `chapters` and `transcript`. Each timestamp has `at` in seconds and `text`. No hosted speech service is used.

## Long downloaded tracks

While Music is open, the player asks the server to renew access before a downloaded track reaches its 30-minute deadline. The active file has priority. A renewal for the same file updates playback in place, including a queued Android source. Revoking access, changing the file or passing the deadline without renewal still ends access. Reconnect to renew an expired download.

For a local Android check, run the debug entry point `tool/playback_probe.dart` with `--dart-define=PROBE_RENEWAL=true`. It uses generated audio and a shortened initial deadline. Send the app to the background, then check for a successful renewal, progress past the original deadline and the second track starting in the foreground media service.

## Your year

Open History to see annual listening totals, with separate music and podcast times. Top songs, artists and albums use the time spent listening to songs in the selected UTC year. Same-title albums by different album artists are ranked separately. Untagged singles count toward song and artist totals. Only recordings still available to the listener are included.

**Play my year** queues up to 50 songs, ordered by listening time. **Save playlist** opens the playlist editor with those songs selected. Recently played is independent of the year selector.

## Playlist editing

On Android, expand **Add recordings** and search by song, artist or album. Use the menu on a recording to move or remove it. Both clients show up to 30 selected recordings per page. Sharing requires household recordings. Removing private tracks from the selection leaves the recordings in your library.

If somebody saves first, you can keep their version or save the available recordings and your edits in a separate private playlist. The original keeps its artwork. When your only edit was appending new tracks, you may also append just the additions that are still missing. Review the names first. This preserves the latest title, order, removals and visibility. Each save checks the reviewed version again.

## Resuming an album or playlist

Choose **Download** to save a track, album or playlist. The progress bar shows the current track and the number left. **Pause** keeps the download order for this signed-in session on this device. Android finishes its current 1 MiB block first. Reopen Music and choose **Resume** to continue the remaining files at the original requested quality. No titles, playback keys or stream links are stored in the queue. Only recordings still available when the library reopens are eligible. Download permissions are obtained again as needed.

Tap the progress panel to see Offline. **Clear download queue** leaves finished recordings and partial copies on the device. Remove a copy in Offline to release space. The library original stays available. A followed album or playlist can add missing tracks again on refresh. Turn off automatic additions for that collection to prevent this.
