# Daily · 1.18

> Historical implementation notes. For current native clients, supported services and upgrades use the [LifeOS handbook](docs/index.html) and [upgrade guide](docs/upgrade.md). The web portal handles sign-in and downloads only.

Daily joins Body, Mind, Planner and Insights in one app. Existing Health and Mind clients still use their original API paths. The modern preferences request sends X-LifeOS-Daily. A read adapts the list in memory. Original entries, goals, settings, PINs, and the separate journal remain in their original namespaces. The Daily board reads each source only after that source grants access. It never fetches Mind journal contents. Owners can manage access without being able to read another person's private records.

## Using Daily

- Today shows real readings. A dash means unavailable. Customize changes your targets, water and coffee quantities, card visibility, density and theme. Long-press a phone card to move, hide or resize it. The phone bottom bar order can change. Apps stays at the bottom right.
- Body contains the existing local food catalog, meal calculations, barcode search, photo matching, workout logs and step counter. Save a recipe with ingredients in Body. Use Meal on Today to repeat it or copy a day. The separate recipe notes form holds preparation notes and costs. Purchases never become meals automatically.
- Planner supports repeat patterns and time blocks. A positive reminder lead time schedules an entry on the LifeOS wall. Drag to change dates. The web importer accepts a limited iCalendar subset and rejects unsupported recurrence patterns or foreign named time zones. Android calendar import makes private copies of event names and times. It cannot change the source calendar. Review deleted or moved events in Daily.
- Mind retains the focus clock, Music chooser, generated ambience mixer and separately protected journal. Practice adds original English and Arabic cues, custom scripts, breathing timers, presets, optional mood and haptics. Device voice on the web uses a local speech voice when one is available. Keep the practice view open for cues. Operating systems may suspend audio and timers. Music playback has its own player.
- Insights separates the planned schedule from actual intervals. Simultaneous activities may appear in two categories. Tracked time counts the union. Screen totals never add two phones together. Goal suggestions require five recorded days and four misses over the prior seven days. Correlation requires at least 14 paired days and an absolute coefficient of 0.45. These are descriptive statistics only. An owner cannot see these results for a different member.

## Routines

Choose Quick log and Routine. Start with Morning, Work, Exercise, Relaxation or Bedtime, or add your own steps. Reorder them, enter durations in seconds, mark optional steps and save. Each saved routine is reusable. Open it from Today or Planner to run it. Older lists of step names work as checklists. Changes to a plan affect future runs.

Only timed intervals advance automatically. Durations on other steps are countdowns. Water, Music, Planner and Focus open existing features and require their usual access. Choose Done to move on or Skip for an optional step. Pause preserves the time left. Ending early discards the run. Completion records list unskipped steps and never record exercise, medication or other measurements on the user's behalf.

Scheduled starts require choosing Scheduled and explicitly enabling automatic start. Editing a step clears this approval. Passive mode suppresses starts. The server checks each minute, ignores starts more than an hour late and never replaces an active run of the same plan. Its clock tracks elapsed intervals while devices sleep. Running a routine requires connectivity. Reload or reconnect to see progress from another device. A delayed action cannot advance a different step.

### Optional triggers

Choose After sleep sync, Shift starts or Shift ends. Enable automatic starts. Each routine can respond once per local date covered by its schedule. Without a repeat pattern, only the selected date qualifies. Passive mode suppresses these triggers. Shift times come from Planner, including overnight shifts. A shift boundary can be processed up to one hour late.

A wake trigger uses a new Health Connect sleep import or a high-confidence Sleep API estimate lasting 3 to 16 hours, ending within the past hour. Body must be unlocked for sync. Manual, corrected, older and lower-confidence records cannot start a routine. The routine begins when synced. No sleep measurements enter the routine. A person with access to the member's Daily screen can infer the approximate sync time from its start.

## Progress photos

Open Body and choose **Progress photos**. Choose a JPEG or PNG up to 10 MiB and 20 megapixels, review its date and view, then save. Use the phone camera or file picker. Select two dates to compare photos, or filter by view first. Photos require an online connection and are kept separate from the numerical log and its JSON export.

