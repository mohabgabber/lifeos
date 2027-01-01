package model

import (
	"database/sql"
	"errors"
	"lifeos/backend/internal/platform"
	"net/http"
)

var ErrScreenMoved = errors.New("playback moved")

func CanContinue(a CinemaActor) bool {
	return !a.Hidden() && !a.Protected && !a.Restricted && a.Age >= 18 && a.Enabled
}

// The encrypted progress record remains the sole source of playback position.
// This pointer is valid only for a live session with a recent heartbeat.
func ContinueCinema(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	a, err := CinemaMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if !CanContinue(a) {
		return platform.Fields{}, nil
	}
	var item string
	var playing bool
	err = tx.QueryRowContext(ctx, `SELECT c.item,c.playing AND c.changed>now()-interval '45 seconds' AS live
FROM lifeos_playing c JOIN sessions s ON s.digest=c.session_key
JOIN cinema_objects o ON o.id=c.item AND o.purpose='video' AND o.state='ready' AND NOT o.concealed
WHERE c.member=$1 AND s.member=$1 AND s.expires>now() AND c.session_key<>$2
AND c.changed>now()-interval '30 minutes'
ORDER BY live DESC,c.changed DESC LIMIT 1`, a.ID, a.Session).Scan(&item, &playing)
	if errors.Is(err, sql.ErrNoRows) {
		return platform.Fields{}, nil
	}
	if err != nil {
		return nil, err
	}
	x, err := CinemaOne(ctx, tx, a, item, false)
	if errors.Is(err, sql.ErrNoRows) {
		return platform.Fields{}, nil
	}
	if err != nil {
		return nil, err
	}
	if x.Progress.Watched || x.Progress.Position <= 0 {
		return platform.Fields{}, nil
	}
	return platform.Fields{"id": x.ID, "title": x.Metadata.Title, "position": x.Progress.Position, "playing": playing}, nil
}
