FROM node:24-bookworm-slim
RUN apt-get update && apt-get install --no-install-recommends -y ca-certificates python3-venv ffmpeg nftables util-linux && rm -rf /var/lib/apt/lists/* && \
    python3 -m venv /opt/yt && /opt/yt/bin/pip install --no-cache-dir 'yt-dlp[default]==2026.12.12'
ENV PATH=/opt/yt/bin:$PATH HOME=/tmp PYTHONDONTWRITEBYTECODE=1 LANG=C.UTF-8
COPY worker.py /opt/worker.py
COPY --chmod=755 isolate.sh /usr/local/bin/isolate.sh
ENTRYPOINT ["/usr/local/bin/isolate.sh"]
