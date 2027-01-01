# A short tour of LifeOS

These views use fictional entries and a sample timer. The screenshots come from the same Flutter screens used in the Windows and Android apps.

## Journal on Windows

Open **Journal** and select **+**. Give the entry a title, then write directly on the page. Type `/` at the start of a block to insert a heading, checklist or image. Use the microphone to record a thought without leaving the editor.

![The Windows Journal editor with a title and two short paragraphs about a walk by the river](journal.png)

## Journal on Android

Add another thought today and it joins the same day. Open a day to read its entries together. Search the journal or use the calendar to return to an earlier entry.

<img src="journal-phone.png" alt="Android Journal with two entries together under Today and earlier days below" width="340">

## Daily on Windows

Choose **Focus** for timed rounds, **Timer** for an open session or **Countdown** for a fixed amount of time. Link a project if you want to track the work there. Select the floating clock to return to the session in Daily.

![A paused work timer inside the Windows Daily workspace with the sidebar and desktop tabs visible](focus.png)

## Recreate the screenshots

With the Flutter SDK set up and package dependencies installed, run the following from the repository root.

```sh
cd mobile
flutter test --no-pub tool/preview.dart
```

This writes three PNG files into `docs/`. The renderer uses the Flutter SDK's Roboto fonts and installed Windows fonts where available. If it cannot locate the SDK, set `FLUTTER_ROOT` to your SDK folder or pass `--dart-define=LIFEOS_PREVIEW_FONT=/path/to/font.ttf` to supply a fallback font. The phone view uses an Android layout in the Flutter test environment.

For a separate set of screenshots at 140% text scale, append `--dart-define=LIFEOS_PREVIEW_LARGE_TEXT=true`. These go to `mobile/build/large-text/` so the published images stay unchanged.

## Check responsiveness on a device

Use the same hardware, refresh rate, power mode and sample account for both builds. In the mobile directory, run `flutter run --profile -d windows --dart-define=LIFEOS_PROFILE_UI=true` or substitute an Android device ID. Compare startup, scrolling through the same entries, switching tabs and leaving the app idle. Check CPU, memory and frame timing in Flutter DevTools.

The optional local log summarizes framework timing while frames are arriving. It compares the slower of build and raster time against one refresh interval and counts pointer presses followed by a scheduled frame that took more than 100 ms to finish on the UI thread. It cannot measure when pixels reach the display. Use a device trace to confirm any suspected delay.
