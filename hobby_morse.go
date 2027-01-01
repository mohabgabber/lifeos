package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/websocket"
)

const morseSchema = `
CREATE TABLE IF NOT EXISTS hobby_morse (
 id bigserial PRIMARY KEY, sender text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 recipient text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 nonce text NOT NULL, signal bytea NOT NULL, live boolean NOT NULL,
 stamp timestamptz NOT NULL DEFAULT clock_timestamp(), seen boolean NOT NULL DEFAULT false,
 CHECK(sender<>recipient), UNIQUE(sender,nonce)
);
CREATE INDEX IF NOT EXISTS morse_threads ON hobby_morse(least(sender,recipient),greatest(sender,recipient),id DESC);
CREATE INDEX IF NOT EXISTS morse_pending ON hobby_morse(recipient,sender) WHERE NOT seen;
`

// Only short and long marks, letter gaps and word gaps can leave the key.
var signalRE = regexp.MustCompile(`^[.-]{1,16}(( | / )[.-]{1,16})*$`)
var wireNonce = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,64}$`)

type wireCommand struct {
	Op     string `json:"op"`
	Peer   string `json:"peer"`
	Call   string `json:"call"`
	Nonce  string `json:"nonce"`
	Signal string `json:"signal"`
	Gap    int    `json:"gap"`
	Before int64  `json:"before"`
}
type morseHub struct {
	sync.Mutex
	users map[string]map[*wirePeer]bool
	calls map[string]*wireCall
	rings map[string]time.Time
}
type wirePeer struct {
	s           *server
	ws          *websocket.Conn
	id, session string
	bell        bool
	out         chan fields
	done        chan struct{}
	once        sync.Once
	// Only the socket reader modifies these.
	turn, text, conversation string
	last                     time.Time
}
type wireCall struct {
	id, to         string
	caller, answer *wirePeer
	expires        time.Time
	timer          *time.Timer
}

func (p *wirePeer) stop() { p.once.Do(func() { close(p.done); go p.ws.Close() }) }
func (p *wirePeer) send(v fields) {
	select {
	case p.out <- v:
	case <-p.done:
	default:
		p.stop()
	}
}
func (h *morseHub) tell(id string, full, bell fields) {
	for p := range h.users[id] {
		if p.bell {
			if bell != nil {
				p.send(bell)
			}
		} else if full != nil {
			p.send(full)
		}
	}
}
func (h *morseHub) finish(c *wireCall, why string) {
	if c == nil || h.calls[c.to] != c {
		return
	}
	if c.timer != nil {
		c.timer.Stop()
	}
	delete(h.calls, c.to)
	delete(h.calls, c.caller.id)
	v := fields{"event": "ended", "call": c.id, "reason": why}
	h.tell(c.caller.id, v, nil)
	h.tell(c.to, v, fields{"event": "clear", "call": c.id})
}
func (h *morseHub) join(p *wirePeer) bool {
	h.Lock()
	defer h.Unlock()
	if h.users == nil {
		h.users = make(map[string]map[*wirePeer]bool)
		h.calls = make(map[string]*wireCall)
		h.rings = make(map[string]time.Time)
	}
	if h.users[p.id] == nil {
		h.users[p.id] = map[*wirePeer]bool{}
	}
	if len(h.users[p.id]) >= 20 {
		return false
	}
	h.users[p.id][p] = true
	p.send(fields{"event": "ready"})
	if c := h.calls[p.id]; c != nil && c.to == p.id && c.answer == nil {
		p.send(c.ring(p.bell))
	}
	return true
}
func (h *morseHub) leave(p *wirePeer) {
	h.Lock()
	defer h.Unlock()
	delete(h.users[p.id], p)
	if len(h.users[p.id]) == 0 {
		delete(h.users, p.id)
	}
	if c := h.calls[p.id]; c != nil && (p == c.caller || p == c.answer) {
		h.finish(c, "Disconnected")
	}
}
func (c *wireCall) ring(bell bool) fields {
	v := fields{"event": "ring", "call": c.id, "until": c.expires.UnixMilli()}
	if !bell {
		v["peer"] = c.caller.id
	}
	return v
}

var unavailableWire = errors.New("Connection unavailable")
var busyWire = errors.New("Member busy")
var staleWire = errors.New("Call has ended")
var fastWire = errors.New("Wait before calling again")

// A passive listener gets opaque alert keys and counts only, even with an
// unlocked grant. Recheck the account and the app policy on both directions.
func (p *wirePeer) allowed() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var ok bool
	e := p.s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM sessions s
 JOIN members m ON s.member=m.id AND m.active
 LEFT JOIN lifeos_access l ON l.member=m.id
 LEFT JOIN lifeos_app_policy a ON a.member=m.id AND a.app='hobbies'
 WHERE s.member=$1 AND s.digest=$2 AND s.expires>now()
 AND (m.role='owner' OR coalesce(a.enabled,NOT coalesce(l.restricted,false)))
 AND ($3 OR NOT EXISTS(SELECT FROM lifeos_app_lock WHERE member=m.id AND app='hobbies')
 OR EXISTS(SELECT FROM lifeos_app_grant WHERE member=m.id AND app='hobbies' AND session_key=s.digest AND expires>now())))`, p.id, p.session, p.bell).Scan(&ok)
	return e == nil && ok
}
func (p *wirePeer) eligible(ctx context.Context, id string) bool {
	var who, name string
	return id != "" && id != p.id && len(id) <= 128 && p.s.db.QueryRowContext(ctx, hobbyPlayers+" AND m.id=$1", id).Scan(&who, &name) == nil
}

