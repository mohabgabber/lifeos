package main

import "encoding/json"

// Fetch only after the member selects a handoff. The playback claim is made
// by the receiving player, so merely viewing Home can never stop another device.
func resumeQueue(a appRequest, id string) (any, error) {
	var source string
	var pos float64
	if a.Protected || a.Restricted {
		return nil, forbidden
	}
	err := a.tx.QueryRowContext(a.ctx, `SELECT h.session_key,coalesce(p.position,-1)
 FROM lifeos_handoff h JOIN sessions s ON s.digest=h.session_key AND s.member=$1 AND s.expires>now()
 LEFT JOIN music_player p ON p.session_key=h.session_key AND p.current_id=$3
 WHERE h.app='music' AND h.session_key<>$2 AND h.changed>now()-interval '7 days' ORDER BY h.changed DESC LIMIT 1`, a.ID, a.Session, id).Scan(&source, &pos)
	if err != nil {
		return nil, missing
	}
	x, e := a.personal("queue", deviceID(source))
	if e != nil {
		return nil, e
	}
	var q musicQueue
	if x.Version == 0 || json.Unmarshal(x.Data, &q) != nil || q.Index < 0 || q.Index >= len(q.IDs) || q.IDs[q.Index] != id {
		return nil, missing
	}
	if e = q.keepPlayable(a); e != nil {
		return nil, e
	}
	if q.Index >= len(q.IDs) || q.IDs[q.Index] != id {
		return nil, missing
	}
	if pos >= 0 {
		q.Position = pos
	}
	return fields{"queue": q}, nil
}
