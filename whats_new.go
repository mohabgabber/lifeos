package main

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

//go:embed mobile/assets/updates/notes.json
var releaseHighlights []byte

func includeReleaseNotes(manifest map[string]any) {
	var n struct {
		Version    string
		Highlights []struct{ Title, Text string }
	}
	if json.Unmarshal(releaseHighlights, &n) != nil || manifest["versionName"] != n.Version {
		return
	}
	var lines []string
	for _, v := range n.Highlights {
		lines = append(lines, v.Title+" — "+v.Text)
	}
	manifest["releaseNotes"] = strings.Join(lines, "\n\n")
}

var updateVersion = regexp.MustCompile(`^[1-9][0-9]{0,3}\.[0-9]{1,4}\.[0-9]{1,4}$`)

// The installed client supplies its bundled version, never the APK available for download.
func (s *server) whatsNew(w http.ResponseWriter, r *http.Request) (any, error) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in struct{ Version, Receipt string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if !updateVersion.MatchString(in.Version) {
		return nil, bad("Invalid version")
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	m, err := sessionMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	ticket := digest("whats-new/" + sessionDigest(r) + "/" + m.ID + "/" + in.Version)
	if in.Receipt != "" {
		if in.Receipt != ticket {
			return nil, forbidden
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO lifeos_seen_updates(member,version) VALUES ($1,$2) ON CONFLICT DO NOTHING`, m.ID, in.Version)
		if err != nil {
			return nil, err
		}
		return done, tx.Commit()
	}
	var seen bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM lifeos_seen_updates WHERE member=$1 AND version=$2)", m.ID, in.Version).Scan(&seen); err != nil {
		return nil, err
	}
	if seen {
		return fields{"seen": true}, nil
	}
	return fields{"receipt": ticket}, nil
}
