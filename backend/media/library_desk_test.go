package media

import (
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	"testing"
)

func TestDeskReaderPositions(t *testing.T) {
	for _, test := range []struct {
		lesson bool
		want   int
	}{{true, 1}, {false, 3}} {
		hit := platform.Fields{}
		mediamodel.DeskMatch(hit, "🌊\r\nA wave\r\n  \r\nA Parhelion.", "parhelion", test.lesson)
		if hit["position"] != test.want || hit["snippet"] != "🌊 A wave A Parhelion." {
			t.Fatalf("unexpected passage %#v", hit)
		}
	}
	metadataOnly := platform.Fields{}
	mediamodel.DeskMatch(metadataOnly, "Body", "title", false)
	if len(metadataOnly) != 0 {
		t.Fatalf("metadata match moved the reader: %#v", metadataOnly)
	}
}
