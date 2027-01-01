package model

import (
	"context"
	"lifeos/backend/internal/platform"
	"time"
)

const RecoverySchema = `
CREATE TABLE IF NOT EXISTS lifeos_record_history_policy(member text PRIMARY KEY REFERENCES members(id) ON DELETE CASCADE, days int NOT NULL DEFAULT 30);
CREATE TABLE IF NOT EXISTS lifeos_record_history(
 id text PRIMARY KEY, app text NOT NULL, member text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 kind text NOT NULL, item text NOT NULL, revision int NOT NULL, body bytea NOT NULL, removed boolean NOT NULL, created timestamptz NOT NULL DEFAULT now());
CREATE INDEX IF NOT EXISTS lifeos_record_history_owner ON lifeos_record_history(member,app,item,created DESC);
CREATE INDEX IF NOT EXISTS lifeos_record_history_date ON lifeos_record_history(created);
`

func ExpireRecovery(s *platform.Server, ctx context.Context) {
	t := time.NewTicker(6 * time.Hour)
	defer t.Stop()
	for {
		_, _ = s.Db.ExecContext(ctx, "DELETE FROM lifeos_sync_event WHERE received < now()-interval '30 days'")
		_, _ = s.Db.ExecContext(ctx, `DELETE FROM lifeos_record_history WHERE id IN (SELECT b.id FROM lifeos_record_history b LEFT JOIN lifeos_record_history_policy p ON p.member=b.member WHERE b.created<now()-make_interval(days=>coalesce(p.days,30)) LIMIT 2000)`)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
