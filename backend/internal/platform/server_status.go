package platform

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
)

// Count only bytes that cross this process' HTTP listener. Never inspect
// headers, bodies, paths or peer addresses. Streaming still uses TCP ReadFrom.
type ServiceTraffic struct {
	Received, Sent atomic.Uint64 `json:"-"`
}

// The same configured ceiling is enforced at reservation time. Omit failed
// readings instead of suggesting there is space available.
func FileLimitMB(app string) (int64, bool) {
	mb, err := strconv.ParseInt(Env("LIFEOS_"+strings.ToUpper(app)+"_LIMIT_MB", "8192"), 10, 64)
	return mb, err == nil && mb > 0 && mb <= 1048576
}

func StorageLimitMB(ctx context.Context, tx *sql.Tx, app string) (int64, bool) {
	if AcademyStorage(app) {
		return 0, true
	}
	var limit int64
	err := tx.QueryRowContext(ctx, "SELECT limit_mb FROM lifeos_storage_limit WHERE app=$1", app).Scan(&limit)
	if errors.Is(err, sql.ErrNoRows) {
		return FileLimitMB(app)
	}
	return limit, err == nil && limit > 0
}
