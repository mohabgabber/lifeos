# Cinema

> Historical implementation notes. For current native clients, supported services and upgrades use the [LifeOS handbook](index.html) and [upgrade guide](upgrade.md). The web portal handles sign-in and downloads only.

**Discover** shows one poster per collection or standalone movie in each row. Select a series poster to see its episodes, or use **Continue watching** for one-tap playback. A series keeps its own title and cover while the smaller line shows your episode. After completing an episode, you can play the next unwatched one in the collection’s saved order. If an episode has no identifiable series, it stays in the library and search. Edit its series name to group it.

Cinema looks up missing artwork and summaries as movies and series come into view. The server searches [Cinemeta](https://github.com/Stremio/stremio-addon-sdk/blob/master/docs/advanced.md) using the cleaned title, then uses the matching public ID for details and a MetaHub poster. It compares the year and region locally. Add the release year in Edit, or a region such as (US) to a series name, to distinguish remakes. Ambiguous titles keep their existing fallback. A slow lookup never blocks playback.

Automatic matching applies to films, series, episodes and documentaries in the regular library for unrestricted adult profiles. Concealed libraries and items classified as Home video, Album or Extra are excluded. Review personal uploads with ordinary movie-like names and choose Home video for them. Older imports marked Home video can be changed to Film in Edit. No file contents, account information or viewing history go to the metadata service.

Results are cached separately from manual artwork and descriptions. Removing a manual cover restores the automatic fallback when available. Set `LIFEOS_CINEMA_CATALOG=off` to turn off automatic lookups. Each member's encrypted cache is limited to 512 entries or 64 MiB. Successful matches refresh on demand after 30 days. Unmatched titles are checked after one day. On provider failure the last working result is retained and a retry is allowed after 15 minutes.

To set artwork, open a collection you own and choose **Edit collection → Add cover**. Choose a JPG or PNG and save. Use the same editor to replace or remove it. The server strips photo metadata and stores the cover encrypted under your library key. The cover stays with the collection when you rename or reorder it.

A browser tab switch keeps Cinema open. An expired PIN grant or signed-out session still requires authentication. On Android, tap the picture for controls. The lock hides the controls without resizing the picture. Tap again to reveal the unlock control and hold it to unlock.

Choose **Cinema** from the app switcher and **Add videos** to import owned media. On the web you can select a folder and review the detected episode names before import. On Android, select one or more documents and return to Cinema to approve the transfer. If the picker caused a lock, unlock the same library first. Keep the original until completion. Reselect the unchanged file after an interruption to continue at the last verified part.

New items belong to the uploader. To share one with the household, edit its details, check the age rating and confirm sharing. This includes the title's attached artwork, audio and WebVTT captions. Each member has independent history and lists. Removing a title immediately ends sharing. Restore it from Library or separately confirm permanent erasure. Unused attachments have their own erase action. Erasing from LifeOS never deletes a source file from a mounted folder. Existing encrypted backups expire separately.

## Switching screens

Changing browser tabs or switching phone windows keeps your current video and queue. System suspension and media restrictions can still interrupt playback. An explicit lock, sign-out or expired grant still ends access. Open Add videos or Downloads to import a [YouTube video or playlist](YOUTUBE.md).

## Operations

- Run PostgreSQL 17 or newer. Media, metadata, viewing state and prepared segments use authenticated encryption in PostgreSQL. The default per-member allowance is 2 GiB for originals and renditions combined. The installation limit is 8 GiB via `LIFEOS_CINEMA_LIMIT_MB`. Allow additional disk for WAL, indexes, temporary files and backups. Storage is allocated as used. The production owner allowance is configurable with LIFEOS_CINEMA_OWNER_MB. The provisioned owner and installation limits are both 16 GiB, independent of the 16 GiB staging filesystem.
- Keep the existing `LIFEOS_SECURITY_KEY` in a separate secret store. The installation otherwise uses the database URL password, which must contain at least 32 bytes. Changing this material without re-encrypting stored data makes it unreadable. Preserve the original encryption seed when rotating database credentials. Back up the database with encryption and keep a separate protected copy of the original secret. Rehearse restores off the public network. The small-instance `ci/rehearse.mjs` uses bounded memory and refuses databases of 128 MiB or larger. Use an isolated, appropriately sized restore host once the library grows.
- Keep request bodies, session cookies, authorization headers, Cinema grants and playback paths out of access logs. Never cache `/api/` at the edge. Preserve Range requests, allow 1 MiB binary parts and up to 2 MiB for opted-in transfer requests. Only the Go server should be reachable by a user.
- Restrict household member access, age and quota from Cinema settings. Restricted accounts cannot upload, stage, share or open the concealed scope. A member may set an independent Cinema PIN. Account credentials and any enabled second factor are required for PIN changes.
- The optional concealed scope requires both a separate PIN and a short session-bound grant. Recovery requires the user's recovery key and reauthentication. Keep the key outside LifeOS. The operator with the server secret can decrypt the database. This is server-side protection, not end-to-end encryption. There is no administrator PIN override. Ordinary exports and discovery exclude that scope.
- A downloaded original needs a device-bound, in-memory playback key. Keep the app open for offline playback. Begin playback or a queue within 15 minutes of connecting. A regular unrestricted viewing session can continue offline for up to six hours from authorization, bounded by sign-in expiry. Private, PIN-protected and restricted profiles retain a maximum 15-minute offline window. The active player renews online without reopening the decoder. Stream and alternate audio tickets also renew in place. Locking clears playback keys. Remote revocations take effect on the next successful check or expiry.

- WebVTT subtitle tracks are encrypted alongside the original on web and Android. Opening Cinema online fills in missing tracks for previous downloads. Select a subtitle in the player to retry a missing track. Removing the download also deletes its subtitles. Matching track labels carry forward in the current queue.
- The browser stores encrypted 4 MiB blocks and answers range requests through the open tab. Its service worker keeps no keys or media. Large downloads require service workers and enough browser quota. Older single-record copies remain readable. Both web and Android resume incomplete downloads when the same title is selected again. Clear site or app data to delete orphaned local ciphertext after logout. Regular browser casting needs a compatible browser and an authenticated receiver. No anonymous receiver links are issued.

## Approved sources

`LIFEOS_CINEMA_SOURCES` accepts a JSON array. Each item needs a distinct `name`, an exact `member` ID (or `owner` for the owner role), and either `mount` or `host`. Only mount dedicated, read-only media folders. For example,

```json
[{"name":"Home movies","member":"owner","mount":"/media/family"},{"name":"Archive","member":"owner","host":"media.example.org"}]
```

HTTPS imports require an exact public host, no redirects, byte ranges and a strong ETag. The preview enumerates at most 200 videos per folder scan. Preview again if the source changes. Manual metadata survives rescans. Duplicate review applies only within the same owner and library.

## Optional encoding

Direct playback works without a worker. Use `deployment/compose/cinema.yaml` alongside the base Compose file and provide `CINEMA_WORKER_KEY` with at least 32 random bytes distinct from application keys. Build the encoder locally. The encoder has a separate internal network, no host ports and temporary memory-backed storage. Allow CPU, RAM and scratch capacity before enabling it. The API sends one authorized original, up to 1.5 GiB, and accepts bounded transport stream segments only. Select a resolution in the player to prepare only that version and switch when ready. Options include 360p, 480p, 720p and 1080p up to the source resolution. Offline copies play at original quality. An owner can also prepare remuxed or adaptive versions from title details. The original stays available if a job fails. Long jobs may need a fresh authorization. Discarding prepared versions frees their space.

## Optional lawful transfers

Available to the assigned adult in Downloads or Add videos. The production overlay requires deployment/services/transmission/provision.sh before connecting the app. Use a dedicated [Transmission 4 RPC service](https://github.com/transmission/transmission/blob/4.0.6/docs/rpc-spec.md) for a single authorized member. Give it a separately quota-limited `/stage` volume, independent credentials and an isolated network. Block access from peers and the downloader to private networks, metadata services and the host. Disable hooks and unneeded services. Never share a Docker socket, app credentials, database or media root. Only the Go API needs RPC access and a read-only view of this staging directory. Reject configuration changes that expose RPC publicly.

Configure these variables on the API only, all prefixed `LIFEOS_TRANSMISSION_`.

| Suffix | Value |
| --- | --- |
| ENABLED | `1` after isolation and bandwidth policy are in place |
| MEMBER and ROLE | Exact active member ID and current role. Both must match. |
| URL | Dedicated HTTPS URL ending in `/transmission/rpc`, or `http://transmission:9091/transmission/rpc` on the isolated control network |
| USER and PASSWORD | Dedicated RPC login with a random password of at least 16 characters |
| STAGE | Absolute read-only staging directory in the API container |

Only use content you have permission to download and share. Peers can see the downloader address. Starting a download allows sharing while receiving pieces. LifeOS applies an unlimited transfer rate and zero seeding target before starting the job. The daemon still honors the daily bandwidth schedule. Public magnets retain only the info hash. Use an authorized torrent file for sources requiring a tracker. The open queue refreshes every six seconds. Expand **Files and controls** to change limits, file selection or queue order. Throughput depends on available peers and network capacity.

Completed downloads stop sharing. The server checks verification and automatically adds supported, selected videos to a private collection under the torrent name. This includes verified transfers left in the queue by earlier versions. The app can be closed. Titles appear as each copy finishes. Each video is validated, hashed and encrypted on the server. Interrupted copies retry automatically, and existing private copies are reused. Staging is automatically cleared when every video has a verified, complete library copy. Small, fully downloaded .nfo release notes (up to 64 KiB each) are discarded with the staged copies. Other extras, incomplete, skipped and unselected files prevent cleanup. Choose Keep temporary files before completion to retain a transfer. Removing a transfer leaves imported videos intact.

Open a folder from **My library** or **Collections**. Tap an episode to play or resume it, and use its three-dot menu for details. The edit icon inside the folder controls its name and order. Older imports use collection, series or folder names until edited. Search still finds individual episodes. The initial order uses season and episode numbers, then natural filename order. The collection belongs to the downloading member's regular private library. Sharing a title does not share the collection.

## Episodes and personal viewing progress

Give each episode a series name, episode number and season. A missing season defaults to season one. On both clients, numbered episodes play in season order within the series. Alternate cuts share an episode slot and the player favors the edition you chose. A personal queue or a playlist opened from Collections keeps its explicit order. Only titles available in the current library can appear. Offline playback uses available downloads.

**Next episode** suggests later unwatched episodes after a completed one. If an episode is in progress, use **Continue watching** instead. In the title details, mark a title watched or unwatched, or remove it from Continue watching to reset its position. These controls affect your own viewing history.

## Pause and resume local copies

Open a title, choose Download and use Pause download to stop. On Android the current piece can finish first. Downloads lists incomplete copies separately, including copies left by an interrupted transfer. Resume continues from a complete saved piece. Only finished videos get an offline Play action. The storage total counts media bytes, including completed pieces of unfinished videos, and excludes encryption overhead. Remove partial copy and Remove download affect this device only.

The browser saves encrypted 4 MiB pieces and Android uses 1 MiB pieces. A missing or incomplete Android piece restarts the transfer from that point. Local inventory is limited to titles in the currently unlocked library. Resuming requires a connection to refresh permission. Offline playback still needs the active playback key.
