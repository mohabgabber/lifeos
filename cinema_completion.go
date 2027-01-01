package main

import (
	"context"
	"os"
	"time"
)

func allSelectedComplete(files []transferFile, indices []int) bool {
	if len(indices) == 0 {
		return false
	}
	for _, i := range indices {
		if i < 0 || i >= len(files) || files[i].Completed != files[i].Length {
			return false
		}
	}
	return true
}

// Transmission's ratio of zero is the primary cutoff. Also stop completed
// jobs on queue transitions and daemon restarts, even with both clients closed.
func (c *transferClient) stopCompleted(ctx context.Context) error {
	var list struct{ Torrents []transferJob }
	err := c.rpc(ctx, "torrent-get", transferArgs{"fields": []string{"hashString", "labels", "status", "metadataPercentComplete", "leftUntilDone", "percentDone", "downloadDir"}}, &list)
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
		return c.rpc(ctx, "torrent-stop", transferArgs{"ids": ids}, nil)
	}
	return nil
}
func watchCinemaCompletion(ctx context.Context) {
	c := transferFor(cinemaActor{member: member{ID: os.Getenv("LIFEOS_TRANSMISSION_MEMBER"), Role: os.Getenv("LIFEOS_TRANSMISSION_ROLE")}, age: 18})
	if c == nil {
		return
	}
	vault := scopedTransfers(cinemaActor{member: member{ID: os.Getenv("LIFEOS_TRANSMISSION_MEMBER"), Role: os.Getenv("LIFEOS_TRANSMISSION_ROLE")}, age: 18, proof: "vault"})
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
