# Where your information goes

Verify the server address before signing in. The operator controls the server, backups and server keys. A household owner can manage members and reset member passwords. An app PIN controls access in LifeOS. It does not keep records secret from a server operator with access to those keys.

| Feature | On the device | Server and external services |
| --- | --- | --- |
| Journal | Drafts and playback | Writing and media sync to your server. Transcription uses the configured worker. Cloud narration sends text to the server. |
| Health and Daily | Permissions, sensors, unsent events | Imports can sync health measurements, app use and routes. Product lookup may contact Open Food Facts. Configured AI services may receive images. |
| Finance | PIN-protected views and downloads | Private records and shared items sync. Intended recipients can read shared information. Quote providers may receive price requests. |
| Browser | Classification and pending samples | A paired browser can send domains, categories and time totals to the selected server. Pause or disconnect from its popup. |

## Manage your records

Open **Settings → Privacy Center** on Android or Windows. Verify the server address, pick a category and unlock the corresponding app if protected. Export and deletion both require your current password and your second factor if enabled. The server checks access again during an export. Performance reporting defaults to off. The diagnostic preview stays local unless you copy and share it. Expand AI and voice services to inspect Cloudflare coaching, optional photo analysis and Journal transcription. The browser companion explains its data handling in Browser preferences.

| Category | Included private data |
| --- | --- |
| Journal | Written entries, embedded references, attached photos, recordings and available transcripts |
| Earlier reflections | Private writing, prompts and recordings from the earlier reflection tool, behind its own access checks |
| Location history | Recorded visits, GPS points and saved place names |
| Website and app use | Domain and application activity summaries |
| Planning | Personal tasks, events, appointments, shifts, time blocks, groceries and plans |
| Time | Work, timeline and activity completion records |
| Daily health | Activity, sleep, measurement, nutrition, photo, recipe, training, coffee and medication records, with Daily and Health access |
| Daily reflections | Meditation, reflections, thoughts, sound and focus logs with the additional wellbeing access check |
| Health | Logged entries including meals, measurements, routines, workouts and saved foods |
| Health profile | Personal coaching profile, photo analysis and cloud settings |
| Daily coaching | Coaching preferences and cloud settings |
| Health goals | Current targets, previous values and plans |
| Progress photos | Photos, dates and viewing angles |
| Mood and meditation | Mood entries, meditations, mixes and sound presets |

Finance has its own transaction export. Manage ledger entries, shared accounts, shared projects and personal media libraries in their respective apps. The categories above do not remove your account, change shared balances or expose other members' records. Shared copies and snapshots in other apps are independent.

### Save an export

The export is an **unencrypted** ZIP. Keep it in a private folder. Windows lets you select a folder. Android stages the transfer in the private cache, prompts for a destination and removes the staging file when finished or cancelled. A system interruption may leave temporary data until cache cleanup. Leave enough space for both the temporary file and the final export on Android. If access expires during a long transfer, unlock again and choose a shorter date range.

- Record files are UTF-8 JSON under `records/`. Timestamps are in UTC. The date filter uses creation dates for records and observation dates for GPS points. Saved place names have no creation date and are included only when you select all dates.
- Files in `attachments/` use hexadecimal UTF-8 identifiers. Journal media use the media ID. Progress photographs and earlier voice notes use the parent record ID. Raw PCM files contain signed 16-bit little-endian mono samples at 16 kHz.
- GPS points are separated by UTC day under `routes/`. Times are Unix milliseconds. Latitude and longitude are in decimal degrees.

### Erase a category

Sync pending edits first. Type **DELETE** to confirm. The server removes the category across **all dates**, including attached files and associated previews. The completion message reports records, not individual files. Reopen cached views on other devices. Private exports, offline copies, unsent edits, cross-app snapshots and backup archives are separate. Ask the operator when backups expire. Restoring an earlier database may also restore erased records and earlier deletion boundaries.

For automatic imports, the server retains the latest deletion time per member and category. It ignores historical GPS samples and cumulative summaries that began before that boundary. Step, browser and app-use totals can resume with a new full day. Clearing routes also revokes location writer grants until tracking is resumed. Opaque record IDs block retries of erased Journal drafts and Health entries, while Daily mutation receipts reject repeated requests. These safeguards retain no record contents. A deliberate new entry or file import is separate.
