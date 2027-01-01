# Private video and music imports

> Historical implementation notes. For current native clients, supported services and upgrades use the [LifeOS handbook](index.html) and [upgrade guide](upgrade.md). The web portal handles sign-in and downloads only.

In Cinema, open Add videos or Downloads. In Music, use Add music on the web or select YouTube link from the plus menu on Android. Paste a public link you are authorized to download. The server stores video in Cinema as MP4 and audio in Music as MP3. The initial library is private. Restricted accounts, the concealed Cinema scope and Cinema profiles below age 18 cannot queue external imports.

A link containing a list ID selects the entire playlist. Remove that parameter to import only the video. Up to 5,000 entries are accepted and repeated video IDs are skipped. Music creates a private playlist on the first successful recording. Cinema puts the titles in a personal playlist under Collections. Reusing a Cinema playlist name adds to it. The worker checks library quotas for every item. Jobs survive app restarts and leaving the screen. Cancel stops the remaining work. Retry skips completed entries. Dismiss removes the queue entry while keeping imported recordings.

YouTube may restrict access to public videos from a hosting provider. The worker uses no YouTube accounts or credentials. Live, protected, private and sign-in-only material is unsupported.

The service paces downloads. When YouTube requests human verification or rate-limits the server, both libraries pause outbound requests for 15 minutes. The affected job waits 16 minutes and automatically retries once. A continued challenge stops the job and preserves completed items. Retry later to resume. A private or protected item is skipped within a playlist. A rejected media request stops the import without claiming that the video is protected. No link is sent to a downloader website.

## Optional desktop importer

Run `node backend/tools/import-youtube.mjs` in a terminal on a trusted computer with Node 22.13 or newer, yt-dlp and ffmpeg on PATH. Enter your own HTTPS LifeOS address, destination and permitted link. Check the displayed origin before signing into LifeOS. The importer supports your password, second factor and library PIN. The session lives in memory and the program requests sign-out when finished. It does not ask for YouTube credentials. It uses the same per-file upload and checksum checks as the browser. Temporary files use the local system temp directory. Refresh the target library after import.

Desktop imports are independent from server jobs. Cancel an unfinished server job first. The desktop tool skips identical files and creates a new Music playlist on each invocation. A partial import keeps completed recordings. If access expires, sign in again and reselect the link. Use a folder with sufficient free space for both originals and converted output.

## Server operation

Build the image from `deployment/services/youtube` with `docker build -t lifeos-youtube:2 .`. On the configured production host, run `bash provision.sh` there after provisioning the private Cinema control network. The service has no host port, database access or Docker socket. Its key and host address list are outside the repository. The app reads LIFEOS_YOUTUBE_WORKER and LIFEOS_YOUTUBE_KEY from the existing private media environment file on the next deployment. Keep that file out of logs and backups without encryption.

The worker handles one item at a time and accepts only a normalized identifier, output type and size limit. It drops privileges after installing its network policy. It needs free scratch space for source media, output and temporary streams, with a 22 GiB free-space reserve. A restart clears stale worker scratch directories. Queue payloads use authenticated encryption in PostgreSQL. Duplicate matching is scoped to one member and library. To update the pinned downloader, rebuild the worker image and recreate its service.
