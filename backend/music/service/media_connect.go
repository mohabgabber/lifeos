package service

import (
	"golang.org/x/net/websocket"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
)

func MediaEvents(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	app := "music"
	if r.URL.Path == cinemamodel.CinemaRoot+"events" {
		app = "cinema"
	}
	origin := r.Header.Get("Origin")
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || r.Header.Get("Sec-WebSocket-Version") != "13" ||
		!strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || (origin != "" && origin != s.Origin) ||
		r.Header.Get("Sec-Fetch-Site") == "cross-site" || r.URL.RawQuery != "" {
		return nil, platform.Forbidden
	}
	var member, session string
	allowed := func() error {
		ctx := r.Context()
		tx, err := s.Db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		var id, key string
		if app == "cinema" {
			a, e := cinemamodel.CinemaMember(ctx, tx, r)
			if e != nil {
				return e
			}
			if !cinemamodel.CanContinue(a) {
				return platform.Forbidden
			}
			id, key = a.ID, a.Session
		} else {
			a, e := s.AppSession(ctx, tx, r, app)
			if e != nil {
				return e
			}
			if e = a.Check(); e != nil {
				return e
			}
			id, key = a.ID, a.Session
		}
		if member != "" && (id != member || session != key) {
			return platform.Forbidden
		}
		member, session = id, key
		return tx.Commit()
	}
	if err := allowed(); err != nil {
		return nil, err
	}
	srv := websocket.Server{Handler: func(ws *websocket.Conn) {
		h := musicmodel.HubFor(musicmodel.RelayKey(app + "/" + member))
		unsubscribe := musicmodel.SubscribeRelay(s.Db)
		defer unsubscribe()
		device := platform.DeviceID(session)
		wake := make(chan struct{}, 1)
		h.Mu.Lock()
		count := 0
		for _, peer := range h.Watchers {
			if peer == device {
				count++
			}
		}
		if count >= 2 {
			h.Mu.Unlock()
			return
		}
		h.Watchers[wake] = device
		h.Mu.Unlock()
		defer func() { h.Mu.Lock(); delete(h.Watchers, wake); h.Mu.Unlock() }()
		ws.MaxPayloadBytes = 64
		done := make(chan struct{})
		go func() {
			defer close(done)
			// Notifications only. Reject application payloads on this connection.
			var b []byte
			_ = websocket.Message.Receive(ws, &b)
		}()
		heartbeat := time.NewTicker(15 * time.Second)
		defer heartbeat.Stop()
		for {
			msg := "ping"
			select {
			case <-r.Context().Done():
				return
			case <-done:
				return
			case <-heartbeat.C:
			case <-wake:
				msg = "changed"
			}
			if allowed() != nil {
				return
			}
			_ = ws.SetWriteDeadline(time.Now().Add(4 * time.Second))
			if websocket.Message.Send(ws, msg) != nil {
				return
			}
			_ = ws.SetWriteDeadline(time.Time{})
		}
	}}
	srv.ServeHTTP(w, r)
	return nil, nil
}

func checkConnectedMedia(a platform.AppRequest, c *cinemamodel.CinemaActor, state musicmodel.ConnectState) error {
	if !state.Valid() {
		return platform.Bad("Invalid player state")
	}
	q := state.Queue
	if c != nil {
		if !cinemamodel.CanContinue(*c) || len(q.IDs) > 1000 {
			return platform.Forbidden
		}
		var ok bool
		err := a.Tx.QueryRowContext(a.Ctx, `SELECT NOT EXISTS(SELECT FROM unnest($4::text[]) AS requested(id) WHERE NOT EXISTS (SELECT FROM cinema_objects o WHERE `+cinemamodel.CinemaWhere+` AND o.id=requested.id AND o.purpose='video' AND o.state='ready'))`, a.ID, false, c.Age, q.IDs).Scan(&ok)
		if err != nil {
			return err
		}
		if !ok {
			return platform.Missing
		}
		return nil
	}
	q.IDs = slices.Clone(q.IDs)
	q.Entries = slices.Clone(q.Entries)
	if err := q.KeepPlayable(a); err != nil {
		return err
	}
	if len(q.IDs) != len(state.Queue.IDs) {
		return platform.Missing
	}
	return nil
}

