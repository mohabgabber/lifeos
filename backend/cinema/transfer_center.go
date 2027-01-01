package cinema

import (
	"context"
	"database/sql"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	"slices"
)

func (c *TransferClient) CenterAction(ctx context.Context, tx *sql.Tx, a cinemamodel.CinemaActor, in mediamodel.CenterRequest) error {
	if !slices.Contains([]string{"pause", "resume", "first", "verify", "cancel"}, in.Action) {
		return platform.Bad("Unknown torrent action")
	}
	if len(in.ID) != 64 {
		return platform.Missing
	}
	jobs, e := c.jobs(ctx, "", true)
	if e != nil {
		return e
	}
	for _, j := range jobs {
		if j.Collection != in.ID {
			continue
		}
		op := cinemamodel.TransferAction{ID: j.ID, Action: in.Action, Confirm: in.Confirm}
		if in.Action == "resume" {
			full, e := c.jobs(ctx, j.ID, false)
			if e != nil {
				return e
			}
			if len(full) != 1 || full[0].Collection != in.ID {
				return platform.Missing
			}
			for i, w := range full[0].Wanted {
				if w == 1 {
					op.Wanted = append(op.Wanted, i)
				}
			}
			if j.DownLimited {
				op.Download = j.DownLimit
			}
			if j.UpLimited {
				op.Upload = j.UpLimit
			}
		}
		_, e = c.TransferRequest(ctx, tx, a, op)
		return e
	}
	return platform.Missing
}
