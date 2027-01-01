package cinema

import (
	cinemamodel "lifeos/backend/cinema/model"
	mediamodel "lifeos/backend/media/model"
	"net/netip"
	"testing"
)

func TestCinemaImportPolicy(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "192.168.1.1", "::1", "169.254.169.254", "::ffff:10.0.0.8", "fe80::1", "100.64.0.1", "0.0.0.0", "fc00::100"} {
		if mediamodel.PublicMediaIP(netip.MustParseAddr(ip)) {
			t.Fatalf("private destination %s", ip)
		}
	}
	if cinemamodel.CinemaType("poster", []byte("<svg/>"), 6) != "" || cinemamodel.CinemaType("captions", []byte("fake"), 4) != "" {
		t.Fatal("unrecognized types accepted")
	}
}