The server applies orientation, removes metadata and stores an encrypted JPEG up to 1,920 pixels on its longest side with a smaller preview. Only the signed-in member can retrieve them through the Body access gate. Deleting a photo removes both versions and invalidates their links. The original image on your device is unchanged.

## Sources and privacy

In Daily, open the menu and choose Data sources. Each source is optional. Enabling imports can include recent history. The phone counts steps through the existing Body controller. The operating system controls whether background collection runs. Health Connect reads only the data types you allow. Daily can read them on open or in the background with separate permission. Aggregate measurements include the most recent authorized reading for each day where available. Height, lean mass, body fat, oxygen, heart rate, exercise and recorded sleep stages require a compatible data source. Lean mass and muscle mass are distinct. Ordinary activity detection does not use location or microphone access. Places is a separate opt-in.

To enable imports with LifeOS closed, select the sources you want, then turn on **Background sync**. Android may ask for permission to read Health Connect in the background. If it is unavailable or you decline, Health Connect stays on foreground sync. Other selected sources can still sync. Choose Phone sensor in Body before enabling sync to include its step totals. Review the last successful sync in Data sources.

Android schedules a network job about every 20 minutes and requests an earlier one after a sleep report. Battery restrictions, a force stop or lost connectivity may delay delivery. The job retries recent summaries and checks up to seven prior days of Health Connect data twice daily. It keeps a separate encrypted upload credential on this device. The server accepts only the approved sources for that sign-in. A Daily or Body PIN, a device lock in LifeOS, a revoked session or a disabled app blocks automatic uploads. Sign-out clears the phone configuration. Turning a source off stops collection for that source. Turning background sync off leaves foreground imports available.

Google Play services can deliver estimated sleep and activity transitions. Availability depends on hardware, permissions, Play services and battery restrictions. The conservative optional fallback looks for a screen-off interval of 3 to 12 hours with both a sample taken while charging and an alarm within 45 minutes of the next screen activation. These low confidence estimates are editable. A manual correction takes priority over an overlapping Health Connect entry, followed by Sleep API and fallback estimates. Time at rest may differ from time asleep. No readings are a diagnosis.

Usage access allows local event reconstruction. Names of app packages, use durations, hourly activity, activation and launch counts can sync to the member's private account. Usage access never collects interaction contents, GPS, documents or screenshots. Android may provide incomplete events. Counters describe observed foreground transitions, which can include activity changes and exclude very short launches. A battery-aware job stores short-lived encrypted summaries every six hours, or about every half-hour when the sleep fallback is enabled. Signed-in Daily imports available records on load or resume. The client can retry offline edits after unlocking again. Initial sign-in and opening a new protected session require the server. A stale edit stays queued for review. Long-press the phone's pending status to discard a conflicting change.

Phone usage also offers a separate Screen time during plans switch on Android. With both switches on, Daily measures the intersection between screen-on intervals and private Planner appointments, shifts, and events or blocks categorized as Meeting or Work. Measurement starts when enabled. Open Daily to refresh the breakdown. Screen-on time can include idle use. Each day combines overlapping meetings once and combines overlapping work periods once. A meeting during work can contribute to both totals. Individual entries may overlap. The phone sends minutes linked to the private item ID. Raw screen events remain on the device. Up to 512 recent occurrences and 45 individual entries per day are included. Edits can change the next calculation. Historical totals can outlive a removed plan until retention or deletion.

### Quiet periods on Android

Choose **Daily → Data sources → Quiet periods** on each phone. The feature starts off. To enable it, allow notifications and Do Not Disturb access in Android, choose intervals, save and confirm. You can select focus intervals, private appointments and meetings, or work shifts independently. The rule allows alarms, media, calls, messages, system sounds, reminders and events. Android and any other modes still apply. Passive mode clears scheduled starts on the next sync.

