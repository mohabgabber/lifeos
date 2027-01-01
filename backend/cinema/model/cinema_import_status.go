package model

import (
	"context"
	"database/sql"
	"io/fs"
	"lifeos/backend/internal/platform"
	"path"
	"strings"
)

// Release notes bundled by a torrent are staging metadata. Do not let them
// pin a multi-gigabyte video forever. Keep subtitles, artwork, other extras,
// partially downloaded files and unselected files for explicit review.
func StagedVideos(j TransferJob) (TransferJob, bool) {
	if !j.Ready || len(j.Files) != len(j.Wanted) {
		return j, false
	}
	files := make([]TransferFile, 0, len(j.Files))
	for i, f := range j.Files {
		if j.Wanted[i] != 1 || f.Length < 0 || f.Completed != f.Length || !fs.ValidPath(f.Name) || strings.ContainsAny(f.Name, ":\\") {
			return j, false
		}
		if f.Length <= 64<<10 && strings.EqualFold(path.Ext(f.Name), ".nfo") {
			continue
		}
		files = append(files, f)
	}
	j.Files = files
	j.Wanted = j.Wanted[:len(files)]
	return j, len(files) > 0 && len(VideoFiles(j)) == len(files)
}

func CleanupManifest(j TransferJob) bool {
	_, ok := StagedVideos(j)
	return ok
}

func TransferOutcomes(ctx context.Context, tx *sql.Tx, owner string, hidden bool, j *TransferJob) error {
	if !j.Ready || len(j.Files) == 0 {
		return nil
	}
	sources := make([]string, len(j.Files))
	for i, f := range j.Files {
		sources[i] = platform.Digest("transfer/" + j.Collection + "/" + f.Name)
	}
	rs, e := tx.QueryContext(ctx, `SELECT m.source,o.bytes FROM media_sources m JOIN cinema_objects o ON o.owner=m.owner AND o.id=m.item AND o.concealed=$3
 WHERE m.app='cinema' AND m.owner=$1 AND m.source=ANY($2) AND o.state='ready' AND o.purpose='video' AND o.bytes=o.received AND o.checksum<>'' FOR SHARE OF o`, owner, sources, hidden)
	if e != nil {
		return e
	}
	defer rs.Close()
	ready := map[string]int64{}
	for rs.Next() {
		var source string
		var n int64
		if e = rs.Scan(&source, &n); e != nil {
			return e
		}
		ready[source] = n
	}
	if rs.Err() != nil {
		return rs.Err()
	}
	videos := map[string]bool{}
	for _, v := range VideoFiles(*j) {
		videos[v.Name] = true
	}
	j.Outcomes = make([]string, len(j.Files))
	j.Selected = len(videos)
	for i, f := range j.Files {
		state := "Queued for import"
		switch {
		case i >= len(j.Wanted) || j.Wanted[i] != 1:
			state = "Not selected"
		case !videos[f.Name]:
			state = "Not a supported video"
		case ready[sources[i]] == f.Length:
			state = "In library"
		case j.Phase == "done":
			state = "Not imported or removed"
		case j.Phase == "storage":
			state = "Waiting for space"
		case j.Phase == "retry":
			state = "Waiting for retry"
		}
		j.Outcomes[i] = state
	}
	return nil
}
