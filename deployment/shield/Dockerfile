FROM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY backend/internal/shield backend/internal/shield
COPY backend/cmd/shield backend/cmd/shield
RUN CGO_ENABLED=0 go build -trimpath -o /gateway ./backend/cmd/shield
COPY backend/cmd/shieldlink backend/cmd/shieldlink
RUN CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /ShieldLink.exe ./backend/cmd/shieldlink
FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates wireguard-tools iproute2 nftables && rm -rf /var/lib/apt/lists/*
COPY --from=build /gateway /usr/local/bin/gateway
COPY --from=build /ShieldLink.exe /opt/ShieldLink.exe
COPY deployment/shield/start.sh deployment/shield/gateway.nft /opt/
ENTRYPOINT ["/bin/sh","/opt/start.sh"]