The phone stores up to 256 upcoming time ranges encrypted in Daily's local cache. Titles, invitees and notes are excluded. Only your own incomplete, unshared plans qualify. Appointments and shifts use their Planner time. Events and blocks use the Meeting category. Each period is limited to 12 hours. Open Daily to refresh the next seven days and sync edits from other devices. A paused or finished focus session ends its own period after sync. A second overlapping event can keep the rule active.

Use **End early** on the ongoing notification to skip the rest of a combined period. **Remove quiet periods** deletes Daily’s rule when policy access is available. You can also disable or delete it in Android Modes. Alarms are inexact, so battery management can delay changes. If permissions are revoked, check Android Modes for any remaining rule. Logging out clears saved times and cancels scheduled starts.

Strict or Deep focus uses an optional visible Android panel for selected supported social, video and game packages. The panel is a pause prompt. It is dismissible, never traps the user, and does not grant device administrator, accessibility, or system notification privileges. Enable usage access first and explicitly allow display over other apps for a stronger prompt. The user starts a session and can stop it from the foreground service notification or Data sources. Reminders last at most three hours. Sampling slows when the screen turns off. A schedule does not grant background start privileges. LifeOS cannot promise full device lockdown.

A home widget can rotate its shortcut with the arrow. Water remains available separately. Add the Daily focus tile from Quick Settings. A shortcut must pass system and application gates. Health metrics are kept off the launcher.

## Data lifecycle and delivery

The additive migration creates an encrypted Daily item namespace, opaque idempotency receipts and a next-reminder index. A five-minute bucket on the shared wall combines coincident reminders for the member. Daily and weekly reviews are opt-in at 20:00 in the saved time zone. Passive mode suppresses reviews and suggestions. The selected activity retention applies to usage, activity, timeline, override and completion records by last change. Default retention keeps records. Erasing Daily requires access to Body and Mind and leaves pre-existing Body, Mind and journal records intact. Delete those separately at their own gates. Opaque replay receipts prevent a delayed sync from restoring deleted records. Exported JSON and CSV copies are readable files and should be protected by their owner.

## Private journal

Search titles, entry text and types locally while Journal is open. Journal, Gratitude, Worry and Reflection entries can include a typed note, one voice recording or both. Transcription is not used. The microphone requires an explicit recording action. Clips run from one second to three minutes. Leaving the editor discards unsaved audio. Backgrounding the app or hiding the browser tab stops an active recording or playback.

Saving uploads mono audio at 16 kHz over the authenticated session. The server seals the audio in chunks. Reading requires the current entry version, the owning member and both Mind and Journal access. No public audio link is issued. Editing text preserves audio. Remove recording and save to detach it, or delete the whole entry.

Inside Journal, save a question in Writing prompts and select it to start a new entry. Questions stay in the protected Journal. An entry keeps its own copy when you update or delete the prompt. Morning intentions, evening reflections and achievements can be searched together with other entries.

The Mood calendar combines the original Mind ratings with Daily check-ins by local day. Empty dates have no score. During focus, Capture thought saves a short note to Daily without changing the timer. During a break or after a session the inbox highlights pending thoughts for optional review. Mark reviewed to keep the thought in Daily history. These are Mind-protected Daily records, separate from the extra Journal lock.

## Recipe costs

In Body → More tools → Recipe notes, choose Estimate from Finance. The picker needs an online session, Body access and permission to open Finance. Enter the Finance PIN if prompted. It searches your own expenses, starts with common food categories and shows up to 40 candidates. Use a merchant or category to narrow the search. Choose up to 16 purchases and a whole percentage of each. Set the number of servings before opening the picker. Without a value it uses one serving. The estimate uses live amounts, keeps each currency separate and rounds the sum and per-serving value independently. A manual ingredient cost remains independent.

Only encrypted references and the chosen percentages go into the recipe. The picker closes when hidden or after a short expiry. Closing it requests a lock if it opened Finance. Remove missing purchases to clean up stale links. Enable the optional Quick meals suggestion to view the recipe later. Opening a suggestion, linking a purchase or deleting a link never records consumption or changes a Finance transaction.

## Scheduled focus

