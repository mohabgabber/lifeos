"""No models or user recordings needed. Run with python -B test_worker.py."""

import http.client
import io
import json
import subprocess
import threading
import unittest
import wave
from unittest.mock import patch

import worker


def wav(rate=16000, frames=8000):
    buf = io.BytesIO()
    with wave.open(buf, "wb") as out:
        out.setnchannels(1)
        out.setsampwidth(2)
        out.setframerate(rate)
        out.writeframes(b"\x05\x06" * frames)
    return buf.getvalue()


class Check(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.server = worker.Server(("127.0.0.1", 0), worker.Handler)
        cls.thread = threading.Thread(target=cls.server.serve_forever, daemon=True)
        cls.thread.start()

    @classmethod
    def tearDownClass(cls):
        cls.server.shutdown()
        cls.thread.join(2)
        cls.server.server_close()

    def post(self, data, status=200, mime="audio/wav", length=None):
        client = http.client.HTTPConnection(*self.server.server_address, timeout=3)
        try:
            client.request("POST", "/transcribe", data, {
                "Content-Type": mime, "Content-Length": length or len(data)})
            response = client.getresponse()
            self.assertEqual(response.status, status)
            self.assertEqual(response.getheader("Cache-Control"), "no-store")
            return json.loads(response.read())
        finally:
            client.close()

    @patch("worker.subprocess.run")
    def test_private_multilingual(self, run):
        run.return_value.stdout = "  Hello.\n  مرحبا!\n".encode()
        sound = wav()
        reply = self.post(sound + b"secret metadata")
        self.assertEqual(reply, {"text": "Hello. مرحبا!"})
        args, kwargs = run.call_args
        self.assertEqual(kwargs["input"], sound)
        self.assertIn("auto", args[0])
        self.assertIn("-ng", args[0])
        self.assertEqual(args[0][-5:], ["-otxt", "-of", "-", "-f", "-"])
        self.assertEqual(kwargs["stderr"], subprocess.DEVNULL)
        self.assertLessEqual(kwargs["timeout"], 165)

    @patch("worker.subprocess.run")
    def test_invalid(self, run):
        self.post(b"broken", 400)
        self.post(wav()[:-2], 400)
        self.post(wav(rate=8000), 400)
        self.post(wav(), 400, "text/plain")
        self.post(b"", 413, length=worker.MAX_BYTES + 1)
        self.post(wav().replace(b"\x05\x06", b"\0\0"), 400)
        with patch("worker.MAX_FRAMES", 7999):
            self.post(wav(), 400)
        run.assert_not_called()

    @patch("worker.subprocess.run")
    def test_errors_and_recovery(self, run):
        with worker.slot:
            self.post(wav(), 429)
        run.side_effect = subprocess.TimeoutExpired("whisper-cli", 1)
        self.post(wav(), 504)
        run.side_effect = OSError("secret diagnostic")
        self.assertNotIn("secret", str(self.post(wav(), 503)))
        run.side_effect = None
        run.return_value.stdout = b""
        self.post(wav(), 400)
        run.return_value.stdout = b"Recovered"
        self.assertEqual(self.post(wav()), {"text": "Recovered"})


if __name__ == "__main__":
    unittest.main()
