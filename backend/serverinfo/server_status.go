package serverinfo

import (
	"io"
	"lifeos/backend/internal/platform"
	"net"
	"net/http"
	"os"
	"slices"
	"time"
)

type MeteredListener struct {
	net.Listener
	Traffic *platform.ServiceTraffic `json:"-"`
}

type meteredConn struct {
	*net.TCPConn
	traffic *platform.ServiceTraffic
}

func (l MeteredListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if tcp, ok := c.(*net.TCPConn); ok && err == nil {
		return &meteredConn{tcp, l.Traffic}, nil
	}
	return c, err
}

func (c *meteredConn) Read(p []byte) (int, error) {
	n, err := c.TCPConn.Read(p)
	c.traffic.Received.Add(uint64(n))
	return n, err
}

func (c *meteredConn) Write(p []byte) (int, error) {
	n, err := c.TCPConn.Write(p)
	c.traffic.Sent.Add(uint64(n))
	return n, err
}

func (c *meteredConn) ReadFrom(r io.Reader) (int64, error) {
	n, err := c.TCPConn.ReadFrom(r)
	c.traffic.Sent.Add(uint64(n))
	return n, err
}

var ServiceStarted = time.Now()

func BackupStatus(out platform.Fields, now time.Time) {
	for label, setting := range map[string]string{"backupAt": "LIFEOS_BACKUP_AT", "restoreTestAt": "LIFEOS_RESTORE_TEST_AT"} {
		if t, e := time.Parse(time.RFC3339, os.Getenv(setting)); e == nil && !t.IsZero() && !t.After(now) {
			out[label] = t.UTC()
		}
	}
}

var StorageApps = []string{"diary", "health", "mind", "music", "toolbox", "projects"}

func SetStorageLimit(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	me, e := platform.SessionMember(ctx, tx, r)
	if e != nil {
		return nil, e
	}
	if me.Role != "owner" {
		return nil, platform.Forbidden
	}
	var in struct {
		App        string
		PreviousMB int64
		LimitMB    int64
		Reset      bool
	}
	if e = platform.Decode(r, &in); e != nil {
		return nil, e
	}
	if !slices.Contains(StorageApps, in.App) || !in.Reset && (in.LimitMB < 1 || in.LimitMB > 1048576) {
		return nil, platform.Bad("Choose an app and 1 to 1,048,576 MiB")
	}
	if in.App == "cinema" {
		_, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(42951083)")
	} else {
		_, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,774))", in.App)
	}
	if e != nil {
		return nil, e
	}
	current, ok := platform.StorageLimitMB(ctx, tx, in.App)
	if !ok {
		current = 0
	}
	if current != in.PreviousMB {
		return nil, platform.Problem{Code: 409, Text: "This limit changed. Refresh and try again."}
	}
	if in.Reset {
		if _, valid := platform.FileLimitMB(in.App); !valid {
			return nil, platform.Bad("The server default is invalid")
		}
		_, e = tx.ExecContext(ctx, "DELETE FROM lifeos_storage_limit WHERE app=$1", in.App)
	} else {
		_, e = tx.ExecContext(ctx, "INSERT INTO lifeos_storage_limit(app,limit_mb) VALUES ($1,$2) ON CONFLICT(app) DO UPDATE SET limit_mb=excluded.limit_mb", in.App, in.LimitMB)
	}
	if e != nil {
		return nil, e
	}
	if e = platform.SecurityAudit(ctx, tx, me.ID, "storage-limit-"+in.App, platform.SessionDigest(r)); e != nil {
		return nil, e
	}
	return platform.Fields{"saved": true}, tx.Commit()
}
