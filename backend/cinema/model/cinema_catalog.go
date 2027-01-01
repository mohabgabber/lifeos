package model

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"lifeos/backend/internal/platform"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const CinemaChunk = 1 << 20

type cinemaChapter struct {
	Name    string  `json:"name"`
	Seconds float64 `json:"seconds"`
}

type CinemaMeta struct {
	Title       string          `json:"title"`
	Alternate   string          `json:"alternate,omitempty"`
	Kind        string          `json:"kind"`
	Year        int             `json:"year,omitempty"`
	Description string          `json:"description,omitempty"`
	Genre       string          `json:"genre,omitempty"`
	Cast        string          `json:"cast,omitempty"`
	Country     string          `json:"country,omitempty"`
	Language    string          `json:"language,omitempty"`
	Tags        string          `json:"tags,omitempty"`
	Folder      string          `json:"folder,omitempty"`
	Collection  string          `json:"collection,omitempty"`
	Edition     string          `json:"edition,omitempty"`
	Series      string          `json:"series,omitempty"`
	Season      int             `json:"season,omitempty"`
	Episode     int             `json:"episode,omitempty"`
	Age         int             `json:"age"`
	Rating      float64         `json:"rating,omitempty"`
	Poster      string          `json:"poster,omitempty"`
	Backdrop    string          `json:"backdrop,omitempty"`
	Captions    []string        `json:"captions,omitempty"`
	Audio       []string        `json:"audio,omitempty"`
	Chapters    []cinemaChapter `json:"chapters,omitempty"`
}

func (m CinemaMeta) validate() error {
	if strings.TrimSpace(m.Title) == "" || len(m.Title) > 512 || len(m.Description) > 8000 || len(m.Cast) > 3000 || len(m.Tags) > 1500 || m.Rating < 0 || m.Rating > 10 || m.Age < 0 || m.Age > 18 || m.Year < 0 || m.Year > 9999 || m.Season < 0 || m.Episode < 0 || len(m.Audio) > 12 || len(m.Captions) > 30 || len(m.Chapters) > 150 {
		return platform.Bad("Check the title details, rating and age restriction")
	}
	for _, s := range []string{m.Alternate, m.Genre, m.Country, m.Language, m.Folder, m.Collection, m.Series, m.Edition} {
		if len(s) > 1000 {
			return platform.Bad("Shorten the title details")
		}
	}
	if !slices.Contains([]string{"Film", "Series", "Episode", "Documentary", "Home video", "Album", "Extra"}, m.Kind) {
		return platform.Bad("Choose a supported title type")
	}
	last := -1.0
	for _, c := range m.Chapters {
		if c.Seconds <= last || c.Seconds < 0 || len(c.Name) > 180 || strings.TrimSpace(c.Name) == "" {
			return platform.Bad("Add chapter names in time order")
		}
		last = c.Seconds
	}
	return nil
}

func (m CinemaMeta) Attachments() map[string][]string {
	return map[string][]string{"poster": {m.Poster}, "backdrop": {m.Backdrop}, "captions": m.Captions, "audio": m.Audio}
}

type CinemaProgress struct {
	Caption       string `json:"caption,omitempty"`
	CaptionCut    string `json:"captionCut,omitempty"`
	CaptionEdited int64  `json:"captionEdited,omitempty"`

	Timing        map[string]CinemaAlignment `json:"timing,omitempty"`
	SkipMode      string                     `json:"skipMode,omitempty"`
	CaptionOffset float64                    `json:"captionOffset,omitempty"`
	PlaylistOrder map[string]int             `json:"playlistOrder,omitempty"`
	Position      float64                    `json:"position"`
	Duration      float64                    `json:"duration"`
	Watched       bool                       `json:"watched"`
	Favorite      bool                       `json:"favorite"`
	Watchlist     bool                       `json:"watchlist"`
	Rating        int                        `json:"rating"`
	Playlists     []string                   `json:"playlists"`
	PlayedAt      *time.Time                 `json:"playedAt,omitempty"`
}

