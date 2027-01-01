package main

import (
	"encoding/binary"
	"testing"
)

func waveBins(raw []byte) []byte {
	var w waveEnvelope
	w.Write(raw)
	return w.bins()
}
func TestWaveformCompaction(t *testing.T) {
	var w waveEnvelope
	// Odd sized writes can split a sample and the final bucket is short.
	p := make([]byte, 2400002)
	for i := 0; i < len(p); i += 2 {
		binary.LittleEndian.PutUint16(p[i:], 3300)
	}
	for len(p) > 0 {
		size := min(32767, len(p))
		w.Write(p[:size])
		p = p[size:]
	}
	bins := w.bins()
	if len(bins) != 120 || bins[0] == 0 {
		t.Fatal("missing bins")
	}
	for _, b := range bins {
		if b != bins[0] {
			t.Fatal("incorrect energy")
		}
	}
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

func TestCinemaStageManifest(t *testing.T) {
	job := transferJob{Ready: true, Files: []transferFile{{Name: "Season/1.mp4", Completed: 5, Length: 5}, {Name: "Season/2.MKV", Completed: 1, Length: 1}}, Wanted: []int{1, 1}}
	if !cleanupManifest(job) {
		t.Fatal("verified files excluded")
	}
	job.Wanted[1] = 0
	if cleanupManifest(job) {
		t.Fatal("unselected film must prevent cleanup")
	}
	job.Wanted[1] = 1
	job.Files[1].Name = "Season/2.srt"
	if cleanupManifest(job) {
		t.Fatal("sidecar must prevent cleanup")
	}
	job.Files[1].Name = "Season/2.mkv"
	job.Files[1].Completed = 0
	if cleanupManifest(job) {
		t.Fatal("unfinished import must prevent cleanup")
	}
}