In Daily → Mind → More tools, edit a Focus profile or Discipline rule. Pick a start time, shift start or shift end. Use the start and end fields for the duration and Repeat for eligible days. Approve automatic timer starts and choose Proactive or Custom in Customize Daily. An unapproved rule cannot run. Passive and Assisted keep scheduled focus off.

The server checks pending schedules every minute. Automatic starts require current app permissions and at least one live session with both Daily and Mind available. Existing and paused sessions take priority. The timer can start once per profile per eligible local date. A start delayed five minutes or more is skipped. Each profile keeps the last 20 outcomes in Timer history. Editing the profile or disabling future starts leaves the current timer alone. Dismiss it with Reset.

Choose Join to count only remaining whole minutes from that point. A missed session contributes no focus minutes. The previous interval settings return when the schedule finishes or is reset. Android app reminders and Music require an explicit start on the phone.

## Android home screen summary

1. In Daily, open the top-right menu and choose **Home screen widget**. Select up to three figures in display order and two different shortcuts. Save. Open Android’s widget picker and place **Daily summary**. The original **Daily shortcuts** widget remains separate.
2. Open Daily to refresh the panel immediately. The time in the header is the last full sample. Steps, water in millilitres, sleep in hours, screen minutes, a private appointment time, current routine progress and focus are available. Tomorrow’s appointment starts with +1. During a running focus session the clock counts down. Otherwise Focus can show today’s minutes or a paused state.
3. Anyone who can view the launcher can see the figures you chose. Start with shortcuts only, or choose **Hide all figures** and save to return to that state. A registered PIN on Daily hides every figure. A PIN on Body or Mind excludes that source even during a temporary unlock. A denied or expired source also stays hidden. The widget never receives appointment titles, notes, package names, media, or journal text.
4. The app saves the selection in secure storage for this device session. Readings stay in memory inside the provider. Android’s launcher may cache the last render. The app requests a refresh or clear at the earlier of local midnight, the access deadline or 30 minutes. Android can defer that callback. With automatic refresh off, reopen Daily after a restart or when the figures expire. Sign-out requests immediate clearing. Remote policy changes take effect on refresh or expiry.
5. If you select **Steps** and enable **Phone sensor** in Body, the running counter can refresh that figure during the current display window. Updates are grouped over 20 seconds. This does not renew access. Manual corrections, overlapping sources and time-zone changes need a new Daily calculation. The counter itself makes no network requests.
6. Shortcut buttons reopen Daily under the regular session and PIN checks. Water can log the configured quick amount. Start focus can begin the configured timer. Tapping the Water or Focus figure itself simply opens Today. All instances share the choices for this session.

### Optional background refresh

Turn on **Refresh in background** under **Home screen widget** and save. The switch starts off and requires at least one visible figure. The option is unavailable while LifeOS requires device authentication. Android can request a fresh sample roughly every 20 minutes while a Daily summary widget is placed, the network is available and the battery is above Android's low threshold. Doze and vendor power policies can delay jobs. A failed request never extends the previous sample. The widget can show shortcuts alone until a successful refresh. Open Daily after a time zone change to authorize the new zone.

Only synchronized records appear in the server sample. A phone counter can update a phone-only step total locally. This job never uploads sensors, advances the saved focus timer, opens a journal, claims alerts or sends reminders. The launcher receives only the selected figures and actions. Hiding the figures or switching off background refresh removes the local ticket. Removing the last widget stops the job.

The signed-in client sets the selection with `POST /api/v1/daily/widget` using up to three distinct card keys and the local IANA zone. Empty cards revoke the selection. The server stores a digest and an encrypted selection in `lifeos_daily_widget`. Each enrollment replaces the previous ticket for this session. Android protects the configuration with a Keystore key. The job never needs the account bearer token. It posts an empty object to `/api/v1/daily/widget-refresh` over HTTPS using the separate Widget authorization scheme. The response is limited to the current day, sample and expiry times and the selected numeric figures. The appointment card can include tomorrow's next start time. Each refresh checks the session, member status, parent policy, selected source policies and PINs again. Signing out on the server removes the grant with the session. Purging Daily removes all of this member's widget grants.

