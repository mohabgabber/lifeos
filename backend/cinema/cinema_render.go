package cinema

import (
	"context"
	"database/sql"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	"strings"
)

func cinemaRender(ctx context.Context, tx *sql.Tx, a cinemamodel.CinemaActor, in CinemaInput) (any, error) {
	x, err := cinemamodel.CinemaOne(ctx, tx, a, in.ID, in.Quality != "status")
	if err != nil {
		return nil, err
	}
	if !x.Owned || a.Restricted || x.Purpose != "video" || x.State != "ready" {
		return nil, platform.Missing
	}
	if in.Quality == "status" {
		items := []cinemamodel.CinemaTitle{x}
		if err = cinemamodel.CinemaQualities(ctx, tx, items); err != nil {
			return nil, err
		}
		return platform.Fields{"quality": items[0].Quality}, nil
	}
	if in.Quality == "discard" && in.Confirm {
		_, err = tx.ExecContext(ctx, "DELETE FROM cinema_renders WHERE object_id=$1", in.ID)
		return platform.Done, err
	}
	if !cinemamodel.CinemaWorkerEnabled() {
		return nil, platform.Problem{Code: 503, Text: "A private media worker is not configured"}
	}
	if x.Size > 1536<<20 {
		return nil, platform.Problem{Code: 413, Text: "Worker source limit is 1.5 GB. Direct streaming remains available."}
	}
	profiles := []string{"copy"}
	if in.Quality == "adaptive" {
		profiles = []string{"360p", "720p"}
	} else if _, ok := cinemamodel.CinemaBandwidth[in.Quality]; ok {
		profiles = []string{in.Quality}
	} else if in.Quality != "copy" {
		return nil, platform.Bad("Choose a playback quality")
	}
	ticket, err := cinemaTicket(ctx, tx, a, CinemaInput{ID: x.ID})
	if err != nil {
		return nil, err
	}
	token := platform.Digest(strings.TrimPrefix(ticket.(map[string]any)["path"].(string), cinemamodel.CinemaRoot+"play/"))
	for _, profile := range profiles {
		if _, err = tx.ExecContext(ctx, "DELETE FROM cinema_renders WHERE object_id=$1 AND profile=$2 AND state='failed'", x.ID, profile); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO cinema_renders(id,object_id,profile,state,ticket,session_key)
   VALUES($1,$2,$3,'queued',$4,$5) ON CONFLICT(object_id,profile) DO NOTHING`, platform.RandomID(), x.ID, profile, token, a.Session); err != nil {
			return nil, err
		}
	}
	return platform.Done, nil
}
