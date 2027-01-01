#!/bin/sh
set -eu
# This ruleset lives in the downloader's own network namespace. Do not run on the host.
test -f /.dockerenv
test -s /run/private/host-v4
host_ips=$(cat /run/private/host-v4)
case "$host_ips" in ''|*[!0-9.,]*) exit 1;; esac
# Docker may retain the namespace across a restart.
if nft list table inet lifeos >/dev/null 2>&1; then nft delete table inet lifeos; fi
nft -f - <<EOF
table inet lifeos {
 chain incoming {
  type filter hook input priority 0; policy drop;
  ct state established,related accept
  # Docker DNS queries loop back through INPUT after destination translation.
  iifname "lo" ip daddr 127.0.0.11 accept
  ip saddr 172.29.242.0/28 ip daddr 172.29.242.2 tcp dport 9091 accept
 }
 chain outgoing {
  type filter hook output priority 0; policy drop;
  ct state established,related accept
  ip daddr 127.0.0.11 accept
  ip daddr { 0.0.0.0/8, 10.0.0.0/8, 100.64.0.0/10, 127.0.0.0/8, 169.254.0.0/16, 172.16.0.0/12, 192.0.0.0/24, 192.0.2.0/24, 192.88.99.0/24, 192.168.0.0/16, 198.18.0.0/15, 198.51.100.0/24, 203.0.113.0/24, 224.0.0.0/3 } reject
  ip daddr { $host_ips } reject
  meta nfproto ipv4 meta l4proto { tcp, udp } accept
 }
}
EOF
exec setpriv --reuid=61081 --regid=65532 --clear-groups --no-new-privs --inh-caps=-all --ambient-caps=-all --bounding-set=-all /usr/local/bin/start.sh
