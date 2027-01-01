package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"slices"
	"strings"
	"time"
)

func musicListen(a platform.AppRequest, action string, in MusicInput) (any, error) {
	device := platform.DeviceID(a.Session)
	switch action {
	case "queue":
		q := in.Queue
		if q.Index < 0 || q.Index >= max(1, len(q.IDs)) || q.Position < 0 || q.Position > 864000 || !slices.Contains([]string{"off", "one", "all"}, q.Repeat) {
			return nil, platform.Bad("Check the playback queue")
		}
		if err := q.KeepPlayable(a); err != nil {
			return nil, err
		}
		x, err := a.Personal("queue", device)
		if err != nil {
			return nil, err
		}
		var pending bool
		if err = a.Tx.QueryRowContext(a.Ctx, `SELECT EXISTS(SELECT FROM music_player WHERE member=$1 AND session_key=$2 AND pending_handoff AND touched>now()-interval '60 seconds')`, a.ID, a.Session).Scan(&pending); err != nil {
			return nil, err
		}
		if pending {
			return nil, platform.Problem{Code: 409, Text: "A playback handoff is arriving. Try again in a moment."}
		}
		return a.Save(x, q)
	case "settings":
		p := in.Options
		for id := range p.Podcasts {
			if id == "" || len(id) > 160 {
				return nil, platform.Bad("Invalid podcast")
			}
		}
		if len(p.Podcasts) > 1000 || len(p.ShowSpeeds) > 1000 {
			return nil, platform.Bad("Too many speed preferences")
		}
		for id, speed := range p.ShowSpeeds {
			if len(id) > 160 || speed < 0.5 || speed > 3 {
				return nil, platform.Bad("Check the playback speed")
			}
		}
		for _, v := range []string{p.Wifi, p.Mobile, p.Download} {
			if !slices.Contains([]string{"original", "auto", "lossless", "64", "128", "256", "320"}, v) {
				return nil, platform.Bad("Check the quality settings")
			}
		}
		if p.OfflineMB < 0 || p.OfflineMB > 4096 || p.Crossfade < 0 || p.Crossfade > 12 || p.Back < 1 || p.Back > 300 || p.Forward < 1 || p.Forward > 300 {
			return nil, platform.Bad("Check offline storage, transition and skip settings")
		}
		x, err := a.Personal("settings", "default")
		if err != nil {
			return nil, err
		}
		return a.Save(x, p)
	case "devices":
		if in.Connect != nil {
			return ConnectPlayer(a, nil, *in.Connect)
		}
		return musicDevices(a, in)
	case "stop":
		if _, err := a.Tx.ExecContext(a.Ctx, "DELETE FROM music_move WHERE member=$1 AND sender=$2", a.ID, a.Session); err != nil {
			return nil, err
		}
		_, err := a.Tx.ExecContext(a.Ctx, "DELETE FROM music_player WHERE member=$1 AND session_key=$2", a.ID, a.Session)
		return platform.Done, err
	case "history":
		return musicRecap(a, in)
	case "clear":
		if !in.Confirm {
			return nil, platform.Bad("Confirm clearing listening history")
		}
		if in.ID != "" {
			item, err := a.Get(in.ID, false)
			if err != nil {
				return nil, err
			}
			if !slices.Contains([]string{"track", "episode", "station"}, item.Kind) {
				return nil, platform.Missing
			}
		}
		if _, err := a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_handoff WHERE app='music' AND session_key IN (SELECT digest FROM sessions WHERE member=$1)", a.ID); err != nil {
			return nil, err
		}
		if _, err := a.Tx.ExecContext(a.Ctx, "DELETE FROM music_listens WHERE member=$1 AND ($2='' OR item=$2)", a.ID, in.ID); err != nil {
			return nil, err
		}
		rows, e := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.kind='progress' AND ($3='' OR i.parent=$3) FOR UPDATE OF i", a.App, a.ID, in.ID)
		if e != nil {
			return nil, e
		}
		var affected []platform.AppItem
		for rows.Next() {
			x, e := a.ReadItem(rows)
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
			var p musicmodel.MusicPosition
			if err := json.Unmarshal(x.Data, &p); err != nil {
				return nil, err
			}
			p.PlayedAt = ""
			p.Count = 0
			p.Position = 0
			p.Played = false
			if _, err := a.Save(x, p); err != nil {
				return nil, err
			}
		}
		_, err := a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_item WHERE app='music' AND owner=$1 AND kind='queue'", a.ID)
		return platform.Done, err
	}
	item, err := a.Get(in.ID, false)
	if err != nil {
		return nil, err
	}
	if item.Kind != "track" && item.Kind != "episode" && item.Kind != "station" {
		return nil, platform.Missing
	}
	if item.Kind == "station" {
		in.Progress.Position = 0
		in.Progress.Duration = 0
	}
	p := in.Progress
	if p.Position < 0 || p.Duration < 0 || p.Position > 864000 || p.Duration > 864000 || p.Duration > 0 && p.Position > p.Duration+1 {
		return nil, platform.Bad("Check playback time")
	}
	if action == "claim" || action == "handoff" {
		return musicClaim(a, device, action, in)
	}
	x, e := a.Personal("progress", item.ID)
	if e != nil {
		return nil, e
	}
	var current musicmodel.MusicPosition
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
			return nil, platform.Bad("Choose a rating from zero to five")
		}
		current.Rating = p.Rating
	case "add-bookmark", "rename-bookmark", "delete-bookmark", "bookmarks":
		if err = musicmodel.EditMusicBookmarks(&current, p, in.Event); err != nil {
			return nil, err
		}
	case "episode":
		if item.Kind != "episode" {
			return nil, platform.Bad("Choose an episode")
		}
		current.Played, current.Archived, current.Retain = p.Played, p.Archived, p.Retain
		if p.Played {
			current.Position = 0
		}
	case "position", "play", "finish":
		if in.Seconds < 0 || in.Seconds > 120 {
			return nil, platform.Bad("Invalid listening interval")
		}
		res, err := a.Tx.ExecContext(a.Ctx, `UPDATE music_player SET touched=clock_timestamp(),position=$4,pending_handoff=false WHERE member=$1 AND current_id=$2 AND session_key=$3`, a.ID, item.ID, a.Session, p.Position)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return nil, platform.Problem{Code: 409, Text: "Playback moved to another device"}
		}
		opt, err := musicmodel.MusicOptionsOf(a)
		if err != nil {
			return nil, err
		}
		if !opt.History && item.Kind != "episode" {
			return platform.Fields{"saved": false}, nil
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
				if _, err = a.Tx.ExecContext(a.Ctx, "INSERT INTO music_listens(member,item,seconds) VALUES($1,$2,$3)", a.ID, item.ID, in.Seconds); err != nil {
					return nil, err
				}
			}
		}
	default:
		return nil, platform.Bad("Choose a listening action")
	}
	return a.Save(x, current)
}

