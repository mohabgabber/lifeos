FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends tor ca-certificates && rm -rf /var/lib/apt/lists/*
USER 65530:65530
ENTRYPOINT ["tor","--ClientOnly","1","--DataDirectory","/state","--SocksPort","0","--TransPort","10.73.0.1:9040 IsolateClientAddr","--TransPort","[fd73:4c69:6665::1]:9040 IsolateClientAddr IPv6Traffic NoIPv4Traffic","--AvoidDiskWrites","1","--Log","warn stdout"]
