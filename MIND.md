# Mind

> Historical implementation notes. For current native clients, supported services and upgrades use the [LifeOS handbook](docs/index.html) and [upgrade guide](docs/upgrade.md). The web portal handles sign-in and downloads only.

## Focus room

Start with 20 minutes of focus and a 10-minute break. Intervals lets you choose work, short and long breaks, rounds, a daily goal and the task. Use reset to return to ready. Skipping advances immediately without crediting incomplete work. The last round includes its break.

The server stores phase boundaries, pause time, session identity and up to 1,000 completed rounds in private encrypted storage. On each sync it advances through missed deadlines. Time asleep counts toward a running session. Pausing stops the clock. A stale command returns the latest state for review. Settings and timer actions need a connection.

Reminders are optional. Only the selected sign-in session can claim the latest transition and only for 90 seconds. Moving alerts to another device changes the owner. The timer recovers after restart even when a reminder could not be delivered. Alerts require a connected running client, an unlocked Mind session and OS permission. They can be delayed by browser or device suspension. No journal text or task name is sent to notifications.

## Sound and practice

Play mix starts audio explicitly. White, brown and pink noise, rain, ocean and piano are original synthesized loops. They are bundled for offline use after the first unlock. Run `node tools/mind-audio.mjs` with ffmpeg installed to regenerate both copies. An optional local file stays on the device. Web decoding is limited to 48 MiB per local clip. Saved mixes contain the levels and timing only. A zero sleep timer loops until stopped. Android stops on an audio interruption or headphone disconnect. Background playback requires the system to keep the session alive. Leaving Mind or locking it stops playback.

Guided practice uses timed text prompts. Breathing modes support motion reduction and optional haptics on supported devices. Switching sections ends an unfinished meditation. Check-ins show daily averages of mood, stress and optional sleep in local time.

## Privacy

The private journal is separate from timer, mood, meditation, preset and mixer storage. It has its own optional PIN in addition to Mind access. Only the signed-in member can list, write or remove their entries. A Mind lock revokes the journal grant. Leaving the journal discards the open editor. Save edits before leaving. Journal entries never appear in shell search, previews or reminders.