type CinemaTitle struct {
	Findings *cinemaFindings   `json:"findings,omitempty"`
	ID       string            `json:"id"`
	Owned    bool              `json:"owned"`
	Shared   bool              `json:"shared"`
	Purpose  string            `json:"purpose"`
	Mime     string            `json:"mime"`
	Size     int64             `json:"size"`
	Received int64             `json:"received"`
	Created  time.Time         `json:"created"`
	Version  int               `json:"version"`
	State    string            `json:"state"`
	Checksum string            `json:"checksum,omitempty"`
	Metadata CinemaMeta        `json:"metadata"`
	Progress CinemaProgress    `json:"progress"`
	Tracks   map[string]string `json:"tracks,omitempty"`
	Quality  map[string]string `json:"quality,omitempty"`
	Owner    string            `json:"-"`
}

// The same predicate is applied before returning a title, issuing a ticket,
// updating progress, and reading each authenticated range.
const CinemaWhere = ` o.state<>'checking' AND o.concealed=$2 AND (
 (o.owner=$1 AND (o.age<=$3 OR o.purpose<>'video')) OR
 (NOT $2 AND o.share AND o.purpose='video' AND o.state='ready' AND o.age<=$3 AND EXISTS(SELECT FROM members WHERE id=o.owner AND active)))`

const CinemaSelect = `SELECT o.id,o.owner,o.share,o.purpose,o.media_type,o.bytes,o.received,o.created,o.version,o.state,o.checksum,o.metadata,p.details FROM cinema_objects o
 LEFT JOIN cinema_personal p ON p.object_id=o.id AND p.member=$1 WHERE ` + CinemaWhere

func CinemaRead(row interface{ Scan(...any) error }, a CinemaActor) (CinemaTitle, error) {
	var x CinemaTitle
	var raw, details []byte
	err := row.Scan(&x.ID, &x.Owner, &x.Shared, &x.Purpose, &x.Mime, &x.Size, &x.Received, &x.Created, &x.Version, &x.State, &x.Checksum, &raw, &details)
	if err != nil {
		return x, err
	}
	// The opaque token binds a preference to one member, mode and exact
	// source. Metadata edits never turn an offset into a different cut.
	cut := ""
	if x.Purpose == "video" && x.State == "ready" {
		cut = platform.Digest(fmt.Sprintf("cinema-captions/v1/%s/%t/%s/%s/%d", a.ID, a.Hidden(), x.ID, x.Checksum, x.Size))
	}
	x.Owned = x.Owner == a.ID
	if !x.Owned {
		x.Checksum = ""
	}
	raw, err = CinemaCrypt(x.Owner, a.Hidden(), "metadata/"+x.ID, raw, false)
	if err != nil {
		return x, err
	}
	if err = json.Unmarshal(raw, &x.Metadata); err != nil {
		return x, err
	}
	if len(details) > 0 {
		raw, err = CinemaCrypt(a.ID, a.Hidden(), "progress/"+x.ID, details, false)
		if err != nil {
			return x, err
		}
		err = json.Unmarshal(raw, &x.Progress)
	}
	if cut != "" {
		if x.Progress.CaptionCut != "" && x.Progress.CaptionCut != cut {
			x.Progress.Caption, x.Progress.CaptionOffset, x.Progress.CaptionEdited, x.Progress.Timing = "", 0, 0, nil
		}
		x.Progress.CaptionCut = cut
	}
	return x, err
}

func CinemaOne(ctx context.Context, tx *sql.Tx, a CinemaActor, id string, lock bool) (CinemaTitle, error) {
	q := CinemaSelect + " AND o.id=$4"
	if lock {
		q += " FOR UPDATE OF o"
	}
	return CinemaRead(tx.QueryRowContext(ctx, q, a.ID, a.Hidden(), a.Age, id), a)
}

