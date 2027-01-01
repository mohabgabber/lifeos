"""Private, single-flight YouTube media worker. No accounts or library credentials."""
import base64
import hmac
import json
import math
import os
from pathlib import Path
import re
import select
import shutil
import signal
import subprocess
import tempfile
from threading import BoundedSemaphore
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

ROOT = Path("/scratch")
VIDEO = re.compile(r"[A-Za-z0-9_-]{11}")
PLAYLIST = re.compile(r"[A-Za-z0-9_-]{10,100}")
GIB = 1 << 30
one = BoundedSemaphore(1)
cooldown = 0
blocked = ""
YT = ["yt-dlp", "--ignore-config", "--no-cache-dir", "--no-progress", "--quiet",
      "--no-warnings", "--no-color", "--socket-timeout", "20", "--retries", "2",
      "--fragment-retries", "3", "--abort-on-unavailable-fragments", "--js-runtimes", "node",
      "--no-remote-components", "--extractor-retries", "2", "--sleep-requests", "1",
      "--sleep-interval", "5", "--max-sleep-interval", "10"]

class Failed(Exception):
    pass

def failure(tool, hint):
    # Never return stderr, URLs, extractor metadata or upstream identifiers.
    msg = hint.lower()
    if b"no space" in msg or b"max-filesize" in msg:
        return "size"
    if tool != "yt-dlp":
        return "conversion"
    if any(s in msg for s in (b"http error 429", b"too many requests", b"rate-limit", b"rate limit")):
        return "rate-limit"
    if b"not a bot" in msg or b"not a robot" in msg or b"confirm you are human" in msg:
        return "verification"
    if any(s in msg for s in (b"private video", b"private playlist", b"members-only",
                              b"confirm your age", b"age-restricted", b"drm protected", b"sign in")):
        return "restricted"
    if b"http error 403" in msg or b"http error 401" in msg:
        return "denied"
    if b"timed out" in msg:
        return "timeout"
    return "unavailable"

def clean(value, length=120):
    return " ".join(str(value or "").replace("\x00", "").split())[:length]

def run(args, folder, sock, timeout, budget, max_output=2 << 20):
    cutoff = time.monotonic() + timeout
    poll = select.poll()
    poll.register(sock, select.POLLHUP | select.POLLERR | select.POLLRDHUP)
    with tempfile.TemporaryFile(dir=folder) as out, tempfile.TemporaryFile(dir=folder) as err:
        child = subprocess.Popen(args, cwd=folder, stdin=subprocess.DEVNULL, stdout=out,
                                 stderr=err, start_new_session=True)
        try:
            while True:
                if poll.poll(0):
                    raise Failed("cancelled")
                if time.monotonic() > cutoff:
                    raise Failed("timeout")
                if (os.fstat(out.fileno()).st_size > max_output or
                    os.fstat(err.fileno()).st_size > (1 << 20) or
                    sum(p.stat().st_size for p in folder.iterdir() if p.is_file()) > budget or
                    shutil.disk_usage(folder).free < 22 * GIB):
                    raise Failed("size")
                try:
                    child.wait(timeout=.5)
                    break
                except subprocess.TimeoutExpired:
                    continue
        finally:
            if child.poll() is None:
                os.killpg(child.pid, signal.SIGKILL)
                child.wait()
        if child.returncode:
            err.seek(0)
            raise Failed(failure(args[0], err.read(65536)))
        out.seek(0)
        result = out.read(max_output + 1)
        if len(result) > max_output:
            raise Failed("size")
        return result

def playlist(folder, sock, ident):
    if not PLAYLIST.fullmatch(ident):
        raise Failed("invalid")
    raw = run(YT + ["--flat-playlist", "--playlist-end", "5001", "--dump-single-json",
                    "--", "https://www.youtube.com/playlist?list=" + ident],
              folder, sock, 360, GIB, 48 << 20)
    data = json.loads(raw)
    entries = data.get("entries") or []
    if len(entries) > 5000:
        raise Failed("playlist-size")
    ids = [v["id"] for v in entries if v and VIDEO.fullmatch(str(v.get("id", "")))]
    if not ids:
        raise Failed("unavailable")
    return {"title": clean(data.get("title"), 70) or "YouTube playlist", "ids": ids,
            "skipped": len(entries) - len(ids)}

def media(folder, sock, ident, mode, limit):
    if not VIDEO.fullmatch(ident) or mode not in ("mp3", "mp4") or not (0 < limit <= 16 * GIB):
        raise Failed("invalid")
    audio = mode == "mp3"
    fmt = ("ba/b" if audio else
           "bv[vcodec^=avc1][ext=mp4]+ba[ext=m4a]/b[vcodec^=avc1][ext=mp4]/bv+ba/b")
    args = YT + ["--no-playlist", "--no-simulate", "--write-info-json",
                 "--match-filter", "!is_live & !is_upcoming & !has_drm", "--max-filesize", str(limit),
                 "-N", "4", "-f", fmt, "-o", "source.%(ext)s", "--",
                 "https://www.youtube.com/watch?v=" + ident]
    budget = 3 * limit + (64 << 20)
    run(args, folder, sock, 3600, budget)
    info = folder / "source.info.json"
    if not info.exists() or info.stat().st_size > (16 << 20):
        raise Failed("unavailable")
    data = json.loads(info.read_bytes())
    if data.get("id") != ident or data.get("is_live") or data.get("has_drm"):
        raise Failed("restricted")
    inputs = [p for p in folder.iterdir() if re.fullmatch(r"source\.(mp4|webm|mkv|m4a|opus|ogg|aac|mp3)", p.name)]
    if len(inputs) != 1:
        raise Failed("unavailable")
    return convert(folder, sock, inputs[0], data, mode, limit)

