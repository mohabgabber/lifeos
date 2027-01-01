package main

import (
	"fmt"
	"lifeos/backend/internal/shield"
	"strings"
)

// Only addresses from the validated WireGuard configuration can enter nft.
// Refresh short leases in the same transaction as the egress restrictions.
func meshLeases(peers map[string]shield.Peer, links []shield.MeshRoute, now int64) string {
	byID := map[string]shield.Peer{}
	for _, p := range peers {
		if !p.WebOnly && p.Slot >= 2 && p.Slot <= 254 {
			byID[p.ID] = p
		}
	}
	var out strings.Builder
	for _, l := range links {
		a, ok := byID[l.From]
		b, found := byID[l.To]
		if !ok || !found || a.Slot == b.Slot || l.Port < 1024 || l.Port > 65535 || (l.Protocol != "tcp" && l.Protocol != "udp") || l.Expires <= now {
			continue
		}
		for i := 0; i < 2; i++ {
			for _, v := range []struct{ family, src, dst string }{{"4", a.IP(), b.IP()}, {"6", a.IPv6(), b.IPv6()}} {
				fmt.Fprintf(&out, "add element inet shield mesh%s { %s . %s . %s . %d timeout %ds }\n", v.family, v.src, v.dst, l.Protocol, l.Port, min(int64(25), l.Expires-now))
			}
			a, b = b, a
		}
	}
	return out.String()
}
