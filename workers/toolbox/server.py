"""Serial transport. Each step uses a fresh process without sockets, keys or client paths."""
import ctypes
import hmac
import http.server
import os
from pathlib import Path
import shutil
import signal
import select
import time
import re
import subprocess
import sys
import tempfile

if ctypes.CDLL(None).prctl(4, 0, 0, 0, 0) != 0:
    raise SystemExit("Could not protect supervisor")
key = os.environ.pop("LIFEOS_TOOLBOX_KEY").encode()
assert len(key) == 64
limit = 160 << 20


class Server(http.server.HTTPServer):
    def get_request(self):
        conn, addr = super().get_request()
        conn.settimeout(30)
        return conn, addr


class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_POST(self):
        if self.path != "/step" or not hmac.compare_digest(
            self.headers.get("Authorization", "").encode(), b"Bearer " + key
        ):
            return self.send_error(403)
        length = self.headers.get("Content-Length", "")
        if not length.isascii() or not length.isdecimal() or len(length) > 10 or not 1 <= int(length) <= limit + 65536:
            return self.send_error(413)
        with tempfile.TemporaryDirectory(dir="/tmp") as folder:
            work = Path(folder)
            with (work / "packet").open("wb") as out:
                left = int(length)
                while left:
                    raw = self.rfile.read(min(left, 1 << 20))
                    if not raw:
                        return
                    out.write(raw)
                    left -= len(raw)
            proc = subprocess.Popen(
                [sys.executable, "-I", "-B", "/opt/process.py"],
                cwd=work, start_new_session=True, stdin=subprocess.DEVNULL,
                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                env=dict(HOME=folder, TMPDIR=folder, PATH="/usr/bin:/bin",
                         OMP_THREAD_LIMIT="1", LANG="C.UTF-8"),
            )
            try:
                until = time.monotonic() + 180
                while True:
                    try:
                        status = proc.wait(timeout=0.5)
                        break
                    except subprocess.TimeoutExpired:
                        if time.monotonic() >= until:
                            raise
                        # Go closes the non-pipelined request on cancellation.
                        if select.select([self.connection], [], [], 0)[0]:
                            return
            except subprocess.TimeoutExpired:
                return self.send_error(408)
            finally:
                try:
                    os.killpg(proc.pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass
                proc.wait()
            result = work / "result"
            if status != 0 or result.is_symlink() or not result.is_file() or not 0 < result.stat().st_size <= limit:
                return self.send_error(422)
            with result.open("rb") as stream:
                self.send_response(200)
                self.send_header("Content-Length", str(os.fstat(stream.fileno()).st_size))
                quality = work / "quality"
                if not quality.is_symlink() and quality.is_file() and quality.stat().st_size <= 24:
                    value = quality.read_bytes()
                    if re.fullmatch(rb'[0-3] [0-9]{1,5} [0-9]{1,6}', value):
                        self.send_header("X-LifeOS-Quality", value.decode('ascii'))
                self.end_headers()
                shutil.copyfileobj(stream, self.wfile, 1 << 20)


Server(("0.0.0.0", 8093), Handler).serve_forever()
