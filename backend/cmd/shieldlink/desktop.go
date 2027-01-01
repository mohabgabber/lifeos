package main

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"lifeos/backend/internal/shield"
	"net"
	"net/netip"
	"strings"
)

type desktopProfile struct {
	Public, Secret, IP, IPv6, Endpoint, Exit, Token string
	Mesh, Linked                                    bool
}

func exceptHost(ip netip.Addr) string {
	var ranges []string
	for i := 0; i < 32; i++ {
		raw := ip.As4()
		binary.BigEndian.PutUint32(raw[:], binary.BigEndian.Uint32(raw[:])^(1<<(31-i)))
		ranges = append(ranges, netip.PrefixFrom(netip.AddrFrom4(raw), i+1).Masked().String())
	}
	return strings.Join(ranges, ", ")
}
func (p desktopProfile) config() (string, error) {
	bad := errors.New("invalid network profile")
	ip, e := netip.ParseAddr(p.IP)
	if e != nil || !ip.Is4() || ip.As4()[3] < 2 || ip.As4()[3] > 254 {
		return "", bad
	}
	peer := shield.Peer{Slot: int(ip.As4()[3])}
	k, err := base64.StdEncoding.DecodeString(p.Secret)
	if err != nil || len(k) != 32 || base64.StdEncoding.EncodeToString(k) != p.Secret || !shield.Public(p.Public) || strings.ContainsAny(p.Public, "\r\n") || peer.IP() != p.IP || peer.IPv6() != p.IPv6 {
		return "", bad
	}
	h, port, e := net.SplitHostPort(p.Endpoint)
	if e != nil || port != "51820" || (!shield.Domain(h) && net.ParseIP(h) == nil) || strings.ContainsAny(p.Endpoint, "\r\n\t ") {
		return "", bad
	}
	routes, dns := "0.0.0.0/0, ::/0", "DNS = 10.73.0.1\n"
	if p.Mesh {
		routes, dns = "10.73.0.0/24, fd73:4c69:6665::/64", ""
	}
	if p.Linked {
		host, e := netip.ParseAddr(p.Exit)
		if e != nil || !host.Is4() || host.IsPrivate() || !host.IsGlobalUnicast() {
			return "", bad
		}
		p.Endpoint = "127.0.0.1:52821"
		if !p.Mesh {
			routes = exceptHost(host) + ", ::/0"
		}
	}
	return fmt.Sprintf("[Interface]\nPrivateKey = %s\nAddress = %s/32, %s/128\n%sMTU = 1280\n\n[Peer]\nPublicKey = %s\nEndpoint = %s\nAllowedIPs = %s\nPersistentKeepalive = 25\n", p.Secret, p.IP, p.IPv6, dns, p.Public, p.Endpoint, routes), nil
}
