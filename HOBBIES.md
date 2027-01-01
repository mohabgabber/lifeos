# Games

Home brings together the daily challenges, last activity and practice rooms. Explore includes the classic exercises and additional drills and table games. Challenges has five skill paths. Reach 90% on each step to open a four-round level 8 final. Stats shows the last seven days and activity calendar. XP rewards accuracy, personal records and the first practice of each UTC day, up to 180 XP a day. The optional household scoreboard shares only your display name and XP.

On Android, scroll and hold directly inside the practice area. Use the page arrow or Android Back to return from an exercise, or tap the selected bottom tab to return to the top of that section. Swipe across the bottom bar to switch sections while practicing.

Open Morse studio to practice, play games or see listening and sending progress. Resume Koch returns to your existing course. Audio lessons use eSpeak NG on the server and save a private WAV file in Music. Unlock both apps before creating one. The track can then play in Daily Focus or be saved through Music for offline use.

## Cognitive lab

Open Games → Cognitive lab → Exercise to choose a drill on Windows or Android. These are personal practice results. They do not measure intelligence or diagnose health conditions.

## Working memory

Read the sequence, then enter the digits backwards. For example, 4 1 8 becomes 814. Preserve zeros at the beginning of the answer. The next level adds one digit, up to twelve. A miss reduces difficulty by one level. Pause restarts the display stage if needed. Try again repeats the same sequence. The optional 12-second limit applies only to answering.

## Reaction time

Wait for the signal, then press the response pad. A premature response counts as a miss. Each fresh attempt or resumed reaction prompt gets a new random delay. Timings include input and display delay, which can vary even on one device.

Best time and median use correct responses from the same sign-in, input category and time-limit setting. Touch, mouse, pen, keyboard or assistive input, and other sources are kept separate. After five successful responses the median of the latest five appears. After ten, a second median shows the preceding five. Older attempts without input context stay in the practice log but cannot set these records. Accuracy counts misses and includes earlier attempts. The ten marks show the latest exercise results, oldest first.

## Private history

The encrypted personal log keeps at most 500 attempts across Morse and Cognitive lab. The practice API accepts a timed flag and an optional input category on a single reaction response. The server assigns a grouping key derived from the current session, strips it before returning results and reports only whether an attempt belongs to the current sign-in. It does not request a hardware identifier. Retry of a saved attempt ID cannot append a second copy.

## Morse chat and live wires

Open Morse studio → Chat, then choose a member. Both people need Games access. Tap for dots, hold for dashes, and pause between letters. Choose Simple for paddles or Retro for the mechanical key. The keyboard space bar also operates the key. Play the signals, try a private guess or reveal a translation. Only marks and separators are transmitted. Your draft stays on this screen until Send.

The cable icon rings the other member for up to 40 seconds. Either side can end the call. Once accepted, each press is audible to the other person and extends a live message in the DM. A quiet break starts a new message. Switching away from Games ends an active wire. Returning loads saved messages. Message content is encrypted in the database with the LifeOS storage key. The server processes marks and relays them over the authenticated connection. No microphone, recording, or voice track is used.

Android uses a quiet ongoing connection for background delivery. Open the bell in Chat to change delivery, notification permission or full-screen settings. Notifications group by conversation and hide names and signals. Live taps never create message alerts. The background service receives a separate credential restricted to unread counts, anonymous ringing and declining. Accepting a call returns through the normal app and device locks. A phone that has been force-stopped, restarted, disconnected or put to sleep by battery management may need LifeOS reopened to receive timely alerts. The OS decides whether to display a full-screen call or a heads-up alert. Browser ringing requires LifeOS open. A single backend instance handles live connections. A restart ends current calls and clients resync saved conversations.

## Morse course

Open Games → Morse and press **Start quiz**. The quiz plays one hidden symbol at a time. Enter the character you heard and press **Check**. Replay is available before answering. After checking, the prompt reveals the character and its code.

Level 1 uses K and M. Each subsequent level adds one symbol, up to all 41 at level 40. The ten marks show the latest quiz answers for the current level. Advance by getting at least nine of the last ten right, including a correct answer for the newest symbol. The count for today uses your device's calendar day. The reference list becomes read-only during quizzes.

Use Listen, Send or Receive to explore any practice level. Practice and retries do not earn quiz credit. **Practice misses** selects an unresolved signal and tests it again in the same direction. Sending and receiving are tracked separately. One correct response in that direction clears that signal from the retry list. Common confusions still shows earlier mistakes.

Your private account keeps the last ten quiz answers at your highest level separately. Completing a level locks in that result, even if an older device sends another answer. Using the lab cannot reset the course. The retry list and daily quiz count use the latest 500 attempts across Games. Older records without a target appear in history and do not create retries. Sync requires a connection.