def convert(folder, sock, source, data, mode, limit):
    budget = 3 * limit + (64 << 20)
    audio = mode == "mp3"
    dest = folder / ("output." + mode)
    cmd = ["ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error", "-threads", "2",
           "-protocol_whitelist", "file,pipe", "-i", str(source), "-map_metadata", "-1",
           "-map_chapters", "-1", "-map", "0:a:0" if audio else "0:a:0?", "-sn", "-dn"]
    if audio:
        cmd += ["-vn", "-c:a", "libmp3lame", "-q:a", "0", "-id3v2_version", "3"]
    else:
        cmd += ["-map", "0:v:0", "-movflags", "+faststart"]
        if str(data.get("vcodec")).startswith(("avc1", "h264")):
            cmd += ["-c:v", "copy"]
        else:
            cmd += ["-c:v", "libx264", "-threads", "2", "-preset", "veryfast", "-crf", "21",
                    "-pix_fmt", "yuv420p"]
        if str(data.get("acodec")).startswith(("mp4a", "aac")):
            cmd += ["-c:a", "copy"]
        else:
            cmd += ["-c:a", "aac", "-b:a", "192k"]
    run(cmd + [str(dest)], folder, sock, 5400, budget)
    if dest.stat().st_size > limit:
        raise Failed("size")
    if dest.stat().st_size == 0:
        raise Failed("conversion")
    duration = data.get("duration") or 0
    return dest, {"title": clean((data.get("track") if audio else "") or data.get("title")) or "YouTube",
                  "artist": clean(data.get("artist") or data.get("channel") or data.get("uploader")),
                  "duration": duration if isinstance(duration, (int, float)) and math.isfinite(duration) and 0 < duration < 864000 else 0}

class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def respond(self, status, size, mime="application/json", meta=None):
        self.send_response(status)
        self.send_header("Content-Type", mime)
        self.send_header("Content-Length", str(size))
        self.send_header("Cache-Control", "no-store")
        if meta:
            self.send_header("X-Metadata", base64.b64encode(json.dumps(meta).encode()).decode())
        self.end_headers()

    def do_POST(self):
        global cooldown, blocked
        self.connection.settimeout(120)
        if self.path != "/fetch" or not hmac.compare_digest(self.headers.get("Authorization", ""), "Bearer " + KEY):
            self.respond(403, 0)
            return
        if not one.acquire(blocking=False):
            self.respond(503, 0)
            return
        try:
            n = int(self.headers.get("Content-Length", "0"))
            if not 1 <= n <= 512:
                raise Failed("invalid")
            req = json.loads(self.rfile.read(n))
            if time.monotonic() < cooldown:
                raise Failed(blocked)
            with tempfile.TemporaryDirectory(dir=ROOT, prefix="fetch-") as temp:
                folder = Path(temp)
                if req["mode"] == "playlist":
                    raw = json.dumps(playlist(folder, self.connection, req["id"])).encode()
                    self.respond(200, len(raw))
                    self.wfile.write(raw)
                else:
                    output, meta = media(folder, self.connection, req["id"], req["mode"], req["limit"])
                    self.respond(200, output.stat().st_size,
                                 "audio/mpeg" if req["mode"] == "mp3" else "video/mp4", meta)
                    with output.open("rb") as stream:
                        shutil.copyfileobj(stream, self.wfile, 256 << 10)
        except Failed as e:
            if str(e) in ("verification", "rate-limit") and time.monotonic() >= cooldown:
                # Single-flight gate also protects these fields across both libraries.
                blocked = str(e)
                cooldown = time.monotonic() + 900
            if str(e) in ("verification", "rate-limit", "denied") and self.headers.get("X-LifeOS-Import-Errors") != "2":
                # Older app servers skip to the next song on every "restricted".
                self.respond(503, 0)
                return
            raw = json.dumps({"error": str(e)}).encode()
            self.respond(422, len(raw))
            self.wfile.write(raw)
        except (BrokenPipeError, ConnectionError, TimeoutError):
            pass
        except Exception:
            self.respond(502, 0)
        finally:
            one.release()

if __name__ == "__main__":
    os.umask(0o077)
    KEY = Path("/run/private/key").read_text().strip()
    if not re.fullmatch("[0-9a-f]{64}", KEY):
        raise SystemExit("Missing worker key")
    for old in ROOT.glob("fetch-*"):
        if old.is_dir() and not old.is_symlink():
            shutil.rmtree(old)
    ThreadingHTTPServer(("0.0.0.0", 8091), Handler).serve_forever()
