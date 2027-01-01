package model

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

var seasonEpisode = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:s([0-9]{1,4})[ ._-]*e|([0-9]{1,4})x|ep?(?:isode)?[ ._-]*)([0-9]{1,5})(?:[^0-9]|$)`)

var numberParts = regexp.MustCompile(`[0-9]+`)

func EpisodeInfo(name string) (int, int) {
	m := seasonEpisode.FindStringSubmatch(name)
	if len(m) == 0 {
		return 0, 0
	}
	season, _ := strconv.Atoi(m[1] + m[2])
	episode, _ := strconv.Atoi(m[3])
	return max(1, season), episode
}

func naturalVideoName(s string) string {
	return numberParts.ReplaceAllStringFunc(strings.ToLower(s), func(value string) string {
		v := strings.TrimLeft(value, "0")
		return fmt.Sprintf("%06d%s", len(v), v)
	})
}

func BoundedTitle(name string, n int) string {
	name = strings.TrimSpace(strings.Map(func(ch rune) rune {
		if ch < 32 {
			return ' '
		}
		return ch
	}, name))
	if len(name) > n {
		name = name[:n]
		for !utf8.ValidString(name) {
			name = name[:len(name)-1]
		}
	}
	if name == "" {
		return "Untitled"
	}
	return name
}

func VideoFiles(j TransferJob) []TransferFile {
	var files []TransferFile
	for i, f := range j.Files {
		if i >= len(j.Wanted) || j.Wanted[i] != 1 || f.Completed != f.Length || f.Length <= 0 || !fs.ValidPath(f.Name) || strings.ContainsAny(f.Name, ":\\") {
			continue
		}
		if slices.Contains([]string{".mp4", ".mkv", ".mov", ".webm", ".ogv", ".m4v", ".avi"}, strings.ToLower(path.Ext(f.Name))) {
			files = append(files, f)
		}
	}
	sort.SliceStable(files, func(i, k int) bool {
		a, b := files[i].Name, files[k].Name
		x, y := EpisodeInfo(path.Base(a))
		u, v := EpisodeInfo(path.Base(b))
		if (y > 0) != (v > 0) {
			return y > 0
		}
		if x != u {
			return x < u
		}
		if y != v {
			return y < v
		}
		return naturalVideoName(a) < naturalVideoName(b)
	})
	return files
}

var ErrUnsupportedTransfer = errors.New("unsupported video container")

func AttachVideo(ctx context.Context, tx *sql.Tx, owner, collection, source, id string, position int) error {
	var custom bool
	e := tx.QueryRowContext(ctx, "SELECT custom_order FROM cinema_collections WHERE owner=$1 AND id=$2 FOR UPDATE", owner, collection).Scan(&custom)
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO cinema_collection_items(collection,item,position)
 SELECT $1,$2,CASE WHEN $3 THEN coalesce(max(position),0)+1 ELSE $4 END FROM cinema_collection_items WHERE collection=$1 ON CONFLICT DO NOTHING`, collection, id, custom, position)
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO media_sources(owner,app,source,item) VALUES($1,'cinema',$2,$3) ON CONFLICT DO NOTHING`, owner, source, id)
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, "UPDATE cinema_collections SET revision=revision+1,changed=clock_timestamp() WHERE id=$1", collection)
	if e != nil {
		return e
	}
	return tx.Commit()
}
