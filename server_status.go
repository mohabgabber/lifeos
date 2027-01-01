package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"runtime/metrics"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Count only bytes that cross this process' HTTP listener. Never inspect
// headers, bodies, paths or peer addresses. Streaming still uses TCP ReadFrom.
type serviceTraffic struct{ received, sent atomic.Uint64 }
type meteredListener struct {
	net.Listener
	traffic *serviceTraffic
}
type meteredConn struct {
	*net.TCPConn
	traffic *serviceTraffic
}

func (l meteredListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if tcp, ok := c.(*net.TCPConn); ok && err == nil {
		return &meteredConn{tcp, l.traffic}, nil
	}
	return c, err
}
func (c *meteredConn) Read(p []byte) (int, error) {
	n, err := c.TCPConn.Read(p)
	c.traffic.received.Add(uint64(n))
	return n, err
}
func (c *meteredConn) Write(p []byte) (int, error) {
	n, err := c.TCPConn.Write(p)
	c.traffic.sent.Add(uint64(n))
	return n, err
}
func (c *meteredConn) ReadFrom(r io.Reader) (int64, error) {
	n, err := c.TCPConn.ReadFrom(r)
	c.traffic.sent.Add(uint64(n))
	return n, err
}

var serviceStarted = time.Now()

func backupStatus(out fields, now time.Time) {
	for label, setting := range map[string]string{"backupAt": "LIFEOS_BACKUP_AT", "restoreTestAt": "LIFEOS_RESTORE_TEST_AT"} {
		if t, e := time.Parse(time.RFC3339, os.Getenv(setting)); e == nil && !t.IsZero() && !t.After(now) {
			out[label] = t.UTC()
		}
	}
}

// The same configured ceiling is enforced at reservation time. Omit failed
// readings instead of suggesting there is space available.
func fileLimitMB(app string) (int64, bool) {
	mb, err := strconv.ParseInt(env("LIFEOS_"+strings.ToUpper(app)+"_LIMIT_MB", "8192"), 10, 64)
	return mb, err == nil && mb > 0 && mb <= 1048576
}

var storageApps = []string{"diary", "health", "mind", "music", "toolbox", "projects"}

func storageLimitMB(ctx context.Context, tx *sql.Tx, app string) (int64, bool) {
	if academyStorage(app) {
		return 0, true
	}
	var limit int64
	err := tx.QueryRowContext(ctx, "SELECT limit_mb FROM lifeos_storage_limit WHERE app=$1", app).Scan(&limit)
	if errors.Is(err, sql.ErrNoRows) {
		return fileLimitMB(app)
	}
	return limit, err == nil && limit > 0
}
func (s *server) setStorageLimit(_ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	me, e := sessionMember(ctx, tx, r)
	if e != nil {
		return nil, e
	}
	if me.Role != "owner" {
		return nil, forbidden
	}
	var in struct {
		App        string
		PreviousMB int64
		LimitMB    int64
		Reset      bool
	}
	if e = decode(r, &in); e != nil {
		return nil, e
	}
	if !slices.Contains(storageApps, in.App) || !in.Reset && (in.LimitMB < 1 || in.LimitMB > 1048576) {
		return nil, bad("Choose an app and 1 to 1,048,576 MiB")
	}
	if in.App == "cinema" {
		_, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(42951083)")
	} else {
		_, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,774))", in.App)
	}
	if e != nil {
		return nil, e
	}
	current, ok := storageLimitMB(ctx, tx, in.App)
	if !ok {
		current = 0
	}
	if current != in.PreviousMB {
		return nil, problem{409, "This limit changed. Refresh and try again."}
	}
	if in.Reset {
		if _, valid := fileLimitMB(in.App); !valid {
			return nil, bad("The server default is invalid")
		}
		_, e = tx.ExecContext(ctx, "DELETE FROM lifeos_storage_limit WHERE app=$1", in.App)
	} else {
		_, e = tx.ExecContext(ctx, "INSERT INTO lifeos_storage_limit(app,limit_mb) VALUES ($1,$2) ON CONFLICT(app) DO UPDATE SET limit_mb=excluded.limit_mb", in.App, in.LimitMB)
	}
	if e != nil {
		return nil, e
	}
	if e = securityAudit(ctx, tx, me.ID, "storage-limit-"+in.App, sessionDigest(r)); e != nil {
		return nil, e
	}
	return fields{"saved": true}, tx.Commit()
}

func (s *server) serviceStatus(_ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	me, err := sessionMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if me.Role != "owner" {
		return nil, forbidden
	}
	limits := []fields{}
	for _, id := range storageApps {
		row := fields{"app": id}
		if mb, ok := storageLimitMB(ctx, tx, id); ok {
			row["limitBytes"] = mb << 20
		}
		limits = append(limits, row)
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	now := time.Now()
	stats := s.db.Stats()
	out := fields{
		"revision": revision, "channel": "stable", "sampledAt": now.UTC(), "uptimeSeconds": int64(now.Sub(serviceStarted) / time.Second),
		"responses": s.timings.snapshot(), "receivedBytes": s.traffic.received.Load(), "sentBytes": s.traffic.sent.Load(),
		"connections": stats.OpenConnections, "maxConnections": stats.MaxOpenConnections,
	}
	samples := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(samples)
	if samples[0].Value.Kind() == metrics.KindUint64 {
		out["heapBytes"] = samples[0].Value.Uint64()
	}
	platformResources(out)
	backupStatus(out, now)
	out["limits"] = limits
	return out, nil
}
