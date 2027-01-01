#!/bin/sh
set -eu
umask 077
test -w /stage
test -w /state
file=/state/settings.json
if [ ! -s "$file" ]; then echo '{}' > "$file"; fi
# Only the speed schedule is mutable through the app. Always reapply the
# storage, RPC and seeding policy on startup. No passwords on the command line.
jq --slurpfile auth /run/private/login.json '
  with_entries(select(.key | startswith("alt_speed_"))) + {
  "rpc-enabled":true, "rpc-port":9091, "rpc-bind-address":"172.29.242.2",
  "rpc-whitelist-enabled":true, "rpc-whitelist":"172.29.242.*",
  "rpc-host-whitelist-enabled":true, "rpc-host-whitelist":"transmission",
  "rpc-authentication-required":true,
  "rpc-username":$auth[0].user, "rpc-password":$auth[0].password,
  "download-dir":"/stage", "incomplete-dir-enabled":false,
  "watch-dir-enabled":false, "rename-partial-files":true,
  "start-added-torrents":false, "ratio-limit-enabled":true, "ratio-limit":0,
  "seed-queue-enabled":true, "seed-queue-size":0,
  "speed-limit-down-enabled":false, "speed-limit-up-enabled":false,
  "peer-limit-global":400, "peer-limit-per-torrent":150,
  "download-queue-size":4, "download-queue-enabled":true,
  "cache-size-mib":32, "dht-enabled":true, "pex-enabled":true, "lpd-enabled":false,
  "utp-enabled":true, "port-forwarding-enabled":false,
  "script-torrent-added-enabled":false,"script-torrent-done-enabled":false,
  "script-torrent-done-seeding-enabled":false,
  "umask":"027", "message-level":1
 } | with_entries(.key |= gsub("-";"_"))' "$file" > "$file.next"
mv "$file.next" "$file"
exec transmission-daemon -f -g /state --log-level=error
