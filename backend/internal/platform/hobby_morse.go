package platform

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"golang.org/x/net/websocket"
	"io"
	"regexp"
	"strings"
	"sync"
	"time"
)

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
	users map[string]map[*WirePeer]bool
	calls map[string]*wireCall
	rings map[string]time.Time
}

type WirePeer struct {
	S           *Server         `json:"-"`
	Ws          *websocket.Conn `json:"-"`
	Id, Session string          `json:"-"`
	Bell        bool            `json:"-"`
	Out         chan Fields     `json:"-"`
	Done        chan struct{}   `json:"-"`
	once        sync.Once
	// Only the socket reader modifies these.
	turn, text, conversation string
	last                     time.Time
}

type wireCall struct {
	id, to         string
	caller, answer *WirePeer
	expires        time.Time
	timer          *time.Timer
}

func (p *WirePeer) Stop() { p.once.Do(func() { close(p.Done); go p.Ws.Close() }) }

func (p *WirePeer) send(v Fields) {
	select {
	case p.Out <- v:
	case <-p.Done:
	default:
		p.Stop()
	}
}

func (h *morseHub) tell(id string, full, bell Fields) {
	for p := range h.users[id] {
		if p.Bell {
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
	delete(h.calls, c.caller.Id)
	v := Fields{"event": "ended", "call": c.id, "reason": why}
	h.tell(c.caller.Id, v, nil)
	h.tell(c.to, v, Fields{"event": "clear", "call": c.id})
}

func (h *morseHub) Join(p *WirePeer) bool {
	h.Lock()
	defer h.Unlock()
	if h.users == nil {
		h.users = make(map[string]map[*WirePeer]bool)
		h.calls = make(map[string]*wireCall)
		h.rings = make(map[string]time.Time)
	}
	if h.users[p.Id] == nil {
		h.users[p.Id] = map[*WirePeer]bool{}
	}
	if len(h.users[p.Id]) >= 20 {
		return false
	}
	h.users[p.Id][p] = true
	p.send(Fields{"event": "ready"})
	if c := h.calls[p.Id]; c != nil && c.to == p.Id && c.answer == nil {
		p.send(c.ring(p.Bell))
	}
	return true
}

func (h *morseHub) Leave(p *WirePeer) {
	h.Lock()
	defer h.Unlock()
	delete(h.users[p.Id], p)
	if len(h.users[p.Id]) == 0 {
		delete(h.users, p.Id)
	}
	if c := h.calls[p.Id]; c != nil && (p == c.caller || p == c.answer) {
		h.finish(c, "Disconnected")
	}
}

func (c *wireCall) ring(bell bool) Fields {
	v := Fields{"event": "ring", "call": c.id, "until": c.expires.UnixMilli()}
	if !bell {
		v["peer"] = c.caller.Id
	}
	return v
}

var unavailableWire = errors.New("Connection unavailable")

var busyWire = errors.New("Member busy")

var staleWire = errors.New("Call has ended")

var fastWire = errors.New("Wait before calling again")

// A passive listener gets opaque alert keys and counts only, even with an
// unlocked grant. Recheck the account and the app policy on both directions.
func (p *WirePeer) allowed() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var ok bool
	e := p.S.Db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM sessions s
 JOIN members m ON s.member=m.id AND m.active
 LEFT JOIN lifeos_access l ON l.member=m.id
 LEFT JOIN lifeos_app_policy a ON a.member=m.id AND a.app='hobbies'
 WHERE s.member=$1 AND s.digest=$2 AND s.expires>now()
 AND (m.role='owner' OR coalesce(a.enabled,NOT coalesce(l.restricted,false)))
 AND ($3 OR NOT EXISTS(SELECT FROM lifeos_app_lock WHERE member=m.id AND app='hobbies')
 OR EXISTS(SELECT FROM lifeos_app_grant WHERE member=m.id AND app='hobbies' AND session_key=s.digest AND expires>now())))`, p.Id, p.Session, p.Bell).Scan(&ok)
	return e == nil && ok
}

func (p *WirePeer) eligible(ctx context.Context, id string) bool {
	var who, name string
	return id != "" && id != p.Id && len(id) <= 128 && p.S.Db.QueryRowContext(ctx, HobbyPlayers+" AND m.id=$1", id).Scan(&who, &name) == nil
}

func (p *WirePeer) CatchUp(ctx context.Context) error {
	rows, e := p.S.Db.QueryContext(ctx, `SELECT sender,count(*),max(id) FROM hobby_morse WHERE recipient=$1 AND NOT seen AND NOT live GROUP BY sender`, p.Id)
	if e != nil {
		return e
	}
	defer rows.Close()
	groups := []Fields{}
	for rows.Next() {
		var peer string
		var count, last int64
		if e = rows.Scan(&peer, &count, &last); e != nil {
			return e
		}
		groups = append(groups, Fields{"thread": Digest(p.Id + "/" + peer), "count": count, "id": last})
	}
	if e = rows.Err(); e != nil {
		return e
	}
	p.send(Fields{"event": "summary", "groups": groups})
	return nil
}

func (p *WirePeer) Write() {
	defer p.Stop()
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		var v Fields
		select {
		case <-p.Done:
			return
		case <-tick.C:
			v = Fields{"event": "ping"}
		case v = <-p.Out:
		}
		if !p.allowed() {
			return
		}
		_ = p.Ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if websocket.JSON.Send(p.Ws, v) != nil {
			return
		}
	}
}

func (p *WirePeer) Read() {
	var count, edits int
	window := time.Now()
	for {
		_ = p.Ws.SetReadDeadline(time.Now().Add(60 * time.Second))
		var buf []byte
		if websocket.Message.Receive(p.Ws, &buf) != nil {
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
		if p.Bell && cmd.Op != "decline" {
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
			if err == Forbidden {
				return
			}
			v := Fields{"event": "error", "reason": reason, "op": cmd.Op}
			if cmd.Op == "send" && wireNonce.MatchString(cmd.Nonce) {
				v["nonce"] = cmd.Nonce
			}
			p.send(v)
		}
	}
}

func (p *WirePeer) process(ctx context.Context, x wireCommand) error {
	h := &p.S.Wires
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
		return Forbidden
	}
	h.Lock()
	c := h.calls[p.Id]
	if x.Op == "ring" {
		defer h.Unlock()
		if c != nil || h.calls[x.Peer] != nil {
			return busyWire
		}
		if time.Since(h.rings[p.Id]) < 6*time.Second {
			return fastWire
		}
		h.rings[p.Id] = time.Now()
		c = &wireCall{id: RandomID(), to: x.Peer, caller: p, expires: time.Now().Add(40 * time.Second)}
		h.calls[p.Id] = c
		h.calls[x.Peer] = c
		c.timer = time.AfterFunc(40*time.Second, func() {
			h.Lock()
			defer h.Unlock()
			if c.answer == nil {
				h.finish(c, "No answer")
			}
		})
		p.send(Fields{"event": "calling", "call": c.id, "peer": c.to, "until": c.expires.UnixMilli()})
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
		if p.Id != c.to || c.answer != nil || !time.Now().Before(c.expires) {
			return staleWire
		}
		c.answer = p
		c.timer.Stop()
		h.tell(c.to, Fields{"event": "clear", "call": c.id}, Fields{"event": "clear", "call": c.id})
		c.caller.send(Fields{"event": "live", "call": c.id, "peer": p.Id})
		p.send(Fields{"event": "live", "call": c.id, "peer": c.caller.Id})
		return nil
	case "decline":
		defer h.Unlock()
		if p.Id != c.to || c.answer != nil {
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
	other.send(Fields{"event": x.Op, "call": c.id})
	h.Unlock()
	if x.Op != "up" {
		return nil
	}
	// Save a continuous transmission as one evolving message, with an idle
	// break between bursts. The in-progress key itself never persists.
	if p.conversation != x.Call || time.Since(p.last) > 3500*time.Millisecond || len(p.text) > 1300 {
		p.conversation = x.Call
		p.text = ""
		p.turn = "line-" + RandomID()
	}
	gap := []string{"", " ", " / "}[x.Gap]
	if p.text == "" {
		gap = ""
	} else if gap == "" && len(p.text)-1-strings.LastIndexByte(p.text, ' ') >= 16 {
		gap = " "
	}
	p.text += gap + x.Signal
	p.last = time.Now()
	return p.store(ctx, other.Id, p.turn, p.text, true)
}

// The raw notes are encrypted with a key scoped to this member pair. The
// sender and message token are authenticated so records cannot be swapped.
func wireSeal(sender, to, nonce string, b []byte, encode bool) ([]byte, error) {
	return AppSeal("hobbies", sender, "morse/"+Digest(to)+"/"+nonce, b, encode)
}

func (p *WirePeer) list(ctx context.Context) error {
	rows, e := p.S.Db.QueryContext(ctx, `SELECT m.id,m.name,coalesce((SELECT max(id) FROM hobby_morse WHERE (sender=$1 AND recipient=m.id) OR (sender=m.id AND recipient=$1)),0),
 (SELECT count(*) FROM hobby_morse WHERE recipient=$1 AND sender=m.id AND NOT seen)
 FROM (`+HobbyPlayers+`) m WHERE m.id<>$1 ORDER BY 3 DESC,m.name`, p.Id)
	if e != nil {
		return e
	}
	defer rows.Close()
	people := []Fields{}
	for rows.Next() {
		var id, name string
		var recent, unread int64
		if e = rows.Scan(&id, &name, &recent, &unread); e != nil {
			return e
		}
		people = append(people, Fields{"id": id, "name": name, "recent": recent, "unread": unread, "thread": Digest(p.Id + "/" + id)})
	}
	if e = rows.Err(); e != nil {
		return e
	}
	p.send(Fields{"event": "list", "people": people})
	return nil
}

func (p *WirePeer) history(ctx context.Context, peer string, before int64) error {
	rows, e := p.S.Db.QueryContext(ctx, `SELECT id,sender,recipient,nonce,signal,stamp,live,seen FROM hobby_morse
 WHERE least(sender,recipient)=least($1::text,$2::text) AND greatest(sender,recipient)=greatest($1::text,$2::text)
 AND ($3::bigint=0 OR id<$3) ORDER BY id DESC LIMIT 51`, p.Id, peer, before)
	if e != nil {
		return e
	}
	defer rows.Close()
	items := []Fields{}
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
		items = append(items, Fields{"id": id, "mine": sender == p.Id, "signal": string(code), "at": at.UnixMilli(), "live": live, "seen": seen})
	}
	if e = rows.Err(); e != nil {
		return e
	}
	p.send(Fields{"event": "history", "peer": peer, "before": before, "items": items, "more": more})
	return nil
}

func (p *WirePeer) seen(ctx context.Context, peer string, id int64) error {
	if id < 1 {
		return unavailableWire
	}
	tx, e := p.S.Db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	r, e := tx.ExecContext(ctx, "UPDATE hobby_morse SET seen=true WHERE sender=$1 AND recipient=$2 AND id<=$3 AND NOT seen", peer, p.Id, id)
	if e != nil {
		return e
	}
	n, _ := r.RowsAffected()
	if n == 0 {
		return nil
	}
	if _, e = tx.ExecContext(ctx, `UPDATE lifeos_notice SET seen=true WHERE member=$1 AND app='hobbies' AND event='morse-message' AND subject=$2 AND NOT EXISTS(SELECT FROM hobby_morse WHERE sender=$3 AND recipient=$1 AND NOT seen AND NOT live)`, p.Id, Digest("thread/"+peer), peer); e != nil {
		return e
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	h := &p.S.Wires
	h.Lock()
	defer h.Unlock()
	h.tell(peer, Fields{"event": "seen", "peer": p.Id, "through": id}, nil)
	h.tell(p.Id, Fields{"event": "read", "peer": peer, "through": id}, Fields{"event": "read", "thread": Digest(p.Id + "/" + peer)})
	return nil
}

func (p *WirePeer) store(ctx context.Context, to, nonce, signal string, live bool) error {
	sealed, e := wireSeal(p.Id, to, nonce, []byte(signal), true)
	if e != nil {
		return e
	}
	tx, e := p.S.Db.BeginTx(ctx, nil)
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
 RETURNING id,stamp`, p.Id, to, nonce, sealed, live).Scan(&id, &stamp)
	if e == sql.ErrNoRows && !live {
		var prev []byte
		if e = tx.QueryRowContext(ctx, "SELECT id,signal,stamp FROM hobby_morse WHERE sender=$1 AND recipient=$2 AND nonce=$3", p.Id, to, nonce).Scan(&id, &prev, &stamp); e != nil {
			return e
		}
		code, err := wireSeal(p.Id, to, nonce, prev, false)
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
 ON CONFLICT(member,app,event,subject) DO UPDATE SET id=excluded.id,created=now(),seen=false,dismissed=false`, to, Digest("thread/"+p.Id)); e != nil {
			return e
		}
		if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM hobby_morse WHERE recipient=$1 AND sender=$2 AND NOT seen", to, p.Id).Scan(&unread); e != nil {
			return e
		}
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	msg := func(peer string, mine bool) Fields {
		v := Fields{"event": "message", "peer": peer, "mine": mine, "id": id, "at": stamp.UnixMilli(), "signal": signal, "live": live, "seen": live}
		if mine && !live {
			v["nonce"] = strings.TrimPrefix(nonce, "dm-")
		}
		return v
	}
	h := &p.S.Wires
	h.Lock()
	defer h.Unlock()
	if duplicate {
		p.send(msg(to, true))
		return nil
	}
	h.tell(p.Id, msg(to, true), nil)
	var bell Fields
	if !live {
		bell = Fields{"event": "unread", "thread": Digest(to + "/" + p.Id), "count": unread, "id": id}
	}
	h.tell(to, msg(p.Id, false), bell)
	return nil
}
