FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends \
    python3 python3-pil python3-pikepdf python3-reportlab python3-defusedxml python3-qrcode python3-seccomp \
    zbar-tools tesseract-ocr-eng tesseract-ocr-ara tesseract-ocr-osd tesseract-ocr \
    poppler-utils qpdf ffmpeg fonts-dejavu-core libreoffice-writer-nogui fonts-liberation2 fonts-crosextra-carlito fonts-crosextra-caladea fonts-noto-core libjpeg62-turbo && rm -rf /var/lib/apt/lists/*
ENV PYTHONDONTWRITEBYTECODE=1 LANG=C.UTF-8 OMP_THREAD_LIMIT=1 HOME=/tmp
WORKDIR /opt
COPY --chmod=0644 server.py process.py ./
USER 61084:65532
ENTRYPOINT ["python3","-I","/opt/server.py"]