func CinemaMetaBytes(a CinemaActor, id string, m CinemaMeta) ([]byte, error) {
	if err := m.validate(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return CinemaCrypt(a.ID, a.Hidden(), "metadata/"+id, raw, true)
}

func CinemaStoreProgress(ctx context.Context, tx *sql.Tx, a CinemaActor, id string, p CinemaProgress) error {
	if len(p.Timing) > 30 || !slices.Contains([]string{"", "ask", "auto", "off"}, p.SkipMode) {
		return platform.Bad("Check playback preferences")
	}
	for k, t := range p.Timing {
		if k == "" || len(k) > 160 || math.Abs(t.Rate) > .05 || math.Abs(t.Offset) > 60 {
			return platform.Bad("Check subtitle alignment")
		}
	}
	if math.Abs(p.CaptionOffset) > 60 || p.Position < 0 || p.Duration < 0 || p.Duration > 864000 || p.Position > p.Duration || p.Rating < 0 || p.Rating > 5 || len(p.Playlists) > 100 || math.IsNaN(p.Position) {
		return platform.Bad("Check playback position or rating")
	}
	for label, index := range p.PlaylistOrder {
		if !slices.Contains(p.Playlists, label) || index < 1 || index > 5000 {
			delete(p.PlaylistOrder, label)
		}
	}
	for _, label := range p.Playlists {
		if strings.TrimSpace(label) == "" || utf8.RuneCountInString(label) > 100 {
			return platform.Bad("Check playlist names")
		}
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	data, err := CinemaCrypt(a.ID, a.Hidden(), "progress/"+id, raw, true)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO cinema_personal(member,object_id,details) VALUES($1,$2,$3) ON CONFLICT(member,object_id) DO UPDATE SET details=excluded.details,touched=now()`, a.ID, id, data)
	return err
}

func CinemaClear(ctx context.Context, tx *sql.Tx, a CinemaActor) error {
	if !a.Hidden() {
		if _, err := tx.ExecContext(ctx, "DELETE FROM cinema_play_intervals WHERE member=$1", a.ID); err != nil {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT p.object_id,p.details FROM cinema_personal p JOIN cinema_objects o ON o.id=p.object_id WHERE p.member=$1 AND o.concealed=$2 ORDER BY p.object_id FOR UPDATE OF p`, a.ID, a.Hidden())
	if err != nil {
		return err
	}
	defer rows.Close()
	history := map[string]CinemaProgress{}
	for rows.Next() {
		var id string
		var data []byte
		if err = rows.Scan(&id, &data); err != nil {
			return err
		}
		raw, err := CinemaCrypt(a.ID, a.Hidden(), "progress/"+id, data, false)
		if err != nil {
			return err
		}
		var p CinemaProgress
		if err = json.Unmarshal(raw, &p); err != nil {
			return err
		}
		p.PlayedAt = nil
		p.Watched = false
		p.Position = 0
		p.Duration = 0
		history[id] = p
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for id, p := range history {
		if err = CinemaStoreProgress(ctx, tx, a, id, p); err != nil {
			return err
		}
	}
	return nil
}

// Subtitle preferences are separate from playback heartbeats. A delayed
// device edit must never claim the output or roll back the playhead.
func MergeCinemaCaption(x CinemaTitle, edit CinemaProgress, now time.Time) (CinemaProgress, error) {
	p := x.Progress
	if x.State != "ready" || x.Purpose != "video" || p.CaptionCut == "" || edit.CaptionCut != p.CaptionCut {
		return p, platform.Problem{Code: 409, Text: "Video changed. Reopen it to adjust subtitles."}
	}
	if edit.CaptionEdited <= 0 || len(edit.Timing) > 30 || (edit.Caption != "off" && !slices.Contains(x.Metadata.Captions, edit.Caption)) {
		return p, platform.Bad("Choose an available subtitle track")
	}
	if edit.CaptionEdited <= p.CaptionEdited {
		return p, nil
	}
	// A bad device clock must not suppress later edits indefinitely.
	p.CaptionEdited = min(edit.CaptionEdited, now.Add(2*time.Minute).UnixMilli())
	p.Caption = edit.Caption
	p.CaptionOffset = 0
	timing := make(map[string]CinemaAlignment)
	for id, t := range p.Timing {
		if slices.Contains(x.Metadata.Captions, id) {
			timing[id] = t
		}
	}
	for id, t := range edit.Timing {
		if !slices.Contains(x.Metadata.Captions, id) || math.Abs(t.Offset) > 60 || math.Abs(t.Rate) > .05 {
			return x.Progress, platform.Bad("Check subtitle timing")
		}
		timing[id] = t
	}
	p.Timing = timing
	return p, nil
}
