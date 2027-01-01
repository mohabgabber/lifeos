package music

import (
	"encoding/binary"
	cinemamodel "lifeos/backend/cinema/model"
	musicmodel "lifeos/backend/music/model"
	"testing"
)

func TestWaveformCompaction(t *testing.T) {
	var w musicmodel.WaveEnvelope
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
	bins := w.Bins()
	if len(bins) != 120 || bins[0] == 0 {
		t.Fatal("missing bins")
	}
	for _, b := range bins {
		if b != bins[0] {
			t.Fatal("incorrect energy")
		}
	}
}

func TestCinemaStageManifest(t *testing.T) {
	job := cinemamodel.TransferJob{Ready: true, Files: []cinemamodel.TransferFile{{Name: "Season/1.mp4", Completed: 5, Length: 5}, {Name: "Season/2.MKV", Completed: 1, Length: 1}}, Wanted: []int{1, 1}}
	if !cinemamodel.CleanupManifest(job) {
		t.Fatal("verified files excluded")
	}
	job.Wanted[1] = 0
	if cinemamodel.CleanupManifest(job) {
		t.Fatal("unselected film must prevent cleanup")
	}
	job.Wanted[1] = 1
	job.Files[1].Name = "Season/2.srt"
	if cinemamodel.CleanupManifest(job) {
		t.Fatal("sidecar must prevent cleanup")
	}
	job.Files[1].Name = "Season/2.mkv"
	job.Files[1].Completed = 0
	if cinemamodel.CleanupManifest(job) {
		t.Fatal("unfinished import must prevent cleanup")
	}
}
