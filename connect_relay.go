package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
)

// Sessions live only in the active relay window. An UNLOGGED, sealed row
// allows one process to serve a websocket while another handles its commands.
// No stream tickets or access tokens belong in a player snapshot.
type relayPeer struct {
	Label string
	Seen  time.Time
}
type relayMove struct {
	From, To, Nonce, Stage string
	Until                  time.Time
	Snapshot               connectState
}
type relayCommand struct {
	Input   connectInput
	Sender  string
	Expires time.Time
}
type relaySnapshot struct {
	Owner, Session, Item, Occurrence string
	Revision, QueueRevision          int64
	Touched                          time.Time
	State                            connectState
	Devices                          map[string]relayPeer
	Receipts                         map[string]string
	Commands                         []relayCommand
	Move                             *relayMove
}

func (h *connectHub) snapshot() relaySnapshot {
	x := relaySnapshot{
		Owner: h.owner, Session: h.session, Item: h.item, Occurrence: h.occurrence, Revision: h.revision, QueueRevision: h.queueRevision,
		Touched: h.touched, State: h.state, Devices: make(map[string]relayPeer, len(h.devices)), Receipts: h.receipts,
	}
	for k, p := range h.devices {
		x.Devices[k] = relayPeer{p.label, p.seen}
	}
	for _, c := range h.commands {
		x.Commands = append(x.Commands, relayCommand{c.connectInput, c.sender, c.expires})
	}
	if m := h.move; m != nil {
		x.Move = &relayMove{m.from, m.to, m.nonce, m.stage, m.until, m.snapshot}
	}
	return x
}
func (x relaySnapshot) hub() *connectHub {
	h := &connectHub{
		owner: x.Owner, session: x.Session, item: x.Item, occurrence: x.Occurrence, revision: x.Revision, queueRevision: x.QueueRevision,
		touched: x.Touched, state: x.State, devices: map[string]connectedDevice{}, receipts: x.Receipts,
	}
	if h.receipts == nil {
		h.receipts = map[string]string{}
	}
	for k, p := range x.Devices {
		h.devices[k] = connectedDevice{p.Label, p.Seen}
	}
	for _, c := range x.Commands {
		h.commands = append(h.commands, connectCommand{c.Input, c.Sender, c.Expires})
	}
	if m := x.Move; m != nil {
		h.move = &connectMove{m.From, m.To, m.Nonce, m.Stage, m.Until, m.Snapshot}
	}
	return h
}
func readRelay(a appRequest) (*connectHub, error) {
	var x relaySnapshot
	var data []byte
	err := a.tx.QueryRowContext(a.ctx, "SELECT payload FROM lifeos_playback_relay WHERE member=$1 AND app=$2 AND expires > clock_timestamp()", a.ID, a.App).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return x.hub(), nil
	}
	if err != nil {
		return nil, err
	}
	raw, err := appSeal(a.App, a.ID, "playback-v1", data, false)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &x); err != nil {
		return nil, err
	}
	return x.hub(), nil
}
func relayKey(scope string) string {
	digest := sha256.Sum256([]byte(scope))
	return hex.EncodeToString(digest[:])
}
func saveRelay(a appRequest, h *connectHub, notify bool, except string) error {
	data, err := json.Marshal(h.snapshot())
	if err != nil {
		return err
	}
	sealed, err := appSeal(a.App, a.ID, "playback-v1", data, true)
	if err != nil {
		return err
	}
	if _, err = a.tx.ExecContext(a.ctx, `INSERT INTO lifeos_playback_relay(member,app,payload,expires) VALUES ($1,$2,$3,clock_timestamp()+interval '60 seconds')
 ON CONFLICT(member,app) DO UPDATE SET payload=EXCLUDED.payload, expires=EXCLUDED.expires`, a.ID, a.App, sealed); err != nil {
		return err
	}
	if notify {
		_, err = a.tx.ExecContext(a.ctx, "SELECT pg_notify('lifeos_playback',$1)", relayKey(a.App+"/"+a.ID)+"/"+except)
	}
	return err
}

// Only one database listener per pool, regardless of socket count. A dropped
// listener is retried while sockets exist. Clients retain the poll fallback.
type relayFeed struct {
	count int
	stop  context.CancelFunc
}

var relayFeeds = struct {
	sync.Mutex
	active map[*sql.DB]*relayFeed
}{active: map[*sql.DB]*relayFeed{}}

func subscribeRelay(db *sql.DB) func() {
	relayFeeds.Lock()
	defer relayFeeds.Unlock()
	f := relayFeeds.active[db]
	if f == nil {
		ctx, stop := context.WithCancel(context.Background())
		f = &relayFeed{stop: stop}
		relayFeeds.active[db] = f
		go watchRelay(ctx, db)
	}
	f.count++
	return func() {
		relayFeeds.Lock()
		defer relayFeeds.Unlock()
		f.count--
		if f.count == 0 {
			f.stop()
			delete(relayFeeds.active, db)
		}
	}
}
func watchRelay(ctx context.Context, db *sql.DB) {
	for ctx.Err() == nil {
		conn, err := db.Conn(ctx)
		if err == nil {
			_ = conn.Raw(func(raw any) error {
				bridge, ok := raw.(*stdlib.Conn)
				if !ok {
					return nil
				}
				pg := bridge.Conn()
				if _, err := pg.Exec(ctx, "LISTEN lifeos_playback"); err != nil {
					return err
				}
				defer func() {
					c, cancel := context.WithTimeout(context.Background(), time.Second)
					defer cancel()
					_, _ = pg.Exec(c, "UNLISTEN lifeos_playback")
				}()
				for {
					n, err := pg.WaitForNotification(ctx)
					if err != nil {
						return err
					}
					key, except, ok := strings.Cut(n.Payload, "/")
					if !ok {
						continue
					}
					playerHubs.Lock()
					h := playerHubs.values[key]
					playerHubs.Unlock()
					if h != nil {
						h.mu.Lock()
						h.notifyExcept(except)
						h.mu.Unlock()
					}
				}
			})
			_ = conn.Close()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}
