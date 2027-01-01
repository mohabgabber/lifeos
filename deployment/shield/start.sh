#!/bin/sh
set -eu
[ "$SHIELD_ISOLATED" = yes ]
test -f /run/secrets/gateway_private
test -f /opt/gateway.nft
# All rules are scoped to this private network namespace.
if ip link show wg0 >/dev/null 2>&1; then ip link delete wg0; fi
nft delete table inet shield 2>/dev/null || true
nft -f /opt/gateway.nft
# Keep administration ports on the gateway's public IPs outside the VPN.
if [ -n "${SHIELD_EXIT4:-}" ]; then
 case "$SHIELD_EXIT4" in *[!0-9.]*) exit 1;; esac
 nft add element inet shield host4 "{ $SHIELD_EXIT4 }"
fi
if [ -n "${SHIELD_EXIT6:-}" ]; then
 case "$SHIELD_EXIT6" in *[!0-9a-fA-F:]*) exit 1;; esac
 nft add element inet shield host6 "{ $SHIELD_EXIT6 }"
fi
ip link add wg0 type wireguard
wg set wg0 listen-port 51820 private-key /run/secrets/gateway_private
ip addr add 10.73.0.1/24 dev wg0
ip -6 addr add fd73:4c69:6665::1/64 dev wg0 nodad
ip link set wg0 mtu 1380 up
exec gateway
