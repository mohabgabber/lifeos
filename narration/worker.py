"""Private CPU renderer. Only Go persists clips, sealed for the member."""

import itertools
import json
import multiprocessing
import os
import queue
import subprocess
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

DEFAULT = "ljspeech"
HIGH = ("af_heart", "bm_george")
PIPER_FILE = "en_US-ljspeech-medium.onnx"
ENABLE_HIGH = os.getenv("LIFEOS_ENABLE_KOKORO", "1") == "1"


def encoder(fast):
    """Load once per worker process. Keep model sessions and eSpeak libraries isolated."""
    import numpy as np
    import onnxruntime as ort

    options = ort.SessionOptions()
    options.intra_op_num_threads = 2 if fast else 1
    options.inter_op_num_threads = 1
    options.enable_cpu_mem_arena = False
    options.add_session_config_entry("session.intra_op.allow_spinning", "0")
    session = ort.InferenceSession(
        PIPER_FILE if fast else "kokoro-v1.0.onnx",
        sess_options=options,
        providers=["CPUExecutionProvider"],
    )
    if fast:
        from piper import PiperVoice
        from piper.config import PiperConfig

        with open(PIPER_FILE + ".json", encoding="utf-8") as config:
            model = PiperVoice(session, PiperConfig.from_dict(json.load(config)))
    else:
        from kokoro_onnx import Kokoro

        model = Kokoro.from_session(session, "voices-v1.0.bin")

    def render(text, voice):
        if fast:
            rate = model.config.sample_rate
            pause = np.zeros(int(rate * 0.13), dtype=np.float32)
            # Bound the expansion of numbers and unusual characters before ONNX.
            parts = model.phonemize(text)
            if sum(map(len, parts)) > 1200:
                raise ValueError("Shorter passage required")
            pcm = []
            for phonemes in parts:
                ids = model.phonemes_to_ids(phonemes)
                if len(ids) <= 3:
                    continue
                samples = model.phoneme_ids_to_audio(ids)
                peak = np.max(np.abs(samples))
                if peak > 0.0001 and np.isfinite(peak):
                    pcm.extend([samples * (0.94 / peak), pause])
            if not pcm:
                raise ValueError("No speech")
            # A following clip already has a playback boundary. Preserve
            # pauses between sentences, without trailing silence per clip.
            audio = np.concatenate(pcm[:-1])
        else:
            samples, rate = model.create(
                text, voice=voice, speed=0.99 if voice == "af_heart" else 1.0,
                lang="en-us" if voice == "af_heart" else "en-gb",
            )
            audio = samples
            if not np.isfinite(audio).all() or not np.any(np.abs(audio) > 0.0001):
                raise ValueError("No speech")
        if not 0 < len(audio) <= 90 * rate:
            raise ValueError("Shorter passage required")
        return subprocess.run(
            ["ffmpeg", "-nostdin", "-loglevel", "error", "-f", "f32le", "-ar", str(rate),
             "-ac", "1", "-i", "pipe:0", "-b:a", "80k", "-f", "mp3", "pipe:1"],
            input=audio.astype("<f4", copy=False).tobytes(),
            capture_output=True, check=True, timeout=6,
        ).stdout

    return render


def render_loop(conn, fast):
    if not fast and hasattr(os, "nice"):
        os.nice(10)
    render = encoder(fast)
    while True:
        try:
            text, voice = conn.recv()
        except EOFError:
            return
        try:
            clip = render(text, voice)
        except Exception:
            clip = b""
        conn.send_bytes(clip)
        text = clip = None


