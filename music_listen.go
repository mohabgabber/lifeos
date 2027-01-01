package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

func musicOptionsOf(a appRequest) (musicOptions, error) {
	opt := musicOptions{Wifi: "original", Mobile: "auto", Download: "original", History: true, WifiOnly: true, OfflineMB: 256, Back: 15, Forward: 30}
	var id string
	err := a.tx.QueryRowContext(a.ctx, "SELECT id FROM lifeos_item WHERE app='music' AND owner=$1 AND kind='settings'", a.ID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return opt, nil
	}
	if err != nil {
		return opt, err
	}
	x, err := a.get(id, false)
	if err != nil {
		return opt, err
	}
	err = json.Unmarshal(x.Data, &opt)
	return opt, err
}

// The device queue is private and can contain live stations. Drop unavailable
// entries during background saves without shifting playback to another item.
func (q *musicQueue) keepPlayable(a appRequest) error {
	if len(q.IDs) > 5000 || !validOccurrences(*q) {
		return bad("Choose up to 5,000 recordings")
	}
	if len(q.IDs) == 0 {
		q.Position = 0
		return nil
	}
	rows, err := a.tx.QueryContext(a.ctx, `SELECT i.id,i.kind,CASE WHEN i.kind='station' THEN i.payload END
 FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active
 WHERE i.app='music' AND i.id=ANY($2) AND (
  (i.kind IN ('track','episode') AND (i.owner=$1 OR i.audience='household'))
  OR (i.kind='station' AND i.owner=$1 AND NOT $3))`, a.ID, q.IDs, a.Restricted)
	if err != nil {
		return err
	}
	defer rows.Close()
	playable := make(map[string]bool, len(q.IDs))
	for rows.Next() {
		var id, kind string
		var sealed []byte
		if err = rows.Scan(&id, &kind, &sealed); err != nil {
			return err
		}
		if kind != "station" || !radioJobExcluded(a.ID, id, sealed) {
			playable[id] = true
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	current := q.IDs[q.Index]
	before := 0
	kept := q.IDs[:0]
	entries := q.Entries[:0]
	for i, id := range q.IDs {
		if !playable[id] {
			continue
		}
		if i < q.Index {
			before++
		}
		kept = append(kept, id)
		if len(q.Entries) > 0 {
			entries = append(entries, q.Entries[i])
		}
	}
	q.IDs = kept
	q.Entries = entries
	q.Index = min(before, max(0, len(kept)-1))
	if !playable[current] || len(kept) == 0 {
		q.Position = 0
	}
	return nil
}

func musicListen(a appRequest, action string, in musicInput) (any, error) {
	device := deviceID(a.Session)
	switch action {
	case "queue":
		q := in.Queue
		if q.Index < 0 || q.Index >= max(1, len(q.IDs)) || q.Position < 0 || q.Position > 864000 || !slices.Contains([]string{"off", "one", "all"}, q.Repeat) {
			return nil, bad("Check the playback queue")
		}
		if err := q.keepPlayable(a); err != nil {
			return nil, err
		}
		x, err := a.personal("queue", device)
		if err != nil {
			return nil, err
		}
		var pending bool
		if err = a.tx.QueryRowContext(a.ctx, `SELECT EXISTS(SELECT FROM music_player WHERE member=$1 AND session_key=$2 AND pending_handoff AND touched>now()-interval '60 seconds')`, a.ID, a.Session).Scan(&pending); err != nil {
			return nil, err
		}
		if pending {
			return nil, problem{409, "A playback handoff is arriving. Try again in a moment."}
		}
		return a.save(x, q)
	case "settings":
		p := in.Options
		for id := range p.Podcasts {
			if id == "" || len(id) > 160 {
				return nil, bad("Invalid podcast")
			}
		}
		if len(p.Podcasts) > 1000 || len(p.ShowSpeeds) > 1000 {
			return nil, bad("Too many speed preferences")
		}
		for id, speed := range p.ShowSpeeds {
			if len(id) > 160 || speed < 0.5 || speed > 3 {
				return nil, bad("Check the playback speed")
			}
		}
		for _, v := range []string{p.Wifi, p.Mobile, p.Download} {
			if !slices.Contains([]string{"original", "auto", "lossless", "64", "128", "256", "320"}, v) {
				return nil, bad("Check the quality settings")
			}
		}
		if p.OfflineMB < 0 || p.OfflineMB > 4096 || p.Crossfade < 0 || p.Crossfade > 12 || p.Back < 1 || p.Back > 300 || p.Forward < 1 || p.Forward > 300 {
			return nil, bad("Check offline storage, transition and skip settings")
		}
		x, err := a.personal("settings", "default")
		if err != nil {
			return nil, err
		}
		return a.save(x, p)
	case "devices":
		if in.Connect != nil {
			return connectPlayer(a, nil, *in.Connect)
		}
		return musicDevices(a, in)
	case "stop":
		if _, err := a.tx.ExecContext(a.ctx, "DELETE FROM music_move WHERE member=$1 AND sender=$2", a.ID, a.Session); err != nil {
			return nil, err
		}
		_, err := a.tx.ExecContext(a.ctx, "DELETE FROM music_player WHERE member=$1 AND session_key=$2", a.ID, a.Session)
		return done, err
	case "history":
		return musicRecap(a, in)
	case "clear":
		if !in.Confirm {
			return nil, bad("Confirm clearing listening history")
		}
		if in.ID != "" {
			item, err := a.get(in.ID, false)
			if err != nil {
				return nil, err
			}
			if !slices.Contains([]string{"track", "episode", "station"}, item.Kind) {
				return nil, missing
			}
		}
		if _, err := a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_handoff WHERE app='music' AND session_key IN (SELECT digest FROM sessions WHERE member=$1)", a.ID); err != nil {
			return nil, err
		}
		if _, err := a.tx.ExecContext(a.ctx, "DELETE FROM music_listens WHERE member=$1 AND ($2='' OR item=$2)", a.ID, in.ID); err != nil {
			return nil, err
		}
		rows, e := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.owner=$2 AND i.kind='progress' AND ($3='' OR i.parent=$3) FOR UPDATE OF i", a.App, a.ID, in.ID)
		if e != nil {
			return nil, e
		}
		var affected []appItem
		for rows.Next() {
			x, e := a.readItem(rows)
			if e != nil {
				rows.Close()
				return nil, e
			}
			affected = append(affected, x)
		}
		rows.Close()
		if e = rows.Err(); e != nil {
			return nil, e
		}
		for _, x := range affected {
			var p musicPosition
			if err := json.Unmarshal(x.Data, &p); err != nil {
				return nil, err
			}
			p.PlayedAt = ""
			p.Count = 0
			p.Position = 0
			p.Played = false
			if _, err := a.save(x, p); err != nil {
				return nil, err
			}
		}
		_, err := a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_item WHERE app='music' AND owner=$1 AND kind='queue'", a.ID)
		return done, err
	}
	item, err := a.get(in.ID, false)
	if err != nil {
		return nil, err
	}
	if item.Kind != "track" && item.Kind != "episode" && item.Kind != "station" {
		return nil, missing
	}
	if item.Kind == "station" {
		in.Progress.Position = 0
		in.Progress.Duration = 0
	}
	p := in.Progress
	if p.Position < 0 || p.Duration < 0 || p.Position > 864000 || p.Duration > 864000 || p.Duration > 0 && p.Position > p.Duration+1 {
		return nil, bad("Check playback time")
	}
	if action == "claim" || action == "handoff" {
		return musicClaim(a, device, action, in)
	}
	x, e := a.personal("progress", item.ID)
	if e != nil {
		return nil, e
	}
	var current musicPosition
	if x.Version != 0 {
		if err = json.Unmarshal(x.Data, &current); err != nil {
			return nil, err
		}
	}
	switch in.Event {
	case "favorite":
		current.Favorite = p.Favorite
	case "rating":
		if p.Rating < 0 || p.Rating > 5 {
			return nil, bad("Choose a rating from zero to five")
		}
		current.Rating = p.Rating
	case "add-bookmark", "rename-bookmark", "delete-bookmark", "bookmarks":
		if err = editMusicBookmarks(&current, p, in.Event); err != nil {
			return nil, err
		}
	case "episode":
		if item.Kind != "episode" {
			return nil, bad("Choose an episode")
		}
		current.Played, current.Archived, current.Retain = p.Played, p.Archived, p.Retain
		if p.Played {
			current.Position = 0
		}
	case "position", "play", "finish":
		if in.Seconds < 0 || in.Seconds > 120 {
			return nil, bad("Invalid listening interval")
		}
		res, err := a.tx.ExecContext(a.ctx, `UPDATE music_player SET touched=clock_timestamp(),position=$4,pending_handoff=false WHERE member=$1 AND current_id=$2 AND session_key=$3`, a.ID, item.ID, a.Session, p.Position)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return nil, problem{409, "Playback moved to another device"}
		}
		opt, err := musicOptionsOf(a)
		if err != nil {
			return nil, err
		}
		if !opt.History && item.Kind != "episode" {
			return fields{"saved": false}, nil
		}
		current.Position, current.Duration = p.Position, p.Duration
		current.Played = in.Event == "finish"
		if current.Played {
			current.Position = 0
		}
		if opt.History {
			current.PlayedAt = time.Now().UTC().Format(time.RFC3339Nano)
			if in.Event == "play" {
				current.Count++
			}
			if in.Seconds > 0 {
				if _, err = a.tx.ExecContext(a.ctx, "INSERT INTO music_listens(member,item,seconds) VALUES($1,$2,$3)", a.ID, item.ID, in.Seconds); err != nil {
					return nil, err
				}
			}
		}
	default:
		return nil, bad("Choose a listening action")
	}
	return a.save(x, current)
}

