package main

import (
	"math"
	"net/http"
	"strings"

	"golang.org/x/net/websocket"
	"slices"
	"sync"
	"time"
)

// Device identifiers are pseudonyms. Neither credentials, stream URLs nor
// media bytes are relayed. The destination uses its own library and tickets.
type connectState struct {
	Queue     musicQueue `json:"queue"`
	Duration  float64    `json:"duration"`
	Speed     float64    `json:"speed"`
	Volume    float64    `json:"volume"`
	Playing   bool       `json:"playing"`
	Live      bool       `json:"live"`
	Deadline  int64      `json:"deadline"`
	Episodes  int        `json:"episodes"`
	Caption   string     `json:"caption"`
	Audio     string     `json:"audio"`
	Cancelled bool       `json:"cancelled"`
}
type connectInput struct {
	Name       string        `json:"name"`
	Compact    bool          `json:"compact"`
	Verify     bool          `json:"verify"`
	Session    string        `json:"session"`
	Item       string        `json:"item"`
	Occurrence string        `json:"occurrence"`
	Target     string        `json:"target"`
	Action     string        `json:"action"`
	Nonce      string        `json:"nonce"`
	Ack        string        `json:"ack"`
	Failure    bool          `json:"failure"`
	Value      float64       `json:"value"`
	Revision   int64         `json:"revision"`
	State      *connectState `json:"state,omitempty"`
}
type connectCommand struct {
	connectInput
	sender  string
	expires time.Time
}
type connectMove struct {
	from, to, nonce, stage string
	until                  time.Time
	snapshot               connectState
}
type connectedDevice struct {
	label string
	seen  time.Time
}
type connectHub struct {
	watchers                         map[chan struct{}]string
	mu                               sync.Mutex
	devices                          map[string]connectedDevice
	owner, session, item, occurrence string
	revision, queueRevision          int64
	touched                          time.Time
	state                            connectState
	commands                         []connectCommand
	receipts                         map[string]string
	move                             *connectMove
}

var playerHubs = struct {
	sync.Mutex
	values map[string]*connectHub
}{values: map[string]*connectHub{}}

func hubFor(key string) *connectHub {
	playerHubs.Lock()
	defer playerHubs.Unlock()
	h := playerHubs.values[key]
	if h == nil {
		h = &connectHub{devices: map[string]connectedDevice{}, receipts: map[string]string{}, watchers: map[chan struct{}]string{}}
		playerHubs.values[key] = h
	}
	return h
}

