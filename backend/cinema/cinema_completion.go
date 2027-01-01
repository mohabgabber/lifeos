package cinema

import (
	"context"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	"os"
	"time"
)

// Transmission's ratio of zero is the primary cutoff. Also stop completed
// jobs on queue transitions and daemon restarts, even with both clients closed.
func (c *TransferClient) stopCompleted(ctx context.Context) error {
	var list struct{ Torrents []cinemamodel.TransferJob }
	err := c.rpc(ctx, "torrent-get", cinemamodel.TransferArgs{"fields": []string{"hashString", "labels", "status", "metadataPercentComplete", "leftUntilDone", "percentDone", "downloadDir"}}, &list)
	if err != nil {
		return err
	}
	ids := []string{}
	for _, j := range list.Torrents {
		if !c.owns(j) {
			continue
		}
		if j.Status == 5 || j.Status == 6 || j.Status == 4 && j.Metadata == 1 && j.Remaining == 0 && j.Percent == 1 {
			ids = append(ids, j.ID)
		}
	}
	if len(ids) > 0 {
		return c.rpc(ctx, "torrent-stop", cinemamodel.TransferArgs{"ids": ids}, nil)
	}
	return nil
}

func WatchCinemaCompletion(ctx context.Context) {
	c := TransferFor(cinemamodel.CinemaActor{Member: platform.Member{ID: os.Getenv("LIFEOS_TRANSMISSION_MEMBER"), Role: os.Getenv("LIFEOS_TRANSMISSION_ROLE")}, Age: 18})
	if c == nil {
		return
	}
	vault := scopedTransfers(cinemamodel.CinemaActor{Member: platform.Member{ID: os.Getenv("LIFEOS_TRANSMISSION_MEMBER"), Role: os.Getenv("LIFEOS_TRANSMISSION_ROLE")}, Age: 18, Proof: "vault"})
	for {
		if vault != nil {
			_ = vault.stopCompleted(ctx)
		}
		delay := 3 * time.Second
		if c.stopCompleted(ctx) != nil {
			delay = 30 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
