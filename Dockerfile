FROM golang:1.27.4-bookworm AS backend
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY *.go *.sql academy_author.md LICENSE NOTICE ./
COPY careers_data/ ./careers_data/
COPY mobile/assets/updates/notes.json mobile/assets/updates/history.json ./mobile/assets/updates/
COPY mobile/assets/hobbies/data.json ./mobile/assets/hobbies/
COPY campaigns/field-notes-v1.json ./campaigns/
COPY mobile/assets/icons/ ./mobile/assets/icons/
COPY extension/daily/ ./extension/daily/
COPY contracts/course/*.schema.json ./contracts/course/
COPY contracts/research/*.schema.json ./contracts/research/
COPY internal ./internal
ARG REVISION=local
ARG LIFEOS_SOURCE_REPOSITORY
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.revision=$REVISION -X main.publishedRepository=$LIFEOS_SOURCE_REPOSITORY" -o /ledger .

FROM debian:bookworm-slim
RUN printf 'path-exclude=/usr/share/doc/*\npath-include=/usr/share/doc/*/copyright\npath-exclude=/usr/share/man/*\npath-exclude=/usr/share/locale/*\n' > /etc/dpkg/dpkg.cfg.d/01_minimal && \
    apt-get update && apt-get install -y --no-install-recommends ca-certificates curl ffmpeg tesseract-ocr-eng tesseract-ocr-ara tesseract-ocr python3 zstd espeak-ng && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=backend /ledger /app/ledger
COPY portal/ /app/portal/
COPY internal/atlas/ /app/internal/atlas/
COPY LICENSE NOTICE THIRD_PARTY.md docs/third-party-notices.txt docs/third-party-inventory.json /usr/share/doc/lifeos/
ENV LISTEN_ADDR=:8080 RELEASE_DIR=/app/releases OMP_THREAD_LIMIT=1
USER 65532:65532
EXPOSE 8080
HEALTHCHECK --interval=20s --timeout=4s --start-period=10s --retries=3 CMD curl -fsS http://127.0.0.1:8080/api/health || exit 1
ENTRYPOINT ["/app/ledger"]
