package main

import (
	"encoding/base64"
	"lifeos/backend/internal/shield"
	"strings"
	"testing"
)

func TestDesktopRoutes(t *testing.T) {
	peer := shield.Peer{Slot: 3}
	key := base64.StdEncoding.EncodeToString([]byte("12345678901234567890123456789012"))
	p := desktopProfile{IP: peer.IP(), IPv6: peer.IPv6(), Public: key, Secret: key, Endpoint: "vpn.example.com:51820", Mesh: true}
	conf, err := p.config()
	if err != nil || !strings.Contains(conf, "10.73.0.0/24, fd73:4c69:6665::/64") || strings.Contains(conf, "DNS =") || strings.Contains(conf, "::/0") {
		t.Fatal("unexpected Mesh routes", err)
	}
	p.Mesh = false
	conf, err = p.config()
	if err != nil || !strings.Contains(conf, "DNS = 10.73.0.1") || !strings.Contains(conf, "0.0.0.0/0, ::/0") {
		t.Fatal("missing Shield routes", err)
	}
	p.Linked = true
	p.Exit = "192.0.2.11"
	conf, err = p.config()
	if err != nil || !strings.Contains(conf, "127.0.0.1:52821") || !strings.Contains(conf, "192.0.2.10/32") || strings.Contains(conf, "0.0.0.0/0") {
		t.Fatal("relay loop", err)
	}
	p.Endpoint += "\nPostUp = test"
	if _, err := p.config(); err == nil {
		t.Fatal("unexpected endpoint accepted")
	}
}
