FROM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY internal/shield internal/shield
COPY cmd/shield cmd/shield
RUN CGO_ENABLED=0 go build -trimpath -o /gateway ./cmd/shield
COPY cmd/shieldlink cmd/shieldlink
RUN CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /ShieldLink.exe ./cmd/shieldlink
FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates wireguard-tools iproute2 nftables && rm -rf /var/lib/apt/lists/*
COPY --from=build /gateway /usr/local/bin/gateway
COPY --from=build /ShieldLink.exe /opt/ShieldLink.exe
COPY shield/start.sh shield/gateway.nft /opt/
ENTRYPOINT ["/bin/sh","/opt/start.sh"]
