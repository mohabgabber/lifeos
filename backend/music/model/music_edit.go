package model

import (
	"lifeos/backend/internal/platform"
	"strings"
)

func CheckTimes(notes []MusicNote, max int) bool {
	if len(notes) > max {
		return false
	}
	previous := -1.0
	for _, n := range notes {
		if n.At < 0 || n.At < previous || n.At > 864000 || strings.TrimSpace(n.Text) == "" || len(n.Text) > 8000 {
			return false
		}
		previous = n.At
	}
	return true
}

func PlaylistIDs(a platform.AppRequest, ids []string, shared bool) error {
	if len(ids) > 5000 {
		return platform.Bad("Choose up to 5,000 recordings")
	}
	var valid bool
	if err := a.Tx.QueryRowContext(a.Ctx, `SELECT NOT EXISTS(
  SELECT FROM unnest($2::text[]) AS t(id)
  WHERE NOT EXISTS(SELECT FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active
    WHERE i.app='music' AND i.kind IN ('track','episode') AND i.id=t.id
    AND ((NOT $3 AND i.owner=$1) OR i.audience='household')))`, a.ID, ids, shared).Scan(&valid); err != nil {
		return err
	}
	if !valid {
		return platform.Bad("One or more tracks are unavailable for this playlist.")
	}
	return nil
}