func musicDevices(a appRequest, in musicInput) (any, error) {
	label := strings.TrimSpace(in.Name)
	if label == "" {
		label = "Music player"
	}
	if len(label) > 160 {
		return nil, bad("Choose a shorter device label")
	}
	_, err := a.tx.ExecContext(a.ctx, `INSERT INTO music_devices(session_key,member,device,label,relay) VALUES($1,$2,$3,$4,$5)
  ON CONFLICT(session_key) DO UPDATE SET seen=clock_timestamp(),label=excluded.label,relay=excluded.relay`, a.Session, a.ID, deviceID(a.Session), label, in.Relay)
	if err != nil {
		return nil, err
	}
	// A cookie identifies a browser session shared by every open tab. Only
	// consume a deliberate remote transfer, once, in a ready receiving tab.
	var transfer string
	if in.Confirm {
		err = a.tx.QueryRowContext(a.ctx, `UPDATE music_player SET pending_handoff=false WHERE member=$1 AND session_key=$2 AND pending_handoff AND touched>now()-interval '60 seconds' RETURNING current_id`, a.ID, a.Session).Scan(&transfer)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	var queue *musicQueue
	if transfer != "" {
		// Consume the destination snapshot once, checking access again in
		// case an item became private between transfer and acceptance.
		record, e := a.personal("queue", deviceID(a.Session))
		if e != nil {
			return nil, e
		}
		var q musicQueue
		if record.Version > 0 && json.Unmarshal(record.Data, &q) == nil && q.Index >= 0 && q.Index < len(q.IDs) && q.IDs[q.Index] == transfer {
			if e = q.keepPlayable(a); e != nil {
				return nil, e
			}
			if len(q.IDs) > 0 && q.IDs[q.Index] == transfer {
				queue = &q
			}
		}
	}
	result := fields{}
	if e := receiveMusicRelay(a, in, result); e != nil {
		return nil, e
	}
	rows, err := a.tx.QueryContext(a.ctx, `SELECT d.label,d.device,p.current_id,p.position,d.relay FROM music_devices d
 JOIN sessions s ON s.digest=d.session_key AND s.expires>now()
 LEFT JOIN music_player p ON p.session_key=d.session_key AND p.touched>now()-interval '60 seconds'
 WHERE d.member=$1 AND d.seen>now()-interval '60 seconds'
 AND (NOT EXISTS(SELECT FROM lifeos_app_lock WHERE member=d.member AND app='music')
 OR EXISTS(SELECT FROM lifeos_app_grant WHERE member=d.member AND app='music' AND session_key=d.session_key AND expires>now()))
 ORDER BY d.seen DESC`, a.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	devices := []fields{}
	for rows.Next() {
		var name, id string
		var current sql.NullString
		var pos sql.NullFloat64
		var relay bool
		if err = rows.Scan(&name, &id, &current, &pos, &relay); err != nil {
			return nil, err
		}
		handed := transfer != "" && transfer == current.String && id == deviceID(a.Session)
		d := fields{"label": name, "device": id, "current": current.String, "position": pos.Float64, "handoff": handed, "relay": relay}
		if handed && queue != nil {
			d["queue"] = queue
		}
		devices = append(devices, d)
	}
	result["devices"] = devices
	return result, rows.Err()
}
func musicClaim(a appRequest, device, op string, in musicInput) (any, error) {
	if _, err := a.tx.ExecContext(a.ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,1859))", a.ID); err != nil {
		return nil, err
	}
	var prior, oldDevice string
	err := a.tx.QueryRowContext(a.ctx, "SELECT session_key,device FROM music_player WHERE member=$1 AND touched>now()-interval '60 seconds' FOR UPDATE", a.ID).Scan(&prior, &oldDevice)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	session := a.Session
	if op == "handoff" {
		// An explicit handoff of a paused queue may outlive its playback lease.
		// Never displace an active session on a different device.
		if prior != "" && prior != session {
			return nil, problem{409, "Another device is playing. Transfer from that device or take over playback first."}
		}
		if (prior == "" && !in.Confirm) || in.Device == device || in.Device == "" {
			return nil, forbidden
		}
		device = in.Device
		if err = a.tx.QueryRowContext(a.ctx, `SELECT d.session_key FROM music_devices d JOIN sessions s ON s.digest=d.session_key AND s.expires>now()
   WHERE d.device=$1 AND d.member=$2 AND d.seen>now()-interval '60 seconds'
   AND (NOT EXISTS(SELECT FROM lifeos_app_lock WHERE member=d.member AND app='music')
    OR EXISTS(SELECT FROM lifeos_app_grant WHERE member=d.member AND app='music' AND session_key=d.session_key AND expires>now()))`, device, a.ID).Scan(&session); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, problem{409, "Open Music on the receiving device and try again."}
			}
			return nil, err
		}
		q := in.Queue
		if len(q.IDs) == 0 {
			q = musicQueue{IDs: []string{in.ID}, Repeat: "off"}
		}
		if q.Index < 0 || q.Index >= len(q.IDs) || q.IDs[q.Index] != in.ID || !slices.Contains([]string{"one", "all", "off"}, q.Repeat) {
			return nil, bad("Check the active track and queue before transferring")
		}
		q.Position = in.Progress.Position
		if e := q.keepPlayable(a); e != nil {
			return nil, e
		}
		if len(q.IDs) == 0 || q.IDs[q.Index] != in.ID {
			return nil, missing
		}
		if in.Relay {
			return offerMusic(a, in, session, q)
		}
		item, e := a.personal("queue", device)
		if e != nil {
			return nil, e
		}
		if _, e = a.save(item, q); e != nil {
			return nil, e
		}
	} else if prior != "" && prior != session && !in.Confirm {
		return nil, problem{409, "Music is playing on another device. Take over playback?"}
	}
	if _, err = a.tx.ExecContext(a.ctx, "DELETE FROM music_move WHERE member=$1", a.ID); err != nil {
		return nil, err
	}
	if prior != "" && prior != session {
		if _, err = a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_file_ticket WHERE app='music' AND session_key=$1", prior); err != nil {
			return nil, err
		}
	}
	_, err = a.tx.ExecContext(a.ctx, `INSERT INTO music_player(member,session_key,device,current_id,position,pending_handoff) VALUES($1,$2,$3,$4,$5,$6)
 ON CONFLICT(member) DO UPDATE SET session_key=$2,device=$3,current_id=$4,position=$5,pending_handoff=$6,touched=clock_timestamp()`, a.ID, session, device, in.ID, in.Progress.Position, op == "handoff")
	return done, err
}
func musicRecap(a appRequest, in musicInput) (any, error) {
	year := in.Year
	if year == 0 {
		year = time.Now().Year()
	}
	if year < 1900 || year > 9998 {
		return nil, bad("Select a year")
	}
	begin := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	rows, err := a.tx.QueryContext(a.ctx, `SELECT t.item,sum(t.seconds),max(t.at_time),count(DISTINCT date(t.at_time AT TIME ZONE 'UTC'))
 FROM music_listens t JOIN lifeos_item i ON i.id=t.item AND i.app='music'
 WHERE t.member=$1 AND t.at_time>=$2 AND t.at_time<$3 AND (i.owner=$1 OR i.audience='household')
 GROUP BY t.item ORDER BY sum(t.seconds) DESC`, a.ID, begin, begin.AddDate(1, 0, 0))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lines := []fields{}
	for rows.Next() {
		var id string
		var seconds float64
		var at time.Time
		var days int
		if err = rows.Scan(&id, &seconds, &at, &days); err != nil {
			return nil, err
		}
		lines = append(lines, fields{"id": id, "seconds": seconds, "last": at, "days": days})
	}
	return fields{"year": year, "listens": lines}, rows.Err()
}