## Coverage and remaining work

Daily includes a shared launcher, notification wall, dashboard, planner, Android device imports, practice studio, personal history and reports. The optional Windows companion remains outside this release.

The optional Windows companion design is local and disabled by default. A foreground tray process would read only foreground executable identity and idle duration. It would collapse intervals before encrypting them, honor pause and exclusion controls, and send owner-scoped summary intervals through Daily sync with per-device idempotency identifiers. It must never capture a window title, document path, input, notification, communication or screen.

The consolidated local pass covered the PostgreSQL migration, per-member isolation, protected source denial, replay behavior, independent journal PIN, overlapping intervals, daylight-saving reminders, notification grouping, offline entry and recovery, a desktop and 360-pixel browser, Flutter layouts and an arm64 debug build.

## Profile music

In Daily → Mind → More tools, edit a focus profile or an approved rule. Choose an album, playlist or song from Music. The profile saves the display label and the selection. Albums use the album artist and title. Songs and playlists use their Music IDs. It cannot read a protected Music library without unlocking it. Clearing a choice removes it from the profile and leaves the original recording alone.

Choose a saved profile from the web focus room or start the profile on Android. Automatic schedules remain silent until you join. To hear the selection when joining, turn on **Play music when I join** in the scheduled profile. The device rechecks both the session reference and the saved profile version. Music resolves the current track list at playback. Albums play in disc and track order. A compilation uses its album artist. Untagged singles stay under Songs. If you rename an album or change its album artist, choose it again in the profile. A changed profile, a dismissed session or a missing Music grant cannot silently start the associated recording.

## Focus and app navigation

Turn on **Pause before opening other LifeOS apps** in a focus profile or approved rule. Select the apps that should open immediately. The app library, Daily, authentication and Settings stay available. Gentle asks once, Strict asks for a separate exception, and Deep focus adds a delay of 1–120 seconds before the second confirmation. An exception lasts up to five minutes for the selected app, ending sooner if the current focus period ends. Existing work stays open. All normal role checks and PINs continue to apply.

The pause starts on the device or browser tab where you explicitly start or join the focus session. It is kept in memory, ends at the local deadline, and clears on exit, reload, sign-out or a confirmed reset. A paused timer and a break allow navigation. Changes made on another device take effect here when Mind next refreshes the timer. The Android package list is under **Android app rules** and needs separate device permissions.
## Focus steps in routines

Under Mind → More tools, create or edit a focus profile or approved rule. Select **At a linked routine step** and approve automatic timer starts. The interval between start and end sets the duration. In a routine, add a required **Start focus** step and select the profile. Select **Manual start** to unlink it. Saving a changed step list turns off the routine's own automatic start until explicitly enabled again.

In Proactive and Custom modes the timer can begin once when the step is reached. The routine determines timing. An unavailable grant, a changed profile, an existing session or a delay of five minutes skips the start. Pause and resume do not retry it. The step waits until you mark it done. Joining in Mind starts credit for the remaining time and applies the approved device options. A started focus session has its own controls. Ending a routine does not cancel that session.

## Mixing music and background sounds

In Daily → Mind, play an album, playlist or song from Focus. Open Sounds and tap **Play mix**. Music and the sound mixer have independent volume controls. Lowering one sound to zero releases its player. Raising the level brings the sound back. The mixer sleep timer and fades affect ambience only. A saved mix keeps levels and timing. A personal audio file stays on its original device.

Android includes the built-in sounds. The web app fetches the six recordings separately after opening Mind, then keeps them in memory for that page. With browser data saving enabled, only requested sounds are fetched. Offline mixing requires the selected sounds to have loaded first. Music still checks its own access and playback permissions.

## Continuing a routine after focus

Choose a required Start focus step, link a current approved profile, and turn on **Continue after focus and break**. Each step has its own switch, off by default. Join in Mind and finish the focus round. Daily checks the linked session after its planned focus and break interval. A completed round advances to the next step, which can launch another approved profile. Each new session needs its own join. A timer that was never joined earns no minutes.

