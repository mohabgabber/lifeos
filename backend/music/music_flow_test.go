package music

import (
	"encoding/binary"
	musicmodel "lifeos/backend/music/model"
	"slices"
	"testing"
)

func TestMixMeasurements(t *testing.T) {
	b := make([]byte, 160*1000)
	for i := 0; i < 1000; i += 50 {
		for j := 0; j < 40; j++ {
			binary.LittleEndian.PutUint16(b[160*i+2*j:], 15000)
		}
	}
	p := musicmodel.MeasurePulse(b)
	if p.Bpm != 120 || p.Energy <= 0 {
		t.Fatal(p)
	}
	profiles := map[string]musicmodel.SonicProfile{"a": {Energy: .22, Bpm: 110, Pitch: 3}, "b": {Energy: 1, Bpm: 130, Pitch: 4}, "c": {Energy: .23, Bpm: 115, Pitch: 3}}
	if got := musicmodel.FlowOrder([]string{"a", "b", "d", "c", "e"}, profiles, map[string]bool{"d": true}, "harmonic"); !slices.Equal(got, []string{"a", "c", "b", "e", "d"}) {
		t.Fatal(got)
	}
}
