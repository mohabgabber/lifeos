FROM python:3.12-slim-bookworm
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 OMP_NUM_THREADS=2 OPENBLAS_NUM_THREADS=1
WORKDIR /voice
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg libespeak-ng1 libgomp1 curl ca-certificates && rm -rf /var/lib/apt/lists/*
RUN pip install --no-cache-dir piper-tts==1.3.0
RUN set -eu; base=https://huggingface.co/rhasspy/piper-voices/resolve/b35e8d70c72a6e090b48d2886a80bce91d8a9593/en/en_US/ljspeech/medium; \
    for f in en_US-ljspeech-medium.onnx en_US-ljspeech-medium.onnx.json MODEL_CARD; do \
      curl --retry 4 --fail -sSL "$base/$f" -o "$f"; \
    done; \
    echo '6f52a751e2349abe7a76735eb09dc1875298c77ea2342ffd2fef79ff81b87f22  en_US-ljspeech-medium.onnx' | sha256sum -c -; \
    echo '141d612cc0a95ed7efc1ca936b845c2364967f2e9217c5dbfcf69fc4d6c65860  en_US-ljspeech-medium.onnx.json' | sha256sum -c -
ARG LIFEOS_ENABLE_KOKORO=1
ENV LIFEOS_ENABLE_KOKORO=${LIFEOS_ENABLE_KOKORO}
RUN set -eu; if [ "$LIFEOS_ENABLE_KOKORO" = "1" ]; then \
      pip install --no-cache-dir kokoro-onnx==0.7.0; \
      for f in kokoro-v1.0.onnx voices-v1.0.bin; do \
        curl --retry 4 --fail -sSL "https://github.com/thewh1teagle/kokoro-onnx/releases/download/model-files-v1.0/$f" -o "$f"; \
      done; \
      test "$(stat -c %s kokoro-v1.0.onnx)" = 325532387; \
      test "$(stat -c %s voices-v1.0.bin)" = 28214398; \
    fi
COPY worker.py check.py ./
USER 65534
HEALTHCHECK --interval=15s --timeout=5s --start-period=20s CMD python -c "import urllib.request; urllib.request.urlopen('http://localhost:8091/health',timeout=3)"
CMD ["python","worker.py"]
