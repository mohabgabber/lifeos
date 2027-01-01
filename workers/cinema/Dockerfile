FROM golang:1.27.4-bookworm AS build
COPY main.go /src/main.go
RUN CGO_ENABLED=0 go build -trimpath -o /worker /src/main.go
FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg && rm -rf /var/lib/apt/lists/*
COPY --from=build /worker /usr/bin/cinema-worker
USER 65532:65532
ENTRYPOINT ["/usr/bin/cinema-worker"]
