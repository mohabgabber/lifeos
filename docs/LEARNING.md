# Learning

> Historical implementation notes. For current native clients, supported services and upgrades use the [LifeOS handbook](index.html) and [upgrade guide](upgrade.md). The web portal handles sign-in and downloads only.

Open Learning from Home. Each account has its own private courses, files, marks, exam attempts and review history. Its PIN is independent of the Finance PIN. Choose **Create course** to write a lesson, or **Import** to review a course before publishing it. Schedule an unfinished lesson for a local date and time. The shared LifeOS notification wall shows a generic study reminder even when Learning is closed. Open Learning to see scheduled courses first. **Study now** opens the earliest due lesson with completed prerequisites. Complete the lesson or clear the reminder to remove it from the schedule.

The server checks once a minute and groups reminders in five-minute windows. Signed-in clients refresh the wall while active. This is an in-app notification, with no separate operating system alarm. The wall never includes the title or lesson. The server indexes opaque course identifiers and due times, and keeps the lesson details encrypted. Open courses with older schedules once to include them in the shared wall.

## Preparing a course

The smallest upload is a UTF-8 text lesson, a JPEG or PNG illustration, audio, an MP4 or WebM file, or a PDF. Export slides to PDF. Playback depends on the codecs supported by the client. An authorized direct HTTPS link must support byte ranges for files over 32 MiB. Protected links requiring browser credentials are unsupported. Select the same original file or link to resume an interrupted transfer.

For structured content, use [the example](../backend/contracts/course/example/course.json) and [the course schema](../backend/contracts/course/course.schema.json). JSON without media can be uploaded directly. Put media under an assets directory beside course.json. Reference an asset by its exact path, for example assets/lesson.pdf. Use flat filenames with letters, numbers, underscores or hyphens and a single extension. The course must reference every asset.

Build the archive from the repository root.

~~~sh
go run backend/tools/pack-course.go backend/contracts/course/example example.lifeos-course
~~~

The tool writes a ZIP with a [versioned manifest](../backend/contracts/course/manifest.schema.json) and SHA-256 checksums. A [ready-to-import example](../backend/contracts/course/example.lifeos-course) is included. Maximums are 192 MiB per course archive, 256 MiB expanded, 4096 attachments (128 MiB each), a 512 KiB manifest, 12000 cards and 12 MiB of course JSON. Individual non-package media can be up to 2 GiB subject to available space. The server validates entries, references and question keys again at approval. A preview remains private to the uploader. An unchanged hash is a duplicate. Use a higher revision with the same package ID for an update and keep lesson, question and card IDs stable. History and notes stay attached to the course. Deletion removes all revisions.

## Studying

- A prerequisite must appear earlier in the lesson list. Finish it before marking the dependent lesson complete. Save selected text, page or playback time with a note.
- In an open course, select **Offline study** on Android or use the download panel on the web. Choose **Save course media** to include lesson files and card images and audio. The size is the total of expanded attachments, even for a compressed course package. Up to 128 MiB can be saved per open course. For larger courses, choose individual attachments with **Keep offline**. Large originals still need a connection.
- **Stop** preserves finished downloads and cancels the current file. Choose **Save remaining files** to continue. A file becomes available only after the current version, file identity, size, media type and SHA-256 checksum match. **Remove downloads** clears the selection and returns to streaming without deleting the course.
- Saved files last up to 30 minutes from the first media authorization, only while the course is open and unlocked. The browser revokes temporary file URLs. Android uses encrypted temporary files, retains keys in the current session, and clears abandoned files on the next activity startup. Android can also hold viewed PDFs and images in a bounded in-memory cache while open. Closing, locking or reloading requires online access again. Flashcards support offline grades and ungraded practice. Notes, editing, undo, resuming a suspended card and exams need connectivity.
- Sync grades within seven days. In Flashcards, reconnect or choose **Sync now**. Pending grades use encrypted browser storage or Android secure storage, scoped to a member and course. Only the grade, card ID, course and scheduling metadata are queued. Course contents and answer keys are excluded. A changed course, conflicting review or expired event pauses submission. Inspect the unsynced list before deciding whether to discard it and reload the current deck. Discarding cannot reverse grades already accepted. Clearing site data or app storage can erase unsynced work.
- Write inline math between dollar signs. For cloze deletion, wrap the words to hide in double braces. Reverse cards have separate schedules. Text deck export omits lesson links and media. Export review events separately.
- The local server uses interval-1, a deterministic integer scheduler. The initial multiplier is 2.5. Again resets the interval, Hard advances it more slowly and Good or Easy increases the interval according to the current multiplier. The eighth lapse suspends a card until explicit resumption. Undo appends an event and replays the history. An account's local calendar day and a course-specific limit govern daily grades. Refresh on a version conflict.
- Practice uses zero minutes. Timed exams use a server deadline. Wait for the current answer to save before disconnecting. Submission reveals keys and explanations. Multiple choice deducts incorrect selections. Matching gives proportional credit. Numeric tolerance is absolute. Free responses are marked by the learner after submission.

## Tracking exam progress

After submitting an attempt, open **Progress by topic** in Results. The report shows the latest 20 submissions for this course revision, including practice and timed exams. The overall score gives each graded response equal weight. Partial marks count. Answering the same question twice counts toward the average twice and toward distinct questions once. Mark free responses before starting a new attempt. An unmarked response stays out of the average.

**Attempt history** shows each score and how many responses still lacked a grade at the end of the attempt. **Practice recent misses** starts an untimed set of up to 100 questions whose latest marked response in this window received less than full credit. A full-credit answer removes that question from the set. The original Retry button only uses the latest submission. The report and practice set require a connection. They are private to the learner and use the current course revision.
