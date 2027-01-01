#!/bin/bash
# Run from the private deployment directory on the production Docker host.
set -euo pipefail
umask 077
base=/opt/lifeos
cfg=/etc/lifeos
private="$cfg/transfer-private"
stage=/var/lib/lifeos-cinema
image="$base/cinema-stage.img"
unit=$(systemd-escape -p --suffix=mount "$stage")
docker image inspect lifeos-transmission:4 >/dev/null
docker compose config --quiet
owner=$(docker exec expenseledger-house-jsc0e4-db-1 psql -U ledger -d ledger -Atc "SELECT m.id FROM members m LEFT JOIN lifeos_access l ON l.member=m.id WHERE m.role='owner' AND m.active AND NOT coalesce(l.restricted,false)")
[[ "$owner" =~ ^[A-Za-z0-9_-]{1,128}$ ]]
if ! mountpoint -q "$stage"; then
 if [ ! -e "$image" ]; then
  test ! -e "$stage"
  test ! -e "/etc/systemd/system/$unit"
  test "$(df -B1 --output=avail "$base" |tail -1)" -gt 53687091200
  install -d -m 0700 "$stage"
  truncate -s 32G "$image"
  mkfs.ext4 -q -m 0 -L lifeos_stage "$image"
  cat > "/etc/systemd/system/$unit" <<EOF
[Unit]
Description=Bounded private Cinema staging filesystem
Before=docker.service
[Mount]
What=$image
Where=$stage
Type=ext4
Options=loop,noexec,nosuid,nodev,noatime,discard
[Install]
WantedBy=local-fs.target
EOF
  chmod 0644 "/etc/systemd/system/$unit"
  systemctl daemon-reload
 fi
 test -f "/etc/systemd/system/$unit"
 systemctl enable --now "$unit"
fi
mountpoint -q "$stage"
test "$(findmnt --mountpoint "$stage" -n -o LABEL)" = lifeos_stage
install -d -m 0700 -o 61081 -g 65532 "$stage/state"
install -d -m 0750 -o 61081 -g 65532 "$stage/stage"
install -d -m 0750 -o root -g 65532 "$private"
if [ ! -e "$private/login.json" ]; then
 printf '{"user":"cinema","password":"%s"}\n' "$(openssl rand -hex 32)" > "$private/login.json"
fi
ip -4 -o address show scope global | awk '{split($4,a,"/");print a[1]}' |sort -u|paste -sd, - > "$private/host-v4"
chown root:65532 "$private/login.json" "$private/host-v4"
chmod 0640 "$private/login.json" "$private/host-v4"
python3 - "$owner" <<'PY'
import json,sys,re,os
dir='/etc/lifeos/'
auth=json.load(open(dir+'transfer-private/login.json'))
assert re.fullmatch('[a-f0-9]{64}',auth['password'])
p=dir+'transmission.env'
with open(p+'.pending','w') as f:
 for k,v in dict(ENABLED=1,ROLE='owner',MEMBER=sys.argv[1],STAGE='/cinema-stage',URL='http://transmission:9091/transmission/rpc',USER=auth['user'],PASSWORD=auth['password']).items():
  f.write('LIFEOS_TRANSMISSION_'+k+'='+str(v)+'\n')
 if os.path.isfile(p):
  with open(p) as prev:
   for line in prev:
    if line.startswith(('LIFEOS_YOUTUBE_WORKER=','LIFEOS_YOUTUBE_KEY=')): f.write(line.rstrip()+'\n')
os.chmod(p+'.pending',0o600)
os.replace(p+'.pending',p)
PY
net=lifeos-cinema-control
if ! docker network inspect "$net" >/dev/null 2>&1; then
 docker network create --internal --driver bridge --subnet=172.29.242.0/28 "$net" >/dev/null
fi
test "$(docker network inspect "$net" --format '{{.Internal}} {{(index .IPAM.Config 0).Subnet}}')" = 'true 172.29.242.0/28'
docker compose up -d --no-build
df -h "$stage"
