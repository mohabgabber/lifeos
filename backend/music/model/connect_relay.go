package model

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5/stdlib"
	"lifeos/backend/internal/platform"
	"strings"
	"sync"
	"time"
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
	Snapshot               ConnectState
}

type relayCommand struct {
	Input   ConnectInput
	Sender  string
	Expires time.Time
}

type RelaySnapshot struct {
	Owner, Session, Item, Occurrence string
	Revision, QueueRevision          int64
	Touched                          time.Time
	State                            ConnectState
	Devices                          map[string]relayPeer
	Receipts                         map[string]string
	Commands                         []relayCommand
	Move                             *relayMove
}

func (h *ConnectHub) Snapshot() RelaySnapshot {
	x := RelaySnapshot{
		Owner: h.Owner, Session: h.Session, Item: h.Item, Occurrence: h.Occurrence, Revision: h.Revision, QueueRevision: h.QueueRevision,
		Touched: h.Touched, State: h.State, Devices: make(map[string]relayPeer, len(h.Devices)), Receipts: h.Receipts,
	}
	for k, p := range h.Devices {
		x.Devices[k] = relayPeer{p.Label, p.Seen}
	}
	for _, c := range h.Commands {
		x.Commands = append(x.Commands, relayCommand{c.ConnectInput, c.Sender, c.Expires})
	}
	if m := h.Move; m != nil {
		x.Move = &relayMove{m.From, m.To, m.Nonce, m.Stage, m.Until, m.Snapshot}
	}
	return x
}

func (x RelaySnapshot) Hub() *ConnectHub {
	h := &ConnectHub{
		Owner: x.Owner, Session: x.Session, Item: x.Item, Occurrence: x.Occurrence, Revision: x.Revision, QueueRevision: x.QueueRevision,
		Touched: x.Touched, State: x.State, Devices: map[string]ConnectedDevice{}, Receipts: x.Receipts,
	}
	if h.Receipts == nil {
		h.Receipts = map[string]string{}
	}
	for k, p := range x.Devices {
		h.Devices[k] = ConnectedDevice{p.Label, p.Seen}
	}
	for _, c := range x.Commands {
		h.Commands = append(h.Commands, connectCommand{c.Input, c.Sender, c.Expires})
	}
	if m := x.Move; m != nil {
		h.Move = &ConnectMove{m.From, m.To, m.Nonce, m.Stage, m.Until, m.Snapshot}
	}
	return h
}

func ReadRelay(a platform.AppRequest) (*ConnectHub, error) {
	var x RelaySnapshot
	var data []byte
	err := a.Tx.QueryRowContext(a.Ctx, "SELECT payload FROM lifeos_playback_relay WHERE member=$1 AND app=$2 AND expires > clock_timestamp()", a.ID, a.App).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return x.Hub(), nil
	}
	if err != nil {
		return nil, err
	}
	raw, err := platform.AppSeal(a.App, a.ID, "playback-v1", data, false)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &x); err != nil {
		return nil, err
	}
	return x.Hub(), nil
}

func RelayKey(scope string) string {
	digest := sha256.Sum256([]byte(scope))
	return hex.EncodeToString(digest[:])
}

func SaveRelay(a platform.AppRequest, h *ConnectHub, notify bool, except string) error {
	data, err := json.Marshal(h.Snapshot())
	if err != nil {
		return err
	}
	sealed, err := platform.AppSeal(a.App, a.ID, "playback-v1", data, true)
	if err != nil {
		return err
	}
	if _, err = a.Tx.ExecContext(a.Ctx, `INSERT INTO lifeos_playback_relay(member,app,payload,expires) VALUES ($1,$2,$3,clock_timestamp()+interval '60 seconds')
 ON CONFLICT(member,app) DO UPDATE SET payload=EXCLUDED.payload, expires=EXCLUDED.expires`, a.ID, a.App, sealed); err != nil {
		return err
	}
	if notify {
		_, err = a.Tx.ExecContext(a.Ctx, "SELECT pg_notify('lifeos_playback',$1)", RelayKey(a.App+"/"+a.ID)+"/"+except)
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

func SubscribeRelay(db *sql.DB) func() {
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
						h.Mu.Lock()
						h.NotifyExcept(except)
						h.Mu.Unlock()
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
