package music

import (
	"encoding/binary"
	musicmodel "lifeos/backend/music/model"
	"testing"
)

func waveBins(raw []byte) []byte {
	var w musicmodel.WaveEnvelope
	w.Write(raw)
	return w.Bins()
}

func TestWaveformSignal(t *testing.T) {
	if waveBins([]byte{1, 2, 3}) != nil {
		t.Fatal("invalid waveform")
	}
	raw := make([]byte, 2400)
	for i := 1200; i < len(raw); i += 2 {
		binary.LittleEndian.PutUint16(raw[i:], 2000)
	}
	bins := waveBins(raw)
	if len(bins) != 120 || bins[59] != 0 || bins[60] == 0 || bins[119] != bins[60] {
		t.Fatalf("wave shape %v", bins)
	}
}