// Each member has an independent lock. Avoid holding a global mutex across
// database work, including grant checks and media authorization.
func ConnectPlayer(a platform.AppRequest, c *cinemamodel.CinemaActor, in musicmodel.ConnectInput) (any, error) {
	if len(in.Name) > 100 || len(in.Ack) > 100 || len(in.Nonce) > 100 {
		return nil, platform.Bad("Invalid device")
	}
	if _, err := a.Tx.ExecContext(a.Ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,1859))", a.ID); err != nil {
		return nil, err
	}
	h, err := musicmodel.ReadRelay(a)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	device := platform.DeviceID(a.Session)
	_, knownDevice := h.Devices[device]
	previous, prevSession, prevRevision := h.State, h.Session, h.QueueRevision
	expected := previous.Queue.Position
	if previous.Playing && !previous.Live {
		expected += now.Sub(h.Touched).Seconds() * previous.Speed
	}
	changed := func() bool {
		current := h.State
		return !knownDevice || in.Action != "poll" || in.Ack != "" || prevSession != h.Session || prevRevision != h.QueueRevision ||
			current.Playing != previous.Playing || current.Volume != previous.Volume || current.Speed != previous.Speed ||
			current.Deadline != previous.Deadline || current.Episodes != previous.Episodes || math.Abs(current.Queue.Position-expected) > 1.25
	}
	valid := map[string]bool{}
	rows, err := a.Tx.QueryContext(a.Ctx, `SELECT s.digest FROM sessions s WHERE s.member=$1 AND s.expires>clock_timestamp()
 AND (NOT EXISTS(SELECT FROM lifeos_app_lock WHERE member=$1 AND app=$2) OR EXISTS(SELECT FROM lifeos_app_grant WHERE session_key=s.digest AND member=$1 AND app=$2 AND expires>clock_timestamp()))`, a.ID, a.App)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		valid[platform.DeviceID(id)] = true
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if !valid[device] {
		return nil, platform.Forbidden
	}
	for id, d := range h.Devices {
		settling := h.Move != nil && (h.Move.To == id || h.Move.From == id) && now.Before(h.Move.Until)
		if !valid[id] || !settling && now.Sub(d.Seen) > 12*time.Second {
			delete(h.Devices, id)
		}
	}
	if h.Owner != "" {
		_, ok := h.Devices[h.Owner]
		if !ok || now.Sub(h.Touched) > 30*time.Second {
			h.Reset()
		} else if err = checkConnectedMedia(a, c, h.State); err != nil {
			h.Reset()
		}
	}
	h.Devices[device] = musicmodel.ConnectedDevice{Label: in.Name, Seen: now}
	if in.Compact {
		if err = h.Expand(in, device); err != nil {
			return nil, err
		}
	} else if in.State != nil {
		if err = checkConnectedMedia(a, c, *in.State); err != nil {
			return nil, err
		}
	}
	if m := h.Move; m != nil && (now.After(m.Until) || !valid[m.From] || !valid[m.To]) {
		h.Receipts[m.Nonce] = "expired"
		h.Move = nil
	}
	if in.Ack != "" && h.Owner == device && len(h.Commands) > 0 && h.Commands[0].Nonce == in.Ack {
		status := "applied"
		if in.Failure {
			status = "failed"
		}
		h.Receipts[in.Ack] = status
		h.Commands = h.Commands[1:]
	}
	switch in.Action {
	case "withdraw":
		if h.Owner == device && (in.Session == "" || in.Session == h.Session) {
			h.Reset()
		}
		if h.Owner != device {
			delete(h.Devices, device)
		}
	case "poll", "":
		if in.State != nil && (h.Owner == "" || h.Owner == device) && (h.Move == nil || h.Move.Stage == "prepare" || h.Move.Stage == "release") {
			if c == nil {
				var ok bool
				err = a.Tx.QueryRowContext(a.Ctx, "SELECT EXISTS(SELECT FROM music_player WHERE member=$1 AND session_key=$2 AND current_id=$3)", a.ID, a.Session, in.State.Item()).Scan(&ok)
				if err != nil {
					return nil, err
				}
				if !ok {
					return nil, platform.Problem{Code: 409, Text: "Playback moved. Reconnect to the active device."}
				}
			}
			h.Publish(device, *in.State, now)
		}
	case "confirmed", "stopped":
		if err = h.Settle(device, in, now); err != nil {
			return nil, err
		}
	case "ready", "released", "accepted", "decline", "recover":
		m := h.Move
		if m == nil || m.Nonce != in.Nonce || (device != m.To && device != m.From) {
			return nil, platform.Problem{Code: 409, Text: "Transfer expired. Retry from the source."}
		}
		switch {
		case in.Action == "decline" && m.Stage != "verify" && m.Stage != "recover":
			h.Receipts[m.Nonce] = "failed"
			h.Move = nil
		case device == m.To && in.Action == "ready" && m.Stage == "prepare":
			m.Stage = "release"
			m.Until = now.Add(8 * time.Second)
		case device == m.From && in.Action == "released" && m.Stage == "release" && in.State != nil && in.State.Item() == h.Item && in.State.Occurrence() == h.Occurrence:
			m.Stage = "commit"
			m.Snapshot = *in.State
			m.Until = now.Add(8 * time.Second)
		case device == m.To && in.Action == "accepted" && m.Stage == "commit":
			if c == nil {
				var ok bool
				if err = a.Tx.QueryRowContext(a.Ctx, "SELECT EXISTS(SELECT FROM music_player WHERE member=$1 AND device=$2 AND current_id=$3)", a.ID, m.From, h.Item).Scan(&ok); err != nil {
					return nil, err
				}
				if !ok {
					return nil, platform.Problem{Code: 409, Text: "The original player changed."}
				}
				if _, err = musicClaim(a, device, "claim", MusicInput{ID: h.Item, Confirm: true, Progress: musicmodel.MusicPosition{Position: m.Snapshot.Queue.Position}}); err != nil {
					return nil, err
				}
			}
			h.Accept(m, now, in.Verify)
		case in.Action == "recover" && m.Stage == "recover" && h.Owner == m.To && device == m.From && in.Session == h.Session &&
			in.State != nil && !in.State.Playing && in.State.Item() == h.Item && in.State.Occurrence() == h.Occurrence &&
			slices.Equal(in.State.Queue.IDs, m.Snapshot.Queue.IDs) && slices.Equal(in.State.Queue.Entries, m.Snapshot.Queue.Entries):
			if c == nil {
				var ok bool
				if err = a.Tx.QueryRowContext(a.Ctx, "SELECT EXISTS(SELECT FROM music_player WHERE member=$1 AND device=$2 AND current_id=$3)", a.ID, m.To, h.Item).Scan(&ok); err != nil {
					return nil, err
				}
				if !ok {
					return nil, platform.Problem{Code: 409, Text: "Playback changed on another device."}
				}
				if _, err = musicClaim(a, device, "claim", MusicInput{ID: h.Item, Confirm: true, Progress: musicmodel.MusicPosition{Position: m.Snapshot.Queue.Position}}); err != nil {
					return nil, err
				}
			}
			h.Move = nil
			h.Receipts[m.Nonce] = "failed"
			h.Publish(device, *in.State, now)
		default:
			return nil, platform.Problem{Code: 409, Text: "Transfer changed. Retry from the original player."}
		}
	default:
		if !slices.Contains(h.Capabilities(c != nil), in.Action) {
			return nil, platform.Bad("This device does not support that control.")
		}
		if err = h.Enqueue(in, device, now); err != nil {
			return nil, err
		}
	}
	peers := []platform.Fields{}
	for id, d := range h.Devices {
		peers = append(peers, platform.Fields{"device": id, "label": d.Label, "available": now.Sub(d.Seen) < 6*time.Second})
	}
	out := platform.Fields{"device": device, "devices": peers, "session": h.Session, "owner": h.Owner, "item": h.Item, "occurrence": h.Occurrence, "revision": h.Revision, "queueRevision": h.QueueRevision, "status": h.Receipts[in.Nonce]}
	if h.Owner != "" {
		out["label"] = h.Devices[h.Owner].Label
		out["capabilities"] = h.Capabilities(c != nil)
		state := h.State
		if in.Action == "poll" && in.Session == h.Session && in.Revision == h.QueueRevision {
			state.Queue.IDs = nil
			state.Queue.Entries = nil
			out["compact"] = true
		}
		out["state"] = state
		out["ageMs"] = now.Sub(h.Touched).Milliseconds()
	}
	for len(h.Commands) > 0 && (now.After(h.Commands[0].Expires) || !valid[h.Commands[0].Sender]) {
		h.Receipts[h.Commands[0].Nonce] = "expired"
		h.Commands = h.Commands[1:]
	}
	for len(h.Commands) > 0 && (h.Commands[0].Action == "play" || h.Commands[0].Action == "queue") && h.Commands[0].Revision != h.QueueRevision {
		h.Receipts[h.Commands[0].Nonce] = "expired"
		h.Commands = h.Commands[1:]
	}
	if h.Owner == device && len(h.Commands) > 0 && h.Move == nil {
		out["command"] = h.Commands[0].ConnectInput
	}
	if m := h.Move; m != nil && (device == m.From || device == m.To) {
		out["transfer"] = platform.Fields{"stage": m.Stage, "from": m.From, "to": m.To, "nonce": m.Nonce, "state": m.Snapshot}
	}
	if err = musicmodel.SaveRelay(a, h, changed(), device); err != nil {
		return nil, err
	}
	return out, nil
}
