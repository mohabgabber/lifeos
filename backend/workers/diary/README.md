# Journal transcription

The Go API accepts the authenticated member's recording. This optional worker
transcribes that recording on the server CPU. No audio or text leaves the stack.
The worker holds one request at a time in RAM and uses stdin and stdout to
communicate with a short-lived [whisper.cpp](https://github.com/ggml-org/whisper.cpp/tree/v1.9.6)
child process. It has no persistent storage, access log, API keys, published port
or route to the internet. The Go API owns access control, storage and deletion.

## Build and verify

Run from the repository root. Build on a machine with spare disk and transfer
only the checked runtime image to a constrained server. The build downloads
the [multilingual weights](https://huggingface.co/ggerganov/whisper.cpp/tree/5359861c739e955e79d9a303bcbc70fb988958b1)
and verified source once. Offline inference uses two CPU threads.
The default multilingual Base model is 142 MiB. For an optional higher-cost
alternative use `DIARY_MODEL=small` consistently in the build and Compose.
Small's weights are 466 MiB. The default amd64 build targets AVX2 and FMA.
For older x86-64 CPUs with AVX and F16C, add `--build-arg AVX2=OFF` to the
build command. Run the audio check on a compatible machine.

```sh
set -eu
python3 -B backend/workers/diary/test_worker.py
export DIARY_MODEL=${DIARY_MODEL:-base}
image="lifeos-diary-stt:$DIARY_MODEL-1"
docker build --build-arg MODEL="$DIARY_MODEL" -t "$image" backend/workers/diary
docker run --name diary-qa -d --network none --init --read-only --cap-drop ALL \
  --security-opt no-new-privileges --cpus 2 --memory 1400m --memory-swap 1400m \
  --pids-limit 24 --ulimit core=0 "$image"
trap 'docker rm -f diary-qa >/dev/null' EXIT
# Use a synthetic mono PCM16 WAV at 16 kHz, e.g. a spoken "hello".
docker exec -i diary-qa python -B -c "$(cat backend/workers/diary/smoke.py)" hello < hello.wav
```

## Connect

For managed installations, use [the operator guide](../../../deployment/README.md#full-and-individual-workers).
A Full installation includes transcription. To add only this worker to an
existing Core installation, run `python3 deployment/lifeos.py update --enable transcription`.
Use a synthetic test recording to check the result.

For local development with an existing Compose environment and the checked
worker image, validate the overlay before starting the services.

```sh
docker compose -f compose.yaml -f deployment/compose/journal.yaml config --no-env-resolution --quiet
docker compose -f compose.yaml -f deployment/compose/journal.yaml up -d
```

The overlay sets `DIARY_STT_URL=http://diary-stt:8080/transcribe` only on the
API and adds a dedicated internal network shared only by the API and this
worker. Keep that network private. The worker trusts calls from the API.

## Request contract

- POST raw `audio/wav` with Content-Length, 16 kHz mono 16-bit PCM up to
  ten minutes. A successful response contains `{"text":"…"}` in the spoken
  language. Language selection is automatic. The transcript can be inaccurate,
  especially with very short speech or language switches.
- HTTP 400 or 413 means invalid media, silence, no usable text or excessive
  length. HTTP 429, 503 and 504 indicate busy, unavailable and timeout.
  The worker limits a request to approximately 165 seconds.
- GET `/health` checks the binary and model are readable. Use the audio smoke
  check for release validation. Reading a readiness flag alone does not verify
  speech recognition.
