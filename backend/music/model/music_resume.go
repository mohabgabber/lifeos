package model

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
)

// Fetch only after the member selects a handoff. The playback claim is made
// by the receiving player, so merely viewing Home can never stop another device.
func ResumeQueue(a platform.AppRequest, id string) (any, error) {
	var source string
	var pos float64
	if a.Protected || a.Restricted {
		return nil, platform.Forbidden
	}
	err := a.Tx.QueryRowContext(a.Ctx, `SELECT h.session_key,coalesce(p.position,-1)
 FROM lifeos_handoff h JOIN sessions s ON s.digest=h.session_key AND s.member=$1 AND s.expires>now()
 LEFT JOIN music_player p ON p.session_key=h.session_key AND p.current_id=$3
 WHERE h.app='music' AND h.session_key<>$2 AND h.changed>now()-interval '7 days' ORDER BY h.changed DESC LIMIT 1`, a.ID, a.Session, id).Scan(&source, &pos)
	if err != nil {
		return nil, platform.Missing
	}
	x, e := a.Personal("queue", platform.DeviceID(source))
	if e != nil {
		return nil, e
	}
	var q MusicQueue
	if x.Version == 0 || json.Unmarshal(x.Data, &q) != nil || q.Index < 0 || q.Index >= len(q.IDs) || q.IDs[q.Index] != id {
		return nil, platform.Missing
	}
	if e = q.KeepPlayable(a); e != nil {
		return nil, e
	}
	if q.Index >= len(q.IDs) || q.IDs[q.Index] != id {
		return nil, platform.Missing
	}
	if pos >= 0 {
		q.Position = pos
	}
	return platform.Fields{"queue": q}, nil
}
