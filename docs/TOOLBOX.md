# Toolbox · 2.6.0

> Historical implementation notes. For current native clients, supported services and upgrades use the [LifeOS handbook](index.html) and [upgrade guide](upgrade.md). The web portal handles sign-in and downloads only.

Toolbox keeps each member's originals, presets and results separate from the other apps. Open Files on Android or Windows and choose originals in the order you need. A recipe supports up to eight typed steps. Process each input, optionally combine the ordered results once and continue processing that result. Preview checks file types and target names. Run on server sends the confirmed job to the private processing service.

Windows **Organize copies** previews proposed paths, skips occupied names and leaves originals in place. Choose type, modification date, file size, stored pixel dimensions or shape. Image grouping reads at most 128 KiB of PNG, JPEG, BMP or extended WebP headers per file. It ignores camera rotation and groups unsupported or incomplete image headers separately. Android uses the system destination picker for individual exports.

**Prepare scanned documents** accepts image pages in the order shown. Enter an expected page count to catch omissions at either end. Numeric suffixes help detect gaps, repetitions and ordering issues. Check unnumbered and multi-document batches by hand. Before merging, a damaged page can be replaced with a different uploaded image. Earlier pages keep their checkpoints. Once the merge starts, changing the page sequence requires a new job. An editable failed step can be retried with revised options and the same output format. Review the result size before saving. A warning identifies outputs that exceed the chosen target.

Use **Input order** in the recipe to move files, sort numbered scans by name or reverse the selection. A new order clears the old dry run. It leaves the originals and saved presets untouched.

If a transfer stops, select the same file to resume. The Windows and Android clients check the saved chunks against the selected file before sending more bytes. A mismatch leaves the incomplete upload in place. Select the original or delete the incomplete upload before starting over.

## Handling files

- Up to 300 files per job and 96 MiB per original, combined input or output. Clips for joining need matching formats and compatible streams. Up to 12 clips. OCR and redaction accept up to 80 pages. Text tools accept up to 6 MiB. Input extensions are for preflight only. Actual parsers can still reject malformed or unsupported files.
- Storage defaults to 2048 MiB per member and 8192 MiB for the app. Configure the app limit through `LIFEOS_TOOLBOX_LIMIT_MB`. Working copies also count. Delete unused items to reclaim space. A paused job retains its last completed step. Cancel to end a job. A step already running can finish in isolation, but a paused or cancelled job cannot accept its result.
- Originals and presets stay until deleted. Unfinished uploads expire after 24 hours. Jobs and results expire seven days after creation. The cleanup loop runs every ten minutes. Jobs are encrypted at rest and can finish after the app closes. A failed step can be retried from its original without reprocessing successful files.
- The result ZIP includes verified files and a JSON manifest. Single downloads verify the recorded checksum. Downloads leave the app's protected store. Native clients limit ZIP downloads to 64 MiB of outputs. Save larger results individually. The legacy web protection format uses a 16-byte random salt, PBKDF2-HMAC-SHA256 with 600,000 iterations and AES-256-GCM, a random 12-byte IV and the LOSV1 signature as associated data. There is no password recovery. Filenames remain visible.
- Redaction rectangles are page number, left, top, width and height. Coordinates are percentages from the rendered top left. Enter one rectangle per line. The export reconstructs each page using only pixels, with selected regions painted black. It checks the exported image regions, document metadata, annotations and extracted text before publishing. Always inspect every exported page for missed information before sharing. The original is unchanged. Other PDF tools do not redact.

## Processing service

Build `backend/workers/toolbox/Dockerfile` in that directory as `lifeos-toolbox:1`. Use the isolated network and existing private runtime environment on the household Docker host. The host-specific provisioning script expects the existing internal control network and a working Transmission configuration. It installs a private worker and adds `LIFEOS_TOOLBOX_WORKER` and `LIFEOS_TOOLBOX_KEY` to the server's runtime environment for the next release. Never expose the service through the public proxy.