// The authenticated wire carries only an invalidation. Each peer reads
// through the normal API, which re-authorizes the queue and all media.
func (h *connectHub) notifyExcept(device string) {
	for ch, peer := range h.watchers {
		if peer == device {
			continue
		}
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
func (s *server) mediaEvents(w http.ResponseWriter, r *http.Request) (any, error) {
	app := "music"
	if r.URL.Path == cinemaRoot+"events" {
		app = "cinema"
	}
	origin := r.Header.Get("Origin")
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || r.Header.Get("Sec-WebSocket-Version") != "13" ||
		!strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || (origin != "" && origin != s.origin) ||
		r.Header.Get("Sec-Fetch-Site") == "cross-site" || r.URL.RawQuery != "" {
		return nil, forbidden
	}
	var member, session string
	allowed := func() error {
		ctx := r.Context()
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		var id, key string
		if app == "cinema" {
			a, e := cinemaMember(ctx, tx, r)
			if e != nil {
				return e
			}
			if !canContinue(a) {
				return forbidden
			}
			id, key = a.ID, a.session
		} else {
			a, e := s.appSession(ctx, tx, r, app)
			if e != nil {
				return e
			}
			if e = a.check(); e != nil {
				return e
			}
			id, key = a.ID, a.Session
		}
		if member != "" && (id != member || session != key) {
			return forbidden
		}
		member, session = id, key
		return tx.Commit()
	}
	if err := allowed(); err != nil {
		return nil, err
	}
	srv := websocket.Server{Handler: func(ws *websocket.Conn) {
		h := hubFor(relayKey(app + "/" + member))
		unsubscribe := subscribeRelay(s.db)
		defer unsubscribe()
		device := deviceID(session)
		wake := make(chan struct{}, 1)
		h.mu.Lock()
		count := 0
		for _, peer := range h.watchers {
			if peer == device {
				count++
			}
		}
		if count >= 2 {
			h.mu.Unlock()
			return
		}
		h.watchers[wake] = device
		h.mu.Unlock()
		defer func() { h.mu.Lock(); delete(h.watchers, wake); h.mu.Unlock() }()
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

func validOccurrences(q musicQueue) bool {
	if len(q.Entries) == 0 {
		return true
	}
	if len(q.Entries) != len(q.IDs) {
		return false
	}
	seen := map[string]bool{}
	for _, id := range q.Entries {
		if id == "" || len(id) > 64 || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}
func (s connectState) occurrence() string {
	if len(s.Queue.Entries) > 0 {
		return s.Queue.Entries[s.Queue.Index]
	}
	return s.Queue.IDs[s.Queue.Index]
}
func (s connectState) item() string { return s.Queue.IDs[s.Queue.Index] }
func (s connectState) valid() bool {
	q := s.Queue
	return q.Index >= 0 && q.Index < len(q.IDs) && len(q.IDs) <= 5000 && validOccurrences(q) &&
		q.Position >= 0 && q.Position <= 864000 && s.Duration >= 0 && s.Duration <= 864000 &&
		s.Speed >= .25 && s.Speed <= 4 && s.Volume >= 0 && s.Volume <= 1 &&
		s.Episodes >= 0 && s.Episodes <= 100 && len(s.Caption) <= 128 && len(s.Audio) <= 128 &&
		slices.Contains([]string{"all", "off", "one"}, q.Repeat)
}
func checkConnectedMedia(a appRequest, c *cinemaActor, state connectState) error {
	if !state.valid() {
		return bad("Invalid player state")
	}
	q := state.Queue
	if c != nil {
		if !canContinue(*c) || len(q.IDs) > 1000 {
			return forbidden
		}
		var ok bool
		err := a.tx.QueryRowContext(a.ctx, `SELECT NOT EXISTS(SELECT FROM unnest($4::text[]) AS requested(id) WHERE NOT EXISTS (SELECT FROM cinema_objects o WHERE `+cinemaWhere+` AND o.id=requested.id AND o.purpose='video' AND o.state='ready'))`, a.ID, false, c.age, q.IDs).Scan(&ok)
		if err != nil {
			return err
		}
		if !ok {
			return missing
		}
		return nil
	}
	q.IDs = slices.Clone(q.IDs)
	q.Entries = slices.Clone(q.Entries)
	if err := q.keepPlayable(a); err != nil {
		return err
	}
	if len(q.IDs) != len(state.Queue.IDs) {
		return missing
	}
	return nil
}
func (h *connectHub) revokePending() {
	for _, pending := range h.commands {
		h.receipts[pending.Nonce] = "expired"
	}
	if h.move != nil && h.receipts[h.move.nonce] == "pending" {
		h.receipts[h.move.nonce] = "expired"
	}
	h.move = nil
	h.commands = nil
}
func (h *connectHub) reset() {
	h.owner = ""
	h.session = ""
	h.item = ""
	h.occurrence = ""
	h.state = connectState{}
	h.revokePending()
}
func (h *connectHub) publish(device string, s connectState, now time.Time) {
	q, prev := s.Queue, h.state.Queue
	if h.owner != device || h.item != s.item() || h.occurrence != s.occurrence() {
		h.session = randomID()
		h.owner = device
		h.item = s.item()
		h.occurrence = s.occurrence()
		h.revokePending()
	}
	if !slices.Equal(prev.IDs, q.IDs) || !slices.Equal(prev.Entries, q.Entries) || prev.Index != q.Index || prev.Repeat != q.Repeat || prev.Shuffle != q.Shuffle {
		h.queueRevision++
	}
	h.touched = now
	h.state = s
	h.revision++
}

// Keep the source paused, with its decoder intact, until the destination
// sees actual position advancement. A disconnected destination is ambiguous.
// Only a confirmed stop by the owner can authorize a return to the source.
func (h *connectHub) accept(m *connectMove, now time.Time, verify bool) {
	h.move = nil
	snapshot := m.snapshot
	if verify {
		snapshot.Playing = false
	}
	h.publish(m.to, snapshot, now)
	if !verify {
		h.receipts[m.nonce] = "applied"
		return
	}
	m.stage = "verify"
	m.until = now.Add(18 * time.Second)
	h.move = m
}

func (h *connectHub) settle(device string, in connectInput, now time.Time) error {
	m := h.move
	if m == nil || m.stage != "verify" || now.After(m.until) || m.to != device || m.nonce != in.Nonce || h.owner != device || in.Session != h.session {
		return problem{409, "Transfer changed. Reconnect to the active device."}
	}
	if in.Action == "stopped" {
		m.stage = "recover"
		m.until = now.Add(8 * time.Second)
		h.state.Playing = false
		h.touched = now
		return nil
	}
	if in.Action != "confirmed" || in.State == nil || in.State.item() != h.item || in.State.occurrence() != h.occurrence || !slices.Equal(in.State.Queue.IDs, m.snapshot.Queue.IDs) || !slices.Equal(in.State.Queue.Entries, m.snapshot.Queue.Entries) {
		return problem{409, "The destination changed playback."}
	}
	h.move = nil
	h.receipts[m.nonce] = "applied"
	h.publish(device, *in.State, now)
	return nil
}

func (h *connectHub) capabilities(cinema bool) []string {
	commands := []string{"pause", "resume", "volume", "move"}
	if !h.state.Live {
		commands = append(commands, "speed", "seek", "previous", "next")
	}
	if !cinema {
		commands = append(commands, "play", "queue", "stop", "timer")
		if !h.state.Live {
			commands = append(commands, "hold")
		}
	}
	return commands
}

// A compact update may borrow only the already authorized sequence of the
// same output session. Never treat an obsolete prefix as a fresh queue.
func (h *connectHub) expand(in connectInput, device string) error {
	if in.Action != "poll" || in.State == nil || device != h.owner || h.session == "" || in.Session != h.session || in.Revision != h.queueRevision {
		return problem{409, "The playback queue changed. Refresh the device list."}
	}
	in.State.Queue.IDs = h.state.Queue.IDs
	in.State.Queue.Entries = h.state.Queue.Entries
	if !in.State.valid() {
		return bad("Invalid playback update")
	}
	return nil
}
func (h *connectHub) enqueue(in connectInput, device string, now time.Time) error {
	if in.Nonce == "" || len(in.Nonce) > 100 {
		return bad("Invalid control")
	}
	if _, ok := h.receipts[in.Nonce]; ok {
		return nil
	}
	if h.owner == "" || in.Session != h.session || in.Item != h.item || in.Occurrence != h.occurrence || h.move != nil || now.Sub(h.touched) > 8*time.Second {
		return problem{409, "Player changed or disconnected. Open the player and retry."}
	}
	switch in.Action {
	case "move":
		if len(h.commands) > 0 {
			return problem{409, "Wait for the player to confirm the last control."}
		}
		other, ok := h.devices[in.Target]
		if !ok || in.Target == h.owner || now.Sub(other.seen) > 6*time.Second {
			return problem{409, "Open the receiving app and retry."}
		}
		h.move = &connectMove{h.owner, in.Target, in.Nonce, "prepare", now.Add(22 * time.Second), h.state}
	case "queue", "play":
		if in.State == nil || !in.State.valid() || in.Revision != h.queueRevision {
			return problem{409, "Queue changed. Try again."}
		}
		fallthrough
	case "hold", "timer", "volume", "speed", "pause", "resume", "previous", "next", "seek", "stop":
		if in.Action == "hold" && in.Value != 0 && in.Value != 1 || in.Action == "volume" && (in.Value < 0 || in.Value > 1) || in.Action == "speed" && (in.Value < 0.25 || in.Value > 4) || in.Action == "seek" && (in.Value < 0 || in.Value > 864000) || in.Action == "timer" && (in.Value < -100 || in.Value > float64(now.Add(48*time.Hour).UnixMilli())) {
			return bad("Invalid playback control")
		}
		if h.state.Live && slices.Contains([]string{"hold", "speed", "seek", "previous", "next"}, in.Action) {
			return bad("Live radio does not support this action")
		}
		if len(h.commands) >= 24 {
			return problem{409, "Wait for the player to respond."}
		}
		if n := len(h.commands); n > 0 && slices.Contains([]string{"hold", "speed", "seek", "volume"}, in.Action) && h.commands[n-1].Action == in.Action {
			h.receipts[h.commands[n-1].Nonce] = "superseded"
			h.commands = h.commands[:n-1]
		}
		h.commands = append(h.commands, connectCommand{in, device, now.Add(5 * time.Second)})
	default:
		return bad("Unknown playback control")
	}
	if len(h.receipts) > 256 {
		for key, status := range h.receipts {
			if status != "pending" && key != in.Nonce {
				delete(h.receipts, key)
				if len(h.receipts) <= 180 {
					break
				}
			}
		}
	}
	h.receipts[in.Nonce] = "pending"
	return nil
}

// Each member has an independent lock. Avoid holding a global mutex across
// database work, including grant checks and media authorization.
func connectPlayer(a appRequest, c *cinemaActor, in connectInput) (any, error) {
	if len(in.Name) > 100 || len(in.Ack) > 100 || len(in.Nonce) > 100 {
		return nil, bad("Invalid device")
	}
	if _, err := a.tx.ExecContext(a.ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,1859))", a.ID); err != nil {
		return nil, err
	}
	h, err := readRelay(a)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	device := deviceID(a.Session)
	_, knownDevice := h.devices[device]
	previous, prevSession, prevRevision := h.state, h.session, h.queueRevision
	expected := previous.Queue.Position
	if previous.Playing && !previous.Live {
		expected += now.Sub(h.touched).Seconds() * previous.Speed
	}
	changed := func() bool {
		current := h.state
		return !knownDevice || in.Action != "poll" || in.Ack != "" || prevSession != h.session || prevRevision != h.queueRevision ||
			current.Playing != previous.Playing || current.Volume != previous.Volume || current.Speed != previous.Speed ||
			current.Deadline != previous.Deadline || current.Episodes != previous.Episodes || math.Abs(current.Queue.Position-expected) > 1.25
	}
	valid := map[string]bool{}
	rows, err := a.tx.QueryContext(a.ctx, `SELECT s.digest FROM sessions s WHERE s.member=$1 AND s.expires>clock_timestamp()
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
		valid[deviceID(id)] = true
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if !valid[device] {
		return nil, forbidden
	}
	for id, d := range h.devices {
		settling := h.move != nil && (h.move.to == id || h.move.from == id) && now.Before(h.move.until)
		if !valid[id] || !settling && now.Sub(d.seen) > 12*time.Second {
			delete(h.devices, id)
		}
	}
	if h.owner != "" {
		_, ok := h.devices[h.owner]
		if !ok || now.Sub(h.touched) > 30*time.Second {
			h.reset()
		} else if err = checkConnectedMedia(a, c, h.state); err != nil {
			h.reset()
		}
	}
	h.devices[device] = connectedDevice{in.Name, now}
	if in.Compact {
		if err = h.expand(in, device); err != nil {
			return nil, err
		}
	} else if in.State != nil {
		if err = checkConnectedMedia(a, c, *in.State); err != nil {
			return nil, err
		}
	}
	if m := h.move; m != nil && (now.After(m.until) || !valid[m.from] || !valid[m.to]) {
		h.receipts[m.nonce] = "expired"
		h.move = nil
	}
	if in.Ack != "" && h.owner == device && len(h.commands) > 0 && h.commands[0].Nonce == in.Ack {
		status := "applied"
		if in.Failure {
			status = "failed"
		}
		h.receipts[in.Ack] = status
		h.commands = h.commands[1:]
	}
	switch in.Action {
	case "withdraw":
		if h.owner == device && (in.Session == "" || in.Session == h.session) {
			h.reset()
		}
		if h.owner != device {
			delete(h.devices, device)
		}
	case "poll", "":
		if in.State != nil && (h.owner == "" || h.owner == device) && (h.move == nil || h.move.stage == "prepare" || h.move.stage == "release") {
			if c == nil {
				var ok bool
				err = a.tx.QueryRowContext(a.ctx, "SELECT EXISTS(SELECT FROM music_player WHERE member=$1 AND session_key=$2 AND current_id=$3)", a.ID, a.Session, in.State.item()).Scan(&ok)
				if err != nil {
					return nil, err
				}
				if !ok {
					return nil, problem{409, "Playback moved. Reconnect to the active device."}
				}
			}
			h.publish(device, *in.State, now)
		}
	case "confirmed", "stopped":
		if err = h.settle(device, in, now); err != nil {
			return nil, err
		}
	case "ready", "released", "accepted", "decline", "recover":
		m := h.move
		if m == nil || m.nonce != in.Nonce || (device != m.to && device != m.from) {
			return nil, problem{409, "Transfer expired. Retry from the source."}
		}
		switch {
		case in.Action == "decline" && m.stage != "verify" && m.stage != "recover":
			h.receipts[m.nonce] = "failed"
			h.move = nil
		case device == m.to && in.Action == "ready" && m.stage == "prepare":
			m.stage = "release"
			m.until = now.Add(8 * time.Second)
		case device == m.from && in.Action == "released" && m.stage == "release" && in.State != nil && in.State.item() == h.item && in.State.occurrence() == h.occurrence:
			m.stage = "commit"
			m.snapshot = *in.State
			m.until = now.Add(8 * time.Second)
		case device == m.to && in.Action == "accepted" && m.stage == "commit":
			if c == nil {
				var ok bool
				if err = a.tx.QueryRowContext(a.ctx, "SELECT EXISTS(SELECT FROM music_player WHERE member=$1 AND device=$2 AND current_id=$3)", a.ID, m.from, h.item).Scan(&ok); err != nil {
					return nil, err
				}
				if !ok {
					return nil, problem{409, "The original player changed."}
				}
				if _, err = musicClaim(a, device, "claim", musicInput{ID: h.item, Confirm: true, Progress: musicPosition{Position: m.snapshot.Queue.Position}}); err != nil {
					return nil, err
				}
			}
			h.accept(m, now, in.Verify)
		case in.Action == "recover" && m.stage == "recover" && h.owner == m.to && device == m.from && in.Session == h.session &&
			in.State != nil && !in.State.Playing && in.State.item() == h.item && in.State.occurrence() == h.occurrence &&
			slices.Equal(in.State.Queue.IDs, m.snapshot.Queue.IDs) && slices.Equal(in.State.Queue.Entries, m.snapshot.Queue.Entries):
			if c == nil {
				var ok bool
				if err = a.tx.QueryRowContext(a.ctx, "SELECT EXISTS(SELECT FROM music_player WHERE member=$1 AND device=$2 AND current_id=$3)", a.ID, m.to, h.item).Scan(&ok); err != nil {
					return nil, err
				}
				if !ok {
					return nil, problem{409, "Playback changed on another device."}
				}
				if _, err = musicClaim(a, device, "claim", musicInput{ID: h.item, Confirm: true, Progress: musicPosition{Position: m.snapshot.Queue.Position}}); err != nil {
					return nil, err
				}
			}
			h.move = nil
			h.receipts[m.nonce] = "failed"
			h.publish(device, *in.State, now)
		default:
			return nil, problem{409, "Transfer changed. Retry from the original player."}
		}
	default:
		if !slices.Contains(h.capabilities(c != nil), in.Action) {
			return nil, bad("This device does not support that control.")
		}
		if err = h.enqueue(in, device, now); err != nil {
			return nil, err
		}
	}
	peers := []fields{}
	for id, d := range h.devices {
		peers = append(peers, fields{"device": id, "label": d.label, "available": now.Sub(d.seen) < 6*time.Second})
	}
	out := fields{"device": device, "devices": peers, "session": h.session, "owner": h.owner, "item": h.item, "occurrence": h.occurrence, "revision": h.revision, "queueRevision": h.queueRevision, "status": h.receipts[in.Nonce]}
	if h.owner != "" {
		out["label"] = h.devices[h.owner].label
		out["capabilities"] = h.capabilities(c != nil)
		state := h.state
		if in.Action == "poll" && in.Session == h.session && in.Revision == h.queueRevision {
			state.Queue.IDs = nil
			state.Queue.Entries = nil
			out["compact"] = true
		}
		out["state"] = state
		out["ageMs"] = now.Sub(h.touched).Milliseconds()
	}
	for len(h.commands) > 0 && (now.After(h.commands[0].expires) || !valid[h.commands[0].sender]) {
		h.receipts[h.commands[0].Nonce] = "expired"
		h.commands = h.commands[1:]
	}
	for len(h.commands) > 0 && (h.commands[0].Action == "play" || h.commands[0].Action == "queue") && h.commands[0].Revision != h.queueRevision {
		h.receipts[h.commands[0].Nonce] = "expired"
		h.commands = h.commands[1:]
	}
	if h.owner == device && len(h.commands) > 0 && h.move == nil {
		out["command"] = h.commands[0].connectInput
	}
	if m := h.move; m != nil && (device == m.from || device == m.to) {
		out["transfer"] = fields{"stage": m.stage, "from": m.from, "to": m.to, "nonce": m.nonce, "state": m.snapshot}
	}
	if err = saveRelay(a, h, changed(), device); err != nil {
		return nil, err
	}
	return out, nil
}
