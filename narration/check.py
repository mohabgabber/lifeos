"""Synthetic, localhost-only readiness test for a staged renderer."""
import base64
import hashlib
import json
import subprocess
import sys
import time
import urllib.request


def ready(base='http://127.0.0.1:8091'):
    for _ in range(45):
        try:
            with urllib.request.urlopen(base + '/health', timeout=2) as result:
                if result.status == 200:
                    break
        except OSError:
            pass
        time.sleep(1)
    else:
        raise RuntimeError('Narration did not become healthy')
    voices = ['ljspeech']
    if '--natural' in sys.argv:
        voices += ['af_heart', 'bm_george']
    for voice in voices:
        text = 'Good morning. Your book is ready.'
        key = base64.b64encode(hashlib.sha256((voice + text).encode()).digest()).decode()
        request = urllib.request.Request(base + '/render', json.dumps(dict(
            text=text, key=key, voice=voice)).encode(), {'Content-Type': 'application/json'})
        for _ in range(4):
            with urllib.request.urlopen(request, timeout=20) as response:
                if response.status == 202:
                    continue
                if response.status == 200 and response.headers.get_content_type() == 'audio/mpeg':
                    pcm = subprocess.run(
                        ['ffmpeg', '-loglevel', 'error', '-f', 'mp3', '-i', 'pipe:0',
                         '-ac', '1', '-ar', '8000', '-f', 'u8', 'pipe:1'],
                        input=response.read(1 << 20), capture_output=True, check=True, timeout=6
                    ).stdout
                    if len(pcm) > 4000 and max(pcm) - min(pcm) > 15:
                        print(voice, 'ready')
                        break
                raise RuntimeError('Silent or malformed narration')
        else:
            raise RuntimeError('Narration did not render in time')


if __name__ == '__main__':
    ready()
