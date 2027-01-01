package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
)

var errScreenMoved = errors.New("playback moved")

func canContinue(a cinemaActor) bool {
	return !a.hidden() && !a.protected && !a.Restricted && a.age >= 18 && a.enabled
}

// The encrypted progress record remains the sole source of playback position.
// This pointer is valid only for a live session with a recent heartbeat.
func (s *server) continueCinema(w http.ResponseWriter, r *http.Request) (any, error) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	a, err := cinemaMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if !canContinue(a) {
		return fields{}, nil
	}
	var item string
	var playing bool
	err = tx.QueryRowContext(ctx, `SELECT c.item,c.playing AND c.changed>now()-interval '45 seconds' AS live
FROM lifeos_playing c JOIN sessions s ON s.digest=c.session_key
JOIN cinema_objects o ON o.id=c.item AND o.purpose='video' AND o.state='ready' AND NOT o.concealed
WHERE c.member=$1 AND s.member=$1 AND s.expires>now() AND c.session_key<>$2
AND c.changed>now()-interval '30 minutes'
ORDER BY live DESC,c.changed DESC LIMIT 1`, a.ID, a.session).Scan(&item, &playing)
	if errors.Is(err, sql.ErrNoRows) {
		return fields{}, nil
	}
	if err != nil {
		return nil, err
	}
	x, err := cinemaOne(ctx, tx, a, item, false)
	if errors.Is(err, sql.ErrNoRows) {
		return fields{}, nil
	}
	if err != nil {
		return nil, err
	}
	if x.Progress.Watched || x.Progress.Position <= 0 {
		return fields{}, nil
	}
	return fields{"id": x.ID, "title": x.Metadata.Title, "position": x.Progress.Position, "playing": playing}, nil
}

func moveScreen(ctx context.Context, tx *sql.Tx, a cinemaActor, in cinemaInput) (bool, error) {
	if !canContinue(a) || !in.Playing || in.Operation == "" {
		return false, nil
	}
	if in.Operation != "start" && in.Operation != "watch" && in.Operation != "pause" {
		return false, bad("Invalid playback update")
	}
	// Only an explicit start may take over. A late write from a paused device
	// cannot overwrite progress on the device now playing this title.
	var session string
	err := tx.QueryRowContext(ctx, `INSERT INTO lifeos_playing AS c(member,item,session_key,playing) VALUES($1,$2,$3,$4)
 ON CONFLICT(member,item) DO UPDATE SET session_key=$3,playing=$4,changed=now()
 WHERE c.session_key=$3 OR $5 OR c.changed<now()-interval '6 hours' RETURNING session_key`, a.ID, in.ID, a.session, in.Operation != "pause" && !in.Progress.Watched, in.Operation == "start").Scan(&session)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err == nil && in.Operation == "start" {
		_, err = tx.ExecContext(ctx, "DELETE FROM lifeos_playing WHERE member=$1 AND item<>$2 AND (session_key=$3 OR changed<now()-interval '6 hours')", a.ID, in.ID, a.session)
	}
	return false, err
}