Daily checks access and the saved profile version again at the deadline. A missed, skipped, replaced or still-paused focus round leaves the step for manual confirmation. Pausing the routine switches that step to manual continuation and leaves Mind independent. A late check of five minutes or more also stops automatic continuation. A focus timer that was paused and resumed can extend the deadline. Normal tasks, water logging and optional steps still need their own confirmation.

## Exceptions for automatic focus starts

On the web or Android, open Mind in Daily, choose a focus profile or rule and select an automatic trigger. Expand **Schedule exceptions**. Select the days on which starts are allowed and optionally set a pause through the end of a date. Both use the saved profile’s time zone. The selected days can narrow the existing repeat pattern for scheduled and shift starts. Linked routine steps use their routine’s timing. Manual starts remain available.

**Skip if my event or appointment overlaps** checks unfinished events and appointments created by this member, including recurring items. It compares the planned focus interval, excluding the break. Back-to-back intervals are allowed. Other people's shared events, tasks and shifts are excluded. Only the result appears in Timer history. The check runs when Daily attempts a start, so adding an appointment later leaves an active timer alone. A skipped linked step remains available for manual completion. After editing a linked profile, reselect it in the routine to approve the new version.

**Clear exceptions** restores all days, removes the pause and turns off calendar checks. The original trigger, repeat setting and approval stay in place.

## Routine and shift conditions

In Daily → Mind, edit a profile or rule. Choose **When a routine finishes** and select a saved routine to start the timer on completion. Alternatively, open **Start conditions** for an existing automatic trigger. **Routine today** can require a completed run or require that the run is still unfinished. The day follows the profile time zone. **Shift hours** checks whether the trigger time is inside or outside one of your active Planner shifts, including overnight and recurring shifts. The end of a shift counts as outside.

Select **Approve automatic timer starts** after changing conditions or exceptions. Use Proactive or Custom mode and keep the relevant app permissions active. An automatic timer waits for you to join before crediting time or activating music or device controls. It respects the repeat pattern, schedule exceptions and an existing timer. A missed trigger is never deferred until the conditions change.

Only a completed run of the selected routine version with at least one unskipped step counts. Cancelled runs, manual completion notes and runs started before this feature was installed are excluded. Deleting a completion removes its evidence for future checks. Editing or deleting the chosen routine invalidates the link, including an unfinished condition. Select the updated routine and reapprove it. Timer history shows a short outcome without the routine name or shift details.

## Schedule suggestions

Open Today or Insights and look under Recommendations. Daily offers a shift, a focus profile or a schedule for an existing routine. Each suggestion shows the matching days, comparison period, typical duration and proposed next start. Review opens the editor. Nothing changes until you save. Automatic starts stay off until you approve them. A new shift can affect shift rules that you already approved.

Daily uses up to 28 completed days within the selected report period. It takes the first qualifying start each day for work logs, completed focus rounds and manual runs of a current routine version. Work and focus intervals must last at least ten minutes. Focus start times are estimates based on the end of the round and credited minutes. Routine notes, skipped-only runs and other members’ records are excluded. A locked Mind source contributes no focus history.

At least five starts and 70% of recorded days must fall within half an hour of the median local start time. The matching dates must span at least a week and include a day in the last week. Weekday and weekend proposals follow your weekend setting. Daily skips overlapping shifts and scheduled focus profiles at the proposed first start.

**Customize → Schedule suggestions** lets you require 5, 7, 10 or 14 matching days, or turn suggestions off. Passive mode hides them. Dismiss hides a category for today. Disable similar hides it until you restore disabled suggestions.

## Compare usage by app

Allow **Phone usage** on Android and choose **Insights → Time by app**. Choose the report period. Sort by total minutes or launches, or select Allowances to see apps with saved limits ranked by days over. Expand an app to review its details, set a category, or set and edit a daily allowance from 1 to 1,440 minutes. Allowances help you review your time. They never block an app. Focus restrictions have separate controls.

