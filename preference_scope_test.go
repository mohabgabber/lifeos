package main

import (
	"testing"
	"time"
)

func TestCloudPreservesPrivateDisplaySettings(t *testing.T) {
	s := server{zone: time.UTC}
	p := s.defaults()
	p.AppThemes = map[string]string{"music": "obsidian"}
	p.Accent = "#AAbbCC"
	p.Motion = "expressive"
	p.Density = "spacious"
	p.QuietFrom = "21:00"
	p.QuietTo = "06:00"
	p.OfflineMB = 185
	if e := p.validate(); e != nil {
		t.Fatal(e)
	}
	incoming := s.defaults()
	incoming.Bio = "changed"
	incoming.preserveLocal(p, "alerts,appearance,device")
	if incoming.OfflineMB != 185 || incoming.Bio != "changed" || incoming.Accent != p.Accent || incoming.Motion != p.Motion || incoming.AppThemes["music"] != "obsidian" || incoming.QuietTo != "06:00" {
		t.Fatal("masked values overwritten")
	}
	for _, bad := range []string{"blue", "#0123", "url(a)", "#ABCDEF\n"} {
		incoming.Accent = bad
		if incoming.validate() == nil {
			t.Fatal("unsafe color accepted", bad)
		}
	}
	incoming.Accent = ""
	incoming.AppThemes = map[string]string{"elsewhere": "dark"}
	if incoming.validate() == nil {
		t.Fatal("unknown app accepted")
	}
}
