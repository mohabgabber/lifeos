import unittest
from unittest.mock import patch
from http.client import HTTPConnection
from tempfile import TemporaryDirectory
from threading import Thread
from pathlib import Path
import worker

class WorkerTests(unittest.TestCase):
    def test_messages(self):
        for hint, reason in [
            (b"Sign in to confirm you're not a bot", "verification"),
            (b"Please sign in to confirm your age", "restricted"),
            (b"Private video.", "restricted"), (b"DRM protected", "restricted"),
            (b"HTTP Error 403: Forbidden", "denied"),
            (b"HTTP Error 429", "rate-limit"), (b"Video unavailable", "unavailable"),
            (b"connection timed out", "timeout")
        ]:
            self.assertEqual(worker.failure("yt-dlp", hint), reason)
        self.assertEqual(worker.failure("ffmpeg", b"HTTP Error 403"), "conversion")

    def test_pause(self):
        import json
        with TemporaryDirectory() as scratch, patch.object(worker,"ROOT",Path(scratch)), \
             patch.object(worker,"KEY","test",create=True), patch.object(worker,"cooldown",0), \
             patch.object(worker,"blocked",""), patch.object(worker,"media",side_effect=worker.Failed("verification")) as fetch, \
             worker.ThreadingHTTPServer(("127.0.0.1",0),worker.Handler) as server:
            th=Thread(target=server.serve_forever)
            th.start()
            try:
                for mode,v2 in [("mp3",True),("mp4",True),("mp4",False)]:
                    conn=HTTPConnection(*server.server_address,timeout=5)
                    headers={"Authorization":"Bearer test"}
                    if v2:
                        headers["X-LifeOS-Import-Errors"]="2"
                    conn.request("POST","/fetch",json.dumps({"mode":mode,"limit":99,"id":"example0001"}),headers)
                    response=conn.getresponse()
                    self.assertEqual(response.status,422 if v2 else 503)
                    body=response.read()
                    if v2:
                        self.assertEqual(json.loads(body),{"error":"verification"})
                    conn.close()
                self.assertEqual(fetch.call_count,1)
            finally:
                server.shutdown()
                th.join()

if __name__=="__main__":
    unittest.main()
