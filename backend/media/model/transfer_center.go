package model

import (
	cinemamodel "lifeos/backend/cinema/model"
	"strconv"
)

// The cross-app view contains counts, never filenames, URLs, magnets, playback
// grants or decrypted titles. Commands go through the original app policy.
type CenterRequest struct {
	Action  string `json:"action"`
	App     string `json:"app"`
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Details bool   `json:"details"`
	Confirm bool   `json:"confirm"`
}

type CenterRow struct {
	ID        string    `json:"id"`
	App       string    `json:"app"`
	Kind      string    `json:"kind"`
	State     string    `json:"state"`
	Label     string    `json:"label"`
	Count     int       `json:"count,omitempty"`
	Completed int       `json:"completed,omitempty"`
	Bytes     int64     `json:"bytes,omitempty"`
	Total     int64     `json:"total,omitempty"`
	Rate      int       `json:"rate,omitempty"`
	Progress  float64   `json:"progress"`
	Actions   []string  `json:"actions,omitempty"`
	Parts     []float64 `json:"parts,omitempty"`
}

func TorrentSummary(j cinemamodel.TransferJob) CenterRow {
	x := CenterRow{ID: j.Collection, Kind: "torrent", App: "cinema", Label: "Torrent " + strconv.Itoa(j.Position+1), Rate: j.Down, Progress: j.Percent, State: "running"}
	if j.Remaining > 0 && j.Percent < 1 {
		x.Total = int64(float64(j.Remaining) / (1 - j.Percent))
		x.Bytes = x.Total - j.Remaining
	}
	for i, file := range j.Files {
		if i >= len(j.Wanted) || j.Wanted[i] != 1 || file.Length <= 0 {
			continue
		}
		x.Parts = append(x.Parts, float64(file.Completed)/float64(file.Length))
		x.Count++
		if file.Completed == file.Length {
			x.Completed++
		}
	}
	switch {
	case j.Ready && j.Phase == "done":
		x.State = "complete"
		x.Label = "Imported collection"
		x.Count = j.Imported
		x.Completed = j.Imported
		if j.Imported == 0 {
			x.State = "failed"
			x.Label = "No supported videos"
		}
	case j.StageFull:
		x.State = "failed"
		x.Label = "Torrent storage full"
	case j.Error != 0 || j.Phase == "storage" || j.Phase == "retry":
		x.State = "failed"
		x.Actions = []string{"verify"}
		if j.Phase == "storage" {
			x.Label = "Storage full"
		}
	case j.Ready:
		x.Label = "Adding to Cinema"
	case j.Metadata == 1 && j.Percent == 1 || j.Status == 1 || j.Status == 2:
		x.Label = "Verifying files"
	case j.Status == 0:
		x.State = "paused"
		x.Actions = []string{"resume"}
	default:
		x.Actions = []string{"pause", "first"}
	}
	if x.State != "complete" {
		x.Actions = append(x.Actions, "cancel")
	}
	return x
}
