FROM debian:trixie-slim
RUN set -eux; \
    echo 'deb http://deb.debian.org/debian trixie-backports main' > /etc/apt/sources.list.d/backports.list; \
    apt-get update; \
    DEBIAN_FRONTEND=noninteractive apt-get install --no-install-recommends -y \
        ca-certificates jq nftables util-linux tzdata; \
    DEBIAN_FRONTEND=noninteractive apt-get install -t trixie-backports --no-install-recommends -y transmission-daemon; \
    transmission-daemon --version 2>&1 | grep -E '[4][.][1-9]'; \
    rm -rf /var/lib/apt/lists/*
COPY --chmod=755 isolate.sh start.sh /usr/local/bin/
ENV HOME=/state TZ=Africa/Cairo
ENTRYPOINT ["/usr/local/bin/isolate.sh"]
