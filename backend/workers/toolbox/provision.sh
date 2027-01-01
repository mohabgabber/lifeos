#!/bin/bash
set -euo pipefail
umask 077
export LIFEOS_TOOLBOX_REPLICAS="${LIFEOS_TOOLBOX_REPLICAS:-2}"
case "$LIFEOS_TOOLBOX_REPLICAS" in
  1) ;;
  2)
    # Reserve enough available memory for both workers plus 1 GiB of host headroom.
    available=$(awk '/^MemAvailable:/ {print $2}' /proc/meminfo)
    if [[ ! "$available" =~ ^[0-9]+$ ]] || ((available < 3328 * 1024)); then
      echo "Insufficient free host memory for two Toolbox parsers. Using one." >&2
      export LIFEOS_TOOLBOX_REPLICAS=1
    fi
    ;;
  *) echo "LIFEOS_TOOLBOX_REPLICAS must be 1 or 2" >&2; exit 1 ;;
esac
cfg=/etc/lifeos
test "$(docker network inspect lifeos-cinema-control --format '{{.Internal}}')" = 'true'
test -s "$cfg/transmission.env"
docker image inspect lifeos-toolbox:1 >/dev/null
if [[ ! -e "$cfg/toolbox.env" ]]; then
  printf 'LIFEOS_TOOLBOX_KEY=%s\n' "$(openssl rand -hex 32)" > "$cfg/toolbox.env"
fi
docker compose config --quiet
docker compose up -d --no-build
python3 - "$cfg" <<'PY'
from pathlib import Path
import sys,os,re
directory=Path(sys.argv[1])
key=(directory/'toolbox.env').read_text().strip()
assert re.fullmatch('LIFEOS_TOOLBOX_KEY=[a-f0-9]{64}',key)
p=directory/'transmission.env'
lines=[l for l in p.read_text().splitlines() if not l.startswith(('LIFEOS_TOOLBOX_WORKER=','LIFEOS_TOOLBOX_KEY='))]
assert 'LIFEOS_TRANSMISSION_ENABLED=1' in lines
lines.extend(['LIFEOS_TOOLBOX_WORKER=http://toolbox-worker:8093',key])
temp=p.with_suffix('.tools-pending')
temp.write_text('\n'.join(lines)+'\n')
temp.chmod(0o600)
os.replace(temp,p)
PY
