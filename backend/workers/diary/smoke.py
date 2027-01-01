"""Exercise a running isolated worker with a synthetic WAV fixture."""

import json
import sys
import time
import urllib.error
import urllib.request

origin = "http://127.0.0.1:8080"
deadline = time.monotonic() + 30
while True:
    try:
        with urllib.request.urlopen(origin + "/health", timeout=3) as health:
            if json.load(health)["ready"]:
                break
    except urllib.error.URLError:
        pass
    if time.monotonic() >= deadline:
        raise SystemExit("Worker did not become ready")
    time.sleep(.5)

request = urllib.request.Request(
    origin + "/transcribe",
    sys.stdin.buffer.read(),
    headers={"Content-Type": "audio/wav"},
)
start = time.monotonic()
with urllib.request.urlopen(request, timeout=180) as result:
    text = json.load(result)["text"]
    if not text.strip() or not all(w.casefold() in text.casefold() for w in sys.argv[1:]):
        raise SystemExit("Fixture transcription failed")
    print(f"Transcript matched in {time.monotonic() - start:.2f} seconds")
