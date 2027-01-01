package backend

import (
	"lifeos/backend/internal/platform"
	"lifeos/backend/serverinfo"
	"net/http"
	"runtime/metrics"
	"time"
)

func serviceStatus(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	me, err := platform.SessionMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if me.Role != "owner" {
		return nil, platform.Forbidden
	}
	limits := []platform.Fields{}
	for _, id := range serverinfo.StorageApps {
		row := platform.Fields{"app": id}
		if mb, ok := platform.StorageLimitMB(ctx, tx, id); ok {
			row["limitBytes"] = mb << 20
		}
		limits = append(limits, row)
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	now := time.Now()
	stats := s.Db.Stats()
	out := platform.Fields{
		"revision": revision, "channel": "stable", "sampledAt": now.UTC(), "uptimeSeconds": int64(now.Sub(serverinfo.ServiceStarted) / time.Second),
		"responses": s.Timings.Snapshot(), "receivedBytes": s.Traffic.Received.Load(), "sentBytes": s.Traffic.Sent.Load(),
		"connections": stats.OpenConnections, "maxConnections": stats.MaxOpenConnections,
	}
	samples := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(samples)
	if samples[0].Value.Kind() == metrics.KindUint64 {
		out["heapBytes"] = samples[0].Value.Uint64()
	}
	platform.PlatformResources(out)
	serverinfo.BackupStatus(out, now)
	out["limits"] = limits
	return out, nil
}