Daily uses the same single phone snapshot as the screen chart. Period totals include today. The comparison uses the two most recent equal windows of completed days in that period. Each window must contain at least two readings for this app. Missing readings stay unknown and do not lower either average. Android may omit apps, truncate the breakdown or supply an incomplete first day. Only launches reported alongside an app's time contribute to its count.

Days over are measured against the current allowance, including for past days. Today is shown separately. A review appears for at most one app when at least four of five or more recorded days exceeded that allowance in the last week within the selected period. Passive mode, Dismiss and Disable similar hide the suggestion and keep the report available.

## Custom automation

Open **Customize → Automation → Custom**. In **Custom automation**, turn individual starts or reviews off and save. Existing scheduled times, profile approvals, PINs, permissions and calendar exceptions still apply. A switch cannot create an approval. Turning a switch back on waits for the next eligible trigger. Starting an activity yourself is always available.

- **Routines** has separate controls for a schedule, waking up, the start of work and the end of work.
- **Focus timers** separates scheduled starts, work starts, work ends, linked routine steps and routine completion. Disabling linked steps also leaves you in control of advancing past an existing linked step.
- **Recommendations** separates goal reviews, associations between activities and app time reviews. Charts remain available. Schedule suggestions retain their own threshold and switch.
- **Android** controls automatic quiet periods. Use Data sources on the phone to choose the periods and grant access. Open Daily on the phone to apply a setting changed on the web.

The switches apply only in Custom mode. Previously approved actions are preserved if a switch is unset. Passive mode pauses starts and hides recommendations. Assisted permits approved routines and quiet periods. Proactive also allows approved focus starts.

### Daily app reminders and browser sync

Open Daily → App limits. Android shows eligible launchable apps and excludes system and safety components and requires usage access and display-over-apps consent. Select individual apps, whole-minute allowances and optional weekly windows in local time. A window crossing midnight starts on the selected weekday. Usage counts throughout the day. An optional adaptive mate-in-one exercise gates the normal continue button. Emergency access gives two minutes and the persistent notification can stop all reminders. Focus and app limits can run together. Weekly reminders can restart after a reboot or update if you select that option and the required permissions remain available. If Android stops the service, start it again.

Windows uses only recently observed foreground executable names from opt-in app usage. Tray reminders are voluntary and dismissible. Right-click the tray icon to pause them for an hour. Quiet hours and Windows notification settings may suppress delivery. The optional on-screen pause adds a five-second wait while the chosen app has focus. Emergency access, an hour-long pause, or switching windows dismiss it. The panel does not lock the desktop, terminate applications or intercept input to other programs.

### Places and recovery

Start a timed Android Places session from Daily and allow location and notifications. A foreground notification lets you stop at any time. Places does not start on boot. Lighting and air pressure are optional observations when supported. Device-encrypted local history is limited to 4,800 samples and uses a rolling 30-day window, pruned on the next capture. Forget places clears the local history and labels. Choose a name and radius around a reading to estimate visits. At least two matching readings within 25 minutes are required. Accuracy, sampling gaps and power settings can affect the estimates.

Coordinates and ambient readings stay on the phone. Only explicitly selected sync sends the private visit label and times. Choose a one-time import or allow future visits when Daily opens. Disabling future sync does not erase previously imported visits. Insights compares recorded visits to focus, exercise and work without counting visits as additional activity. Resting pulse, heart rate variability and breathing rate are a separate Android Health Connect source with separate permissions.

Daily → Insights → Chrome supports a separate background opt-in after profile pairing. The extension keeps seven days locally and sends only cumulative domain minutes, approximately every five minutes while Chrome is running. Sign-out, grant revocation, a Daily or Health PIN, and account or session expiry stop uploads. Pause stops sampling and upload. Disconnect deletes local rows and revokes the grant. Retry disconnect online if the server was unavailable. Disconnecting does not erase previously imported reports.

Cross-metric recommendations compare at least 14 complete paired dates and require at least four days in each comparison group. They exclude missing data and today's partial readings. Treat associations as ideas for experiments. Passive mode and the pattern-review switch control these suggestions.