func musicDevices(a platform.AppRequest, in MusicInput) (any, error) {
	label := strings.TrimSpace(in.Name)
	if label == "" {
		label = "Music player"
	}
	if len(label) > 160 {
		return nil, platform.Bad("Choose a shorter device label")
	}
	_, err := a.Tx.ExecContext(a.Ctx, `INSERT INTO music_devices(session_key,member,device,label,relay) VALUES($1,$2,$3,$4,$5)
  ON CONFLICT(session_key) DO UPDATE SET seen=clock_timestamp(),label=excluded.label,relay=excluded.relay`, a.Session, a.ID, platform.DeviceID(a.Session), label, in.Relay)
	if err != nil {
		return nil, err
	}
	// A cookie identifies a browser session shared by every open tab. Only
	// consume a deliberate remote transfer, once, in a ready receiving tab.
	var transfer string
	if in.Confirm {
		err = a.Tx.QueryRowContext(a.Ctx, `UPDATE music_player SET pending_handoff=false WHERE member=$1 AND session_key=$2 AND pending_handoff AND touched>now()-interval '60 seconds' RETURNING current_id`, a.ID, a.Session).Scan(&transfer)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	var queue *musicmodel.MusicQueue
	if transfer != "" {
		// Consume the destination snapshot once, checking access again in
		// case an item became private between transfer and acceptance.
		record, e := a.Personal("queue", platform.DeviceID(a.Session))
		if e != nil {
			return nil, e
		}
		var q musicmodel.MusicQueue
		if record.Version > 0 && json.Unmarshal(record.Data, &q) == nil && q.Index >= 0 && q.Index < len(q.IDs) && q.IDs[q.Index] == transfer {
			if e = q.KeepPlayable(a); e != nil {
				return nil, e
			}
			if len(q.IDs) > 0 && q.IDs[q.Index] == transfer {
				queue = &q
			}
		}
	}
	result := platform.Fields{}
	if e := receiveMusicRelay(a, in, result); e != nil {
		return nil, e
	}
	rows, err := a.Tx.QueryContext(a.Ctx, `SELECT d.label,d.device,p.current_id,p.position,d.relay FROM music_devices d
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
	devices := []platform.Fields{}
	for rows.Next() {
		var name, id string
		var current sql.NullString
		var pos sql.NullFloat64
		var relay bool
		if err = rows.Scan(&name, &id, &current, &pos, &relay); err != nil {
			return nil, err
		}
		handed := transfer != "" && transfer == current.String && id == platform.DeviceID(a.Session)
		d := platform.Fields{"label": name, "device": id, "current": current.String, "position": pos.Float64, "handoff": handed, "relay": relay}
		if handed && queue != nil {
			d["queue"] = queue
		}
		devices = append(devices, d)
	}
	result["devices"] = devices
	return result, rows.Err()
}

func musicClaim(a platform.AppRequest, device, op string, in MusicInput) (any, error) {
	if _, err := a.Tx.ExecContext(a.Ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,1859))", a.ID); err != nil {
		return nil, err
	}
	var prior, oldDevice string
	err := a.Tx.QueryRowContext(a.Ctx, "SELECT session_key,device FROM music_player WHERE member=$1 AND touched>now()-interval '60 seconds' FOR UPDATE", a.ID).Scan(&prior, &oldDevice)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	session := a.Session
	if op == "handoff" {
		// An explicit handoff of a paused queue may outlive its playback lease.
		// Never displace an active session on a different device.
		if prior != "" && prior != session {
			return nil, platform.Problem{Code: 409, Text: "Another device is playing. Transfer from that device or take over playback first."}
		}
		if (prior == "" && !in.Confirm) || in.Device == device || in.Device == "" {
			return nil, platform.Forbidden
		}
		device = in.Device
		if err = a.Tx.QueryRowContext(a.Ctx, `SELECT d.session_key FROM music_devices d JOIN sessions s ON s.digest=d.session_key AND s.expires>now()
   WHERE d.device=$1 AND d.member=$2 AND d.seen>now()-interval '60 seconds'
   AND (NOT EXISTS(SELECT FROM lifeos_app_lock WHERE member=d.member AND app='music')
    OR EXISTS(SELECT FROM lifeos_app_grant WHERE member=d.member AND app='music' AND session_key=d.session_key AND expires>now()))`, device, a.ID).Scan(&session); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, platform.Problem{Code: 409, Text: "Open Music on the receiving device and try again."}
			}
			return nil, err
		}
		q := in.Queue
		if len(q.IDs) == 0 {
			q = musicmodel.MusicQueue{IDs: []string{in.ID}, Repeat: "off"}
		}
		if q.Index < 0 || q.Index >= len(q.IDs) || q.IDs[q.Index] != in.ID || !slices.Contains([]string{"one", "all", "off"}, q.Repeat) {
			return nil, platform.Bad("Check the active track and queue before transferring")
		}
		q.Position = in.Progress.Position
		if e := q.KeepPlayable(a); e != nil {
			return nil, e
		}
		if len(q.IDs) == 0 || q.IDs[q.Index] != in.ID {
			return nil, platform.Missing
		}
		if in.Relay {
			return offerMusic(a, in, session, q)
		}
		item, e := a.Personal("queue", device)
		if e != nil {
			return nil, e
		}
		if _, e = a.Save(item, q); e != nil {
			return nil, e
		}
	} else if prior != "" && prior != session && !in.Confirm {
		return nil, platform.Problem{Code: 409, Text: "Music is playing on another device. Take over playback?"}
	}
	if _, err = a.Tx.ExecContext(a.Ctx, "DELETE FROM music_move WHERE member=$1", a.ID); err != nil {
		return nil, err
	}
	if prior != "" && prior != session {
		if _, err = a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_file_ticket WHERE app='music' AND session_key=$1", prior); err != nil {
			return nil, err
		}
	}
	_, err = a.Tx.ExecContext(a.Ctx, `INSERT INTO music_player(member,session_key,device,current_id,position,pending_handoff) VALUES($1,$2,$3,$4,$5,$6)
 ON CONFLICT(member) DO UPDATE SET session_key=$2,device=$3,current_id=$4,position=$5,pending_handoff=$6,touched=clock_timestamp()`, a.ID, session, device, in.ID, in.Progress.Position, op == "handoff")
	return platform.Done, err
}

func musicRecap(a platform.AppRequest, in MusicInput) (any, error) {
	year := in.Year
	if year == 0 {
		year = time.Now().Year()
	}
	if year < 1900 || year > 9998 {
		return nil, platform.Bad("Select a year")
	}
	begin := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	rows, err := a.Tx.QueryContext(a.Ctx, `SELECT t.item,sum(t.seconds),max(t.at_time),count(DISTINCT date(t.at_time AT TIME ZONE 'UTC'))
 FROM music_listens t JOIN lifeos_item i ON i.id=t.item AND i.app='music'
 WHERE t.member=$1 AND t.at_time>=$2 AND t.at_time<$3 AND (i.owner=$1 OR i.audience='household')
 GROUP BY t.item ORDER BY sum(t.seconds) DESC`, a.ID, begin, begin.AddDate(1, 0, 0))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lines := []platform.Fields{}
	for rows.Next() {
		var id string
		var seconds float64
		var at time.Time
		var days int
		if err = rows.Scan(&id, &seconds, &at, &days); err != nil {
			return nil, err
		}
		lines = append(lines, platform.Fields{"id": id, "seconds": seconds, "last": at, "days": days})
	}
	return platform.Fields{"year": year, "listens": lines}, rows.Err()
}
