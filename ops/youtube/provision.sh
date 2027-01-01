#!/bin/bash
# Run only on the designated production Docker host from the worker source directory.
set -euo pipefail
umask 077
cfg=/etc/lifeos
private=$cfg/youtube-private
test "$(docker network inspect lifeos-cinema-control --format '{{.Internal}} {{(index .IPAM.Config 0).Subnet}}')" = 'true 172.29.242.0/28'
test -s "$cfg/transmission.env"
docker compose config --quiet
docker image inspect lifeos-youtube:2 >/dev/null
install -d -m 0700 -o 61082 -g 65532 /var/lib/lifeos-youtube
install -d -m 0750 -o root -g 65532 "$private"
if [[ ! -e "$private/key" ]]; then openssl rand -hex 32 > "$private/key"; fi
ip -4 -o address show scope global | awk '{split($4,a,"/");print a[1]}' |sort -u|paste -sd, - > "$private/host-v4"
chown root:65532 "$private/key" "$private/host-v4"
chmod 0640 "$private/key" "$private/host-v4"
docker compose up -d --no-build
# Production already mounts this private file for dedicated media service settings.
python3 - "$cfg" <<'PY'
from pathlib import Path
import sys,os,re
directory=Path(sys.argv[1])
key=(directory/'youtube-private'/'key').read_text().strip()
assert re.fullmatch('[a-f0-9]{64}',key)
p=directory/'transmission.env'
lines=[l for l in p.read_text().splitlines() if not l.startswith(('LIFEOS_YOUTUBE_WORKER=','LIFEOS_YOUTUBE_KEY='))]
assert any(l.startswith('LIFEOS_TRANSMISSION_ENABLED=1') for l in lines)
lines.extend(['LIFEOS_YOUTUBE_WORKER=http://youtube-import:8091','LIFEOS_YOUTUBE_KEY='+key])
temp=p.with_suffix('.youtube-pending')
temp.write_text('\n'.join(lines)+'\n')
temp.chmod(0o600)
os.replace(temp,p)
PY