class Lane:
    """Interactive work can overtake queued background work for either engine."""

    def __init__(self, fast):
        self.fast = fast
        self.pending = queue.PriorityQueue(maxsize=12)
        self.process = self.conn = None

    def close(self):
        if self.process is not None:
            self.conn.close()
            if self.process.is_alive():
                self.process.kill()
            self.process.join(timeout=2)
            self.process = self.conn = None

    def render(self, text, voice, timeout):
        if self.process is None or not self.process.is_alive():
            self.close()
            ctx = multiprocessing.get_context("spawn")
            self.conn, child = ctx.Pipe()
            self.process = ctx.Process(target=render_loop, args=(child, self.fast), daemon=True)
            self.process.start()
            child.close()
        try:
            self.conn.send((text, voice))
            if self.conn.poll(timeout):
                return self.conn.recv_bytes(1024 * 1024)
        except (EOFError, OSError):
            pass
        # A stalled native inference cannot permanently block the next request.
        self.close()
        return b""

    def work(self):
        while True:
            try:
                _, _, key, job = self.pending.get(timeout=10 if self.fast else 180)
            except queue.Empty:
                if not self.fast:
                    self.close()
                with mutex:
                    expire()
                continue
            try:
                with mutex:
                    if jobs.get(key) is not job or job.get("started"):
                        continue
                    job["started"] = True
                    text = job.pop("text")
                try:
                    job["clip"] = self.render(text, key[1], 12 if self.fast else 35)
                except Exception:
                    job["clip"] = b""
                finally:
                    text = None
                    with mutex:
                        job["until"] = time.monotonic() + (45 if job["clip"] else 3)
                        job["done"].set()
            finally:
                self.pending.task_done()
                job = None


jobs = {}
mutex = threading.Lock()
sequence = itertools.count()
piper = Lane(True)
kokoro = Lane(False)


def expire():
    now = time.monotonic()
    for key in list(jobs):
        if jobs[key].get("until", float("inf")) < now:
            del jobs[key]


def schedule(key, text, priority):
    lane = piper if key[1] == DEFAULT else kokoro
    with mutex:
        expire()
        job = jobs.get(key)
        if not job:
            if lane.pending.qsize() >= (2 if priority else 8) or len(jobs) >= 64:
                return None
            job = {"priority": 2, "done": threading.Event(), "text": text}
        if priority < job["priority"] and not job.get("started"):
            try:
                lane.pending.put_nowait((priority, next(sequence), key, job))
            except queue.Full:
                return None
            jobs[key] = job
            job["priority"] = priority
        return job


class Api(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def respond(self, status, body=b""):
        try:
            self.send_response(status)
            self.send_header("Content-Length", str(len(body)))
            self.send_header("Cache-Control", "no-store")
            if body:
                self.send_header("Content-Type", "audio/mpeg")
            self.end_headers()
            self.wfile.write(body)
        except (TimeoutError, ConnectionError):
            pass

    def do_GET(self):
        self.respond(200 if self.path == "/health" else 404)

    def do_POST(self):
        try:
            self.connection.settimeout(5)
            size = int(self.headers["Content-Length"])
            if self.path != "/render" or not 0 < size <= 4096:
                raise ValueError
            data = json.loads(self.rfile.read(size))
            key, text, voice = data["key"], data["text"], data.get("voice", DEFAULT)
            priority = int(bool(data.get("background")))
            if (not isinstance(text, str) or not text.strip() or len(text) > 320
                    or not isinstance(key, str) or len(key) != 44
                    or voice not in (DEFAULT, *HIGH)):
                raise ValueError
        except (ValueError, TypeError, KeyError, TimeoutError, ConnectionError):
            return self.respond(400)
        if voice != DEFAULT and not ENABLE_HIGH:
            return self.respond(503)
        job = schedule((key, voice), text, priority)
        if job is None:
            return self.respond(429)
        if not job["done"].wait(3 if voice == DEFAULT else 17):
            return self.respond(202)
        self.respond(200 if job["clip"] else 503, job["clip"])


def main():
    # Warm the default engine before accepting traffic. Premium voices load
    # in a separate low-priority process only when explicitly selected.
    if not piper.render("Welcome.", DEFAULT, 30):
        raise RuntimeError("Narration self-test failed")
    threading.Thread(target=piper.work, daemon=True).start()
    if ENABLE_HIGH:
        threading.Thread(target=kokoro.work, daemon=True).start()
    ThreadingHTTPServer(("0.0.0.0", 8091), Api).serve_forever()


if __name__ == "__main__":
    main()
