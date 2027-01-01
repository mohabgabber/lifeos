FROM golang:1.27.4-bookworm AS backend
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY backend/ ./backend/
COPY careers_data/ ./careers_data/
COPY app/assets/embed.go ./app/assets/
COPY app/assets/legal/LICENSE app/assets/legal/NOTICE ./app/assets/legal/
COPY app/assets/updates/notes.json app/assets/updates/history.json ./app/assets/updates/
COPY app/assets/hobbies/data.json ./app/assets/hobbies/
COPY campaigns/embed.go campaigns/field-notes-v1.json ./campaigns/
COPY app/assets/icons/ ./app/assets/icons/
COPY extension/embed.go ./extension/
COPY extension/daily/ ./extension/daily/
COPY contracts/embed.go ./contracts/
COPY contracts/course/*.schema.json ./contracts/course/
COPY contracts/research/*.schema.json ./contracts/research/
ARG REVISION=local
ARG LIFEOS_SOURCE_REPOSITORY
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.revision=$REVISION -X main.publishedRepository=$LIFEOS_SOURCE_REPOSITORY" -o /ledger ./backend/cmd/lifeos

FROM debian:bookworm-slim
RUN printf 'path-exclude=/usr/share/doc/*\npath-include=/usr/share/doc/*/copyright\npath-exclude=/usr/share/man/*\npath-exclude=/usr/share/locale/*\n' > /etc/dpkg/dpkg.cfg.d/01_minimal && \
    apt-get update && apt-get install -y --no-install-recommends ca-certificates curl ffmpeg tesseract-ocr-eng tesseract-ocr-ara tesseract-ocr python3 zstd espeak-ng && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=backend /ledger /app/ledger
COPY web/ /app/web/
COPY backend/internal/atlas/ /app/backend/internal/atlas/
COPY LICENSE NOTICE THIRD_PARTY.md docs/third-party-notices.txt docs/third-party-inventory.json /usr/share/doc/lifeos/
ENV LISTEN_ADDR=:8080 RELEASE_DIR=/app/releases OMP_THREAD_LIMIT=1
USER 65532:65532
EXPOSE 8080
HEALTHCHECK --interval=20s --timeout=4s --start-period=10s --retries=3 CMD curl -fsS http://127.0.0.1:8080/api/health || exit 1
ENTRYPOINT ["/app/ledger"]
