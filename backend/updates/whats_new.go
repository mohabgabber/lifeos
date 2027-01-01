package updates

import (
	"encoding/json"
	"lifeos/app/assets"
	"lifeos/backend/internal/platform"
	"net/http"
	"regexp"
	"strings"
)

func IncludeReleaseNotes(manifest map[string]any) {
	var n struct {
		Version    string
		Highlights []struct{ Title, Text string }
	}
	releaseHighlights, err := assets.Content.ReadFile("updates/notes.json")
	if err != nil || json.Unmarshal(releaseHighlights, &n) != nil || manifest["versionName"] != n.Version {
		return
	}
	var lines []string
	for _, v := range n.Highlights {
		lines = append(lines, v.Title+" — "+v.Text)
	}
	manifest["releaseNotes"] = strings.Join(lines, "\n\n")
}

var UpdateVersion = regexp.MustCompile(`^[1-9][0-9]{0,3}\.[0-9]{1,4}\.[0-9]{1,4}$`)

// The installed client supplies its bundled version, never the APK available for download.
func WhatsNew(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in struct{ Version, Receipt string }
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	if !UpdateVersion.MatchString(in.Version) {
		return nil, platform.Bad("Invalid version")
	}
	ctx := r.Context()
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	m, err := platform.SessionMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	ticket := platform.Digest("whats-new/" + platform.SessionDigest(r) + "/" + m.ID + "/" + in.Version)
	if in.Receipt != "" {
		if in.Receipt != ticket {
			return nil, platform.Forbidden
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO lifeos_seen_updates(member,version) VALUES ($1,$2) ON CONFLICT DO NOTHING`, m.ID, in.Version)
		if err != nil {
			return nil, err
		}
		return platform.Done, tx.Commit()
	}
	var seen bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM lifeos_seen_updates WHERE member=$1 AND version=$2)", m.ID, in.Version).Scan(&seen); err != nil {
		return nil, err
	}
	if seen {
		return platform.Fields{"seen": true}, nil
	}
	return platform.Fields{"receipt": ticket}, nil
}
