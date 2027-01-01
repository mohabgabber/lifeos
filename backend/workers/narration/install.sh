#!/bin/bash
# Run from this folder on the production Docker host. Join only the database's
# internal network. No published ports, external egress, credentials or mounts.
set -euo pipefail
cd "$(dirname "$0")"
app=$(docker ps --filter publish=24863 --format '{{.ID}}' | head -1)
if [[ -z "$app" ]]; then
    app=$(docker ps --filter ancestor=lifeos:local --format '{{.ID}}' | head -1)
fi
test -n "$app"
network=
for n in $(docker inspect --format '{{range $n, $_ := .NetworkSettings.Networks}}{{$n}} {{end}}' "$app"); do
    if [[ "$n" == *_private && "$(docker network inspect -f '{{.Internal}}' "$n")" == true ]]; then network="$n"; break; fi
done
test -n "$network"
voice_high=${LIFEOS_ENABLE_KOKORO:-1}
[[ "$voice_high" == 1 || "$voice_high" == 0 ]]
docker build --build-arg "LIFEOS_ENABLE_KOKORO=$voice_high" -t lifeos-listen:1 .
name="lifeos-listen-$(date +%s)"
docker run -d --name "$name" --network "$network" --network-alias lifeos-listen \
  --cpus 2 --memory 2g --memory-swap 2g --pids-limit 100 --read-only \
  --tmpfs /tmp:rw,noexec,nosuid,size=32m --tmpfs /phonemes:rw,exec,nosuid,nodev,mode=1777,size=16m -e TMPDIR=/phonemes --cap-drop=ALL --security-opt no-new-privileges \
  --restart unless-stopped lifeos-listen:1
for attempt in {1..20}; do
    if [[ "$(docker inspect -f '{{.State.Health.Status}}' "$name")" == healthy ]]; then
        for old in $(docker ps -a --filter 'name=^/lifeos-listen-[0-9]+$' --format '{{.Names}}'); do
            if [[ "$old" != "$name" ]]; then docker rm -f "$old"; fi
        done
        echo "Narration ready"
        exit 0
    fi
    sleep 4
done
docker logs --tail 12 "$name"
docker rm -f "$name"
exit 1