// apply one operation to the locked per-member progress row. A lost response
// followed by an offline retry must never recreate a deleted identity.
func editMusicBookmarks(current *musicPosition, p musicPosition, event string) error {
	switch event {
	case "add-bookmark", "rename-bookmark", "delete-bookmark":
		if len(p.Bookmarks) != 1 || !checkTimes(p.Bookmarks, 1) || len(p.Bookmarks[0].ID) > 80 {
			return bad("Check bookmark")
		}
		edit := p.Bookmarks[0]
		i := slices.IndexFunc(current.Bookmarks, func(n musicNote) bool {
			if edit.ID != "" {
				return n.ID == edit.ID
			}
			return n.ID == "" && n.At == edit.At
		})
		switch event {
		case "add-bookmark":
			if i < 0 && edit.ID != "" && !slices.Contains(current.DeletedBookmarks, edit.ID) {
				if len(current.Bookmarks) >= 1000 {
					return bad("Bookmark limit reached")
				}
				current.Bookmarks = append(current.Bookmarks, edit)
				slices.SortStableFunc(current.Bookmarks, func(a, b musicNote) int {
					if a.At < b.At {
						return -1
					}
					if a.At > b.At {
						return 1
					}
					return 0
				})
			}
		case "rename-bookmark":
			if i >= 0 {
				current.Bookmarks[i].Text = edit.Text
			}
		case "delete-bookmark":
			if i >= 0 {
				if edit.ID != "" {
					current.DeletedBookmarks = append(current.DeletedBookmarks, edit.ID)
				}
				current.Bookmarks = slices.Delete(current.Bookmarks, i, i+1)
			}
		}
	case "bookmarks":
		if !checkTimes(p.Bookmarks, 1000) {
			return bad("Check bookmark names and time order")
		}
		// Legacy clients submit a full selection. Discard previously removed
		// identities and retain deletion markers when they omit an existing ID.
		removed := map[string]bool{}
		for _, id := range current.DeletedBookmarks {
			removed[id] = true
		}
		retained := map[string]bool{}
		for _, n := range p.Bookmarks {
			if len(n.ID) > 80 || (n.ID != "" && retained[n.ID]) {
				return bad("Invalid bookmark identity")
			}
			retained[n.ID] = true
		}
		for _, note := range current.Bookmarks {
			if note.ID != "" && !retained[note.ID] && !removed[note.ID] {
				current.DeletedBookmarks = append(current.DeletedBookmarks, note.ID)
				removed[note.ID] = true
			}
		}
		current.Bookmarks = slices.DeleteFunc(p.Bookmarks, func(note musicNote) bool { return removed[note.ID] })

	}
	return nil
}
