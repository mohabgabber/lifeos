package profile

import (
	"lifeos/backend/internal/platform"
	profileservice "lifeos/backend/profile/service"
	"testing"
	"time"
)

func TestCloudPreservesPrivateDisplaySettings(t *testing.T) {
	s := platform.Server{Zone: time.UTC}
	p := profileservice.Defaults(&s)
	p.AppThemes = map[string]string{"music": "obsidian"}
	p.Accent = "#AAbbCC"
	p.Motion = "expressive"
	p.Density = "spacious"
	p.QuietFrom = "21:00"
	p.QuietTo = "06:00"
	p.OfflineMB = 185
	if e := p.Validate(); e != nil {
		t.Fatal(e)
	}
	incoming := profileservice.Defaults(&s)
	incoming.Bio = "changed"
	incoming.PreserveLocal(p, "alerts,appearance,device")
	if incoming.OfflineMB != 185 || incoming.Bio != "changed" || incoming.Accent != p.Accent || incoming.Motion != p.Motion || incoming.AppThemes["music"] != "obsidian" || incoming.QuietTo != "06:00" {
		t.Fatal("masked values overwritten")
	}
	for _, bad := range []string{"blue", "#0123", "url(a)", "#ABCDEF\n"} {
		incoming.Accent = bad
		if incoming.Validate() == nil {
			t.Fatal("unsafe color accepted", bad)
		}
	}
	incoming.Accent = ""
	incoming.AppThemes = map[string]string{"elsewhere": "dark"}
	if incoming.Validate() == nil {
		t.Fatal("unknown app accepted")
	}
}