The service authenticates a binary packet describing one typed step with generated filenames. No client path or command line is executed. The parser subprocess receives a fresh scratch directory on tmpfs, no service key, no network sockets and resource limits. The container has no host filesystem mounts, runs with a read-only root and no Linux capabilities, and processes one request at a time. Use a disposable, network-disabled instance and run `check.py` inside it for synthetic smoke checks. The checks do not access household content.

## Local files

On Android, open Files and expand **Local files**. On Windows, use the workshop for local checksums. Pick a document or ZIP, then calculate its SHA-256 checksum, protect a copy or open a protected .los file. Choose a local storage location if you want the files to stay entirely on your device. A cloud-backed file provider may transfer them. Opening produces a readable copy. A protected copy exposes its filename. Keep your passphrase separately. It cannot be recovered.

The phone accepts files up to 10 MiB, including the 49 bytes added when protecting a copy. Existing archives from the retired web client use the same passphrase and file format. From the repository root, run `node app/tool/verify-local-archive.mjs` with the project JDK on PATH. The compatibility check uses synthetic data to exercise the Web Crypto fixture and the Android `LocalArchive.java` implementation.

## Visual PDF redaction

Preview a verified PDF original or result of up to 12 MiB and turn through its pages. To draw, select a single PDF original and put **Redact & verify flattened copy** first. Choose **Draw rectangles**, cover the sensitive areas on each page, then choose **Use rectangles**. Undo and Clear page affect only the displayed page. Closing the preview discards unapplied edits. The rectangles update the recipe. They do not change the original. Run a dry run, then the server job. Preview every page of the resulting PDF and check your coverage before sharing.

The sheet setting retains the original full-sheet coordinates. The visible setting uses the PDF crop box, measured from the top left as displayed, omitting hidden margins. Clear existing full-sheet coordinates before drawing. A saved recipe uses the same coordinates for every selected input. Only reuse one on documents with the same layout. The visible setting requires a processor supporting the redactview operation. Deploy the updated worker before the server. A legacy worker rejects the new operation.

## LifeOS 2.2.0 worker rollout

Use the **same source revision as the API**, including `backend/workers/toolbox/process.py`. No extra dependencies or host permissions are required. Existing installations must keep their current secrets, isolated network and previous worker tag. The initial provisioner assumes image tag 1 and rewrites environment files. Skip it during upgrades.

1. Build from `backend/workers/toolbox` with an immutable release tag such as `lifeos-toolbox:2.2.0`.
2. Run the worker under its normal sandbox constraints, with a disposable 64-hex-character key and Docker networking disabled. Feed `backend/workers/toolbox/check.py` to Python inside that container. The script uses loopback. Do not point this suite at the production worker.
3. After the suite passes, retain a deployment override selecting the exact verified image. Pass it **after** the production base compose file on every recreate in the existing `lifeos-tools` project. Preserve all other overrides. Leave the port private. Check the resulting image ID and verify that an unauthenticated POST to the internal /step endpoint returns 403 before enabling the new API.
4. Revert the API and worker override to their previous versions together for rollback. Keep pending originals. Jobs using newer tools can be retried once a compatible worker returns.

AAX conversion supports clear AAC audio only. No credentials or activation material are collected. Standalone AAX conversion accepts up to 160 MiB each for input and output and allows up to 170 seconds of transcoding. Larger or very long titles may still exceed the isolated worker limits. Automatic Academy import has retired. Save the converted output before the seven-day job retention period ends.

### Isolated parallel parsing in 2.6

Provisioning selects two private parsers when Linux reports at least 3328 MiB available, leaving 1024 MiB beyond both parser budgets. Set LIFEOS_TOOLBOX_REPLICAS=1 to force serial processing. Direct Compose users must size their own host before enabling two. The combined ceilings are 2304 MiB of memory, 3 CPUs, and 96 PIDs. Each worker has a separate 480 MiB tmpfs charged to its memory limit. Keep the same version override on both replicas and keep the service private. No static container name or published port is required.

With the standard internal toolbox-worker alias the API discovers up to two distinct private IPv4 endpoints per batch. Different files can parse in parallel while output commits are serialized against the job revision. Steps on a given file and ordered combine pipelines remain sequential. A single DNS result, lookup failure or custom endpoint uses one parser. Return to one replica by using the default setting during the next scheduled recreation.