// A phone's background service holds only a revocable notification capability.
// It cannot open Hobbies, fetch messages, or answer a call.
func (s *server) morseAlerts(_ http.ResponseWriter, r *http.Request) (any, error) {
	tx, e := s.db.BeginTx(r.Context(), nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	a, e := s.appSession(r.Context(), tx, r, "hobbies")
	if e != nil {
		return nil, e
	}
	if !a.Allowed {
		return nil, forbidden
	}
	b, e := appSeal("hobbies", "alerts", "wire-bell", []byte(a.Session), true)
	if e != nil {
		return nil, e
	}
	return fields{"key": base64.RawURLEncoding.EncodeToString(b)}, nil
}

func (p *wirePeer) catchUp(ctx context.Context) error {
	rows, e := p.s.db.QueryContext(ctx, `SELECT sender,count(*),max(id) FROM hobby_morse WHERE recipient=$1 AND NOT seen AND NOT live GROUP BY sender`, p.id)
	if e != nil {
		return e
	}
	defer rows.Close()
	groups := []fields{}
	for rows.Next() {
		var peer string
		var count, last int64
		if e = rows.Scan(&peer, &count, &last); e != nil {
			return e
		}
		groups = append(groups, fields{"thread": digest(p.id + "/" + peer), "count": count, "id": last})
	}
	if e = rows.Err(); e != nil {
		return e
	}
	p.send(fields{"event": "summary", "groups": groups})
	return nil
}

func (s *server) morseSocket(w http.ResponseWriter, r *http.Request) (any, error) {
	origin := r.Header.Get("Origin")
	bell := r.URL.Query().Get("bell") == "1"
	key, capability := strings.CutPrefix(r.Header.Get("Authorization"), "Morse ")
	if capability && !bell {
		return nil, forbidden
	}
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || r.Header.Get("Sec-WebSocket-Version") != "13" ||
		(origin != "" && origin != s.origin) || (origin == "" && !capability && !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ")) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return nil, forbidden
	}
	tx, e := s.db.BeginTx(r.Context(), nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var a appSession
	if capability {
		if len(key) > 256 {
			return nil, forbidden
		}
		raw, err := base64.RawURLEncoding.DecodeString(key)
		if err != nil {
			return nil, forbidden
		}
		token, err := appSeal("hobbies", "alerts", "wire-bell", raw, false)
		if err != nil {
			return nil, forbidden
		}
		a.Session = string(token)
		a.App = "hobbies"
		if tx.QueryRowContext(r.Context(), "SELECT m.id,m.role FROM sessions s JOIN members m ON m.id=s.member AND m.active WHERE s.digest=$1 AND s.expires>now()", a.Session).Scan(&a.ID, &a.Role) != nil {
			return nil, unauthenticated
		}
		a, e = s.appPolicy(r.Context(), tx, a)
	} else {
		a, e = s.appSession(r.Context(), tx, r, "hobbies")
	}
	if e != nil {
		return nil, e
	}
	if !a.Allowed {
		return nil, forbidden
	}
	if !bell {
		if e = a.check(); e != nil {
			return nil, e
		}
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	srv := websocket.Server{Handler: func(ws *websocket.Conn) {
		p := &wirePeer{s: s, ws: ws, id: a.ID, session: a.Session, bell: bell, out: make(chan fields, 80), done: make(chan struct{})}
		ws.MaxPayloadBytes = 4096
		if !s.wires.join(p) {
			return
		}
		defer s.wires.leave(p)
		defer p.stop()
		go p.write()
		if capability {
			if p.catchUp(r.Context()) != nil {
				return
			}
		}
		p.read()
	}}
	srv.ServeHTTP(w, r)
	return nil, nil
}
func (p *wirePeer) write() {
	defer p.stop()
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		var v fields
		select {
		case <-p.done:
			return
		case <-tick.C:
			v = fields{"event": "ping"}
		case v = <-p.out:
		}
		if !p.allowed() {
			return
		}
		_ = p.ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if websocket.JSON.Send(p.ws, v) != nil {
			return
		}
	}
}
func (p *wirePeer) read() {
	var count, edits int
	window := time.Now()
	for {
		_ = p.ws.SetReadDeadline(time.Now().Add(60 * time.Second))
		var buf []byte
		if websocket.Message.Receive(p.ws, &buf) != nil {
			return
		}
		if time.Since(window) > time.Second {
			window = time.Now()
			count = 0
			edits = 0
		}
		count++
		if count > 60 {
			return
		}
		var cmd wireCommand
		d := json.NewDecoder(bytes.NewReader(buf))
		d.DisallowUnknownFields()
		if d.Decode(&cmd) != nil || d.Decode(new(any)) != io.EOF {
			return
		}
		if cmd.Op == "pong" {
			continue
		}
		if p.bell && cmd.Op != "decline" {
			return
		}
		if cmd.Op == "send" || cmd.Op == "ring" || cmd.Op == "history" || cmd.Op == "list" {
			edits++
			if edits > 10 {
				return
			}
		}
		if !p.allowed() {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := p.process(ctx, cmd)
		cancel()
		if err != nil {
			reason := "Unable to complete that action"
			if err == unavailableWire || err == busyWire || err == staleWire || err == fastWire {
				reason = err.Error()
			}
			if err == forbidden {
				return
			}
			v := fields{"event": "error", "reason": reason, "op": cmd.Op}
			if cmd.Op == "send" && wireNonce.MatchString(cmd.Nonce) {
				v["nonce"] = cmd.Nonce
			}
			p.send(v)
		}
	}
}
func (p *wirePeer) process(ctx context.Context, x wireCommand) error {
	h := &p.s.wires
	switch x.Op {
	case "list":
		return p.list(ctx)
	case "history", "read", "send", "ring":
		if !p.eligible(ctx, x.Peer) {
			return unavailableWire
		}
		switch x.Op {
		case "history":
			return p.history(ctx, x.Peer, x.Before)
		case "read":
			return p.seen(ctx, x.Peer, x.Before)
		case "send":
			if !wireNonce.MatchString(x.Nonce) || len(x.Signal) > 1400 || !signalRE.MatchString(x.Signal) {
				return unavailableWire
			}
			return p.store(ctx, x.Peer, "dm-"+x.Nonce, x.Signal, false)
		}
	case "accept", "decline", "end", "down", "up", "cancel":
	default:
		return forbidden
	}
	h.Lock()
	c := h.calls[p.id]
	if x.Op == "ring" {
		defer h.Unlock()
		if c != nil || h.calls[x.Peer] != nil {
			return busyWire
		}
		if time.Since(h.rings[p.id]) < 6*time.Second {
			return fastWire
		}
		h.rings[p.id] = time.Now()
		c = &wireCall{id: randomID(), to: x.Peer, caller: p, expires: time.Now().Add(40 * time.Second)}
		h.calls[p.id] = c
		h.calls[x.Peer] = c
		c.timer = time.AfterFunc(40*time.Second, func() {
			h.Lock()
			defer h.Unlock()
			if c.answer == nil {
				h.finish(c, "No answer")
			}
		})
		p.send(fields{"event": "calling", "call": c.id, "peer": c.to, "until": c.expires.UnixMilli()})
		h.tell(c.to, c.ring(false), c.ring(true))
		return nil
	}
	if c == nil || c.id != x.Call {
		h.Unlock()
		return staleWire
	}
	switch x.Op {
	case "accept":
		defer h.Unlock()
		if p.id != c.to || c.answer != nil || !time.Now().Before(c.expires) {
			return staleWire
		}
		c.answer = p
		c.timer.Stop()
		h.tell(c.to, fields{"event": "clear", "call": c.id}, fields{"event": "clear", "call": c.id})
		c.caller.send(fields{"event": "live", "call": c.id, "peer": p.id})
		p.send(fields{"event": "live", "call": c.id, "peer": c.caller.id})
		return nil
	case "decline":
		defer h.Unlock()
		if p.id != c.to || c.answer != nil {
			return staleWire
		}
		h.finish(c, "Declined")
		return nil
	case "end":
		defer h.Unlock()
		if p != c.caller && p != c.answer {
			return staleWire
		}
		h.finish(c, "Ended")
		return nil
	}
	if c.answer == nil || (p != c.caller && p != c.answer) {
		h.Unlock()
		return staleWire
	}
	other := c.answer
	if p == c.answer {
		other = c.caller
	}
	if x.Op == "up" {
		if (x.Signal != "." && x.Signal != "-") || x.Gap < 0 || x.Gap > 2 {
			h.Unlock()
			return unavailableWire
		}
	}
	other.send(fields{"event": x.Op, "call": c.id})
	h.Unlock()
	if x.Op != "up" {
		return nil
	}
	// Save a continuous transmission as one evolving message, with an idle
	// break between bursts. The in-progress key itself never persists.
	if p.conversation != x.Call || time.Since(p.last) > 3500*time.Millisecond || len(p.text) > 1300 {
		p.conversation = x.Call
		p.text = ""
		p.turn = "line-" + randomID()
	}
	gap := []string{"", " ", " / "}[x.Gap]
	if p.text == "" {
		gap = ""
	} else if gap == "" && len(p.text)-1-strings.LastIndexByte(p.text, ' ') >= 16 {
		gap = " "
	}
	p.text += gap + x.Signal
	p.last = time.Now()
	return p.store(ctx, other.id, p.turn, p.text, true)
}

// The raw notes are encrypted with a key scoped to this member pair. The
// sender and message token are authenticated so records cannot be swapped.
func wireSeal(sender, to, nonce string, b []byte, encode bool) ([]byte, error) {
	return appSeal("hobbies", sender, "morse/"+digest(to)+"/"+nonce, b, encode)
}
func (p *wirePeer) list(ctx context.Context) error {
	rows, e := p.s.db.QueryContext(ctx, `SELECT m.id,m.name,coalesce((SELECT max(id) FROM hobby_morse WHERE (sender=$1 AND recipient=m.id) OR (sender=m.id AND recipient=$1)),0),
 (SELECT count(*) FROM hobby_morse WHERE recipient=$1 AND sender=m.id AND NOT seen)
 FROM (`+hobbyPlayers+`) m WHERE m.id<>$1 ORDER BY 3 DESC,m.name`, p.id)
	if e != nil {
		return e
	}
	defer rows.Close()
	people := []fields{}
	for rows.Next() {
		var id, name string
		var recent, unread int64
		if e = rows.Scan(&id, &name, &recent, &unread); e != nil {
			return e
		}
		people = append(people, fields{"id": id, "name": name, "recent": recent, "unread": unread, "thread": digest(p.id + "/" + id)})
	}
	if e = rows.Err(); e != nil {
		return e
	}
	p.send(fields{"event": "list", "people": people})
	return nil
}

func (p *wirePeer) history(ctx context.Context, peer string, before int64) error {
	rows, e := p.s.db.QueryContext(ctx, `SELECT id,sender,recipient,nonce,signal,stamp,live,seen FROM hobby_morse
 WHERE least(sender,recipient)=least($1::text,$2::text) AND greatest(sender,recipient)=greatest($1::text,$2::text)
 AND ($3::bigint=0 OR id<$3) ORDER BY id DESC LIMIT 51`, p.id, peer, before)
	if e != nil {
		return e
	}
	defer rows.Close()
	items := []fields{}
	more := false
	for rows.Next() {
		if len(items) == 50 {
			more = true
			break
		}
		var id int64
		var sender, to, nonce string
		var raw []byte
		var at time.Time
		var live, seen bool
		if e = rows.Scan(&id, &sender, &to, &nonce, &raw, &at, &live, &seen); e != nil {
			return e
		}
		code, err := wireSeal(sender, to, nonce, raw, false)
		if err != nil {
			return err
		}
		items = append(items, fields{"id": id, "mine": sender == p.id, "signal": string(code), "at": at.UnixMilli(), "live": live, "seen": seen})
	}
	if e = rows.Err(); e != nil {
		return e
	}
	p.send(fields{"event": "history", "peer": peer, "before": before, "items": items, "more": more})
	return nil
}
func (p *wirePeer) seen(ctx context.Context, peer string, id int64) error {
	if id < 1 {
		return unavailableWire
	}
	tx, e := p.s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	r, e := tx.ExecContext(ctx, "UPDATE hobby_morse SET seen=true WHERE sender=$1 AND recipient=$2 AND id<=$3 AND NOT seen", peer, p.id, id)
	if e != nil {
		return e
	}
	n, _ := r.RowsAffected()
	if n == 0 {
		return nil
	}
	if _, e = tx.ExecContext(ctx, `UPDATE lifeos_notice SET seen=true WHERE member=$1 AND app='hobbies' AND event='morse-message' AND subject=$2 AND NOT EXISTS(SELECT FROM hobby_morse WHERE sender=$3 AND recipient=$1 AND NOT seen AND NOT live)`, p.id, digest("thread/"+peer), peer); e != nil {
		return e
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	h := &p.s.wires
	h.Lock()
	defer h.Unlock()
	h.tell(peer, fields{"event": "seen", "peer": p.id, "through": id}, nil)
	h.tell(p.id, fields{"event": "read", "peer": peer, "through": id}, fields{"event": "read", "thread": digest(p.id + "/" + peer)})
	return nil
}
func (p *wirePeer) store(ctx context.Context, to, nonce, signal string, live bool) error {
	sealed, e := wireSeal(p.id, to, nonce, []byte(signal), true)
	if e != nil {
		return e
	}
	tx, e := p.s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var id int64
	var stamp time.Time
	var duplicate bool
	// DMs are immutable and idempotent. Only a server-generated live turn
	// may be extended, and only by its original sender for the same recipient.
	e = tx.QueryRowContext(ctx, `INSERT INTO hobby_morse(sender,recipient,nonce,signal,live,seen)
 VALUES($1,$2,$3,$4,$5,$5)
 ON CONFLICT(sender,nonce) DO UPDATE SET signal=excluded.signal,stamp=clock_timestamp()
 WHERE hobby_morse.live AND excluded.live AND hobby_morse.recipient=excluded.recipient
 RETURNING id,stamp`, p.id, to, nonce, sealed, live).Scan(&id, &stamp)
	if e == sql.ErrNoRows && !live {
		var prev []byte
		if e = tx.QueryRowContext(ctx, "SELECT id,signal,stamp FROM hobby_morse WHERE sender=$1 AND recipient=$2 AND nonce=$3", p.id, to, nonce).Scan(&id, &prev, &stamp); e != nil {
			return e
		}
		code, err := wireSeal(p.id, to, nonce, prev, false)
		if err != nil || string(code) != signal {
			return unavailableWire
		}
		duplicate = true
	} else if e != nil {
		return e
	}
	var unread int
	if !live && !duplicate {
		if _, e = tx.ExecContext(ctx, `INSERT INTO lifeos_notice(member,app,event,subject) VALUES($1,'hobbies','morse-message',$2)
 ON CONFLICT(member,app,event,subject) DO UPDATE SET id=excluded.id,created=now(),seen=false,dismissed=false`, to, digest("thread/"+p.id)); e != nil {
			return e
		}
		if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM hobby_morse WHERE recipient=$1 AND sender=$2 AND NOT seen", to, p.id).Scan(&unread); e != nil {
			return e
		}
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	msg := func(peer string, mine bool) fields {
		v := fields{"event": "message", "peer": peer, "mine": mine, "id": id, "at": stamp.UnixMilli(), "signal": signal, "live": live, "seen": live}
		if mine && !live {
			v["nonce"] = strings.TrimPrefix(nonce, "dm-")
		}
		return v
	}
	h := &p.s.wires
	h.Lock()
	defer h.Unlock()
	if duplicate {
		p.send(msg(to, true))
		return nil
	}
	h.tell(p.id, msg(to, true), nil)
	var bell fields
	if !live {
		bell = fields{"event": "unread", "thread": digest(to + "/" + p.id), "count": unread, "id": id}
	}
	h.tell(to, msg(p.id, false), bell)
	return nil
}
