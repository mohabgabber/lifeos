package cinema

import (
	cinemamodel "lifeos/backend/cinema/model"
	"slices"
	"testing"
)

func TestCinemaEpisodeOrdering(t *testing.T) {
	j := cinemamodel.TransferJob{}
	for _, name := range []string{"Clip 10.mp4", "S02E01.mkv", "S01E10.mp4", "S1E2.mp4", "Clip 2.mp4", "../escape.mp4", "unselected.mp4"} {
		j.Files = append(j.Files, cinemamodel.TransferFile{Name: name, Length: 3, Completed: 3})
		j.Wanted = append(j.Wanted, 1)
	}
	j.Wanted[len(j.Wanted)-1] = 0
	names := []string{}
	for _, file := range cinemamodel.VideoFiles(j) {
		names = append(names, file.Name)
	}
	if !slices.Equal(names, []string{"S1E2.mp4", "S01E10.mp4", "S02E01.mkv", "Clip 2.mp4", "Clip 10.mp4"}) {
		t.Fatal(names)
	}
}
