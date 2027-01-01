"""Private, stateless Journal transcription. Never log a recording or transcript."""

import io
import json
import os
import shutil
import struct
import subprocess
import threading
import time
import wave
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

MODEL = "/model.bin"
SAMPLE_RATE = 16000
MAX_FRAMES = SAMPLE_RATE * 600
MAX_BYTES = MAX_FRAMES * 2 + 65536
REQUEST_TIMEOUT = 165
slot = threading.BoundedSemaphore(1)


class InvalidAudio(Exception):
    pass


def canonical_audio(raw):
    # Parse only WAV, and pass a fresh header without any uploaded metadata
    # or ancillary chunks to the native decoder.
    try:
        with wave.open(io.BytesIO(raw), "rb") as source:
            frames = source.getnframes()
            if not (
                source.getnchannels() == 1
                and source.getsampwidth() == 2
                and source.getframerate() == SAMPLE_RATE
                and source.getcomptype() == "NONE"
                and 0 < frames <= MAX_FRAMES
            ):
                raise InvalidAudio
            pcm = source.readframes(frames)
    except (wave.Error, EOFError, struct.error, ValueError, RuntimeError) as exc:
        raise InvalidAudio from exc
    if len(pcm) != frames * 2 or pcm.count(0) == len(pcm):
        raise InvalidAudio
    buf = io.BytesIO()
    with wave.open(buf, "wb") as clean:
        clean.setnchannels(1)
        clean.setsampwidth(2)
        clean.setframerate(SAMPLE_RATE)
        clean.writeframes(pcm)
    return buf.getvalue()


def transcribe(raw, timeout):
    audio = canonical_audio(raw)
    run = subprocess.run(
        ["whisper-cli", "-m", MODEL, "-ng", "-t", "2", "-l", "auto",
         "-bs", "1", "-bo", "1", "-np", "-nt", "-otxt", "-of", "-", "-f", "-"],
        input=audio, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
        timeout=timeout, check=True,
    )
    text = " ".join(run.stdout.decode("utf-8").split())
    if not text or len(text) > 65536:
        raise InvalidAudio
    return text


class Server(ThreadingHTTPServer):
    request_queue_size = 4

    def handle_error(self, request, client_address):
        # Never emit tracebacks containing uploaded data or parser diagnostics.
        pass


class Handler(BaseHTTPRequestHandler):
    timeout = 10

    def log_message(self, *_):
        pass

    def respond(self, code, **data):
        body = json.dumps(data, ensure_ascii=False).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        if self.path != "/health":
            return self.respond(404, error="Not found")
        ready = bool(shutil.which("whisper-cli")) and os.access(MODEL, os.R_OK)
        self.respond(200 if ready else 503, ready=ready)

    def do_POST(self):
        if self.path != "/transcribe":
            return self.respond(404, error="Not found")
        if self.headers.get_content_type() not in ("audio/wav", "audio/x-wav"):
            return self.respond(400, error="Expected a WAV recording")
        length = self.headers.get("Content-Length", "")
        if (not length.isdigit() or len(length) > 9
                or len(self.headers.get_all("Content-Length", [])) != 1
                or self.headers.get("Transfer-Encoding")):
            return self.respond(400, error="Invalid length")
        size = int(length)
        if size > MAX_BYTES:
            return self.respond(413, error="Recording too large")
        if not slot.acquire(blocking=False):
            return self.respond(429, error="Busy")
        try:
            deadline = time.monotonic() + REQUEST_TIMEOUT
            data = bytearray()
            while len(data) < size:
                if time.monotonic() >= deadline:
                    raise TimeoutError
                chunk = self.rfile.read1(min(65536, size - len(data)))
                if not chunk:
                    raise InvalidAudio
                data.extend(chunk)
            text = transcribe(data, max(.01, deadline - time.monotonic()))
        except InvalidAudio:
            self.respond(400, error="No usable speech in recording")
        except (TimeoutError, subprocess.TimeoutExpired):
            self.respond(504, error="Transcription timed out")
        except (OSError, subprocess.CalledProcessError, UnicodeError):
            self.respond(503, error="Transcription unavailable")
        else:
            self.respond(200, text=text)
        finally:
            slot.release()


if __name__ == "__main__":
    Server(("0.0.0.0", 8080), Handler).serve_forever()
