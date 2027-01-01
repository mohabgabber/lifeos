package cinema

import (
	"context"
	"database/sql"
	"errors"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
)

func moveScreen(ctx context.Context, tx *sql.Tx, a cinemamodel.CinemaActor, in CinemaInput) (bool, error) {
	if !cinemamodel.CanContinue(a) || !in.Playing || in.Operation == "" {
		return false, nil
	}
	if in.Operation != "start" && in.Operation != "watch" && in.Operation != "pause" {
		return false, platform.Bad("Invalid playback update")
	}
	// Only an explicit start may take over. A late write from a paused device
	// cannot overwrite progress on the device now playing this title.
	var session string
	err := tx.QueryRowContext(ctx, `INSERT INTO lifeos_playing AS c(member,item,session_key,playing) VALUES($1,$2,$3,$4)
 ON CONFLICT(member,item) DO UPDATE SET session_key=$3,playing=$4,changed=now()
 WHERE c.session_key=$3 OR $5 OR c.changed<now()-interval '6 hours' RETURNING session_key`, a.ID, in.ID, a.Session, in.Operation != "pause" && !in.Progress.Watched, in.Operation == "start").Scan(&session)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err == nil && in.Operation == "start" {
		_, err = tx.ExecContext(ctx, "DELETE FROM lifeos_playing WHERE member=$1 AND item<>$2 AND (session_key=$3 OR changed<now()-interval '6 hours')", a.ID, in.ID, a.Session)
	}
	return false, err
}
