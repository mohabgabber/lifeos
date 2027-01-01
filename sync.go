package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"time"
)

type financeSync struct {
	ScanWrites     bool      `json:"scanWrites"`
	AccountWrites  bool      `json:"accountWrites"`
	PlanWrites     bool      `json:"planWrites"`
	ScheduleWrites bool      `json:"scheduleWrites"`
	Cursor         string    `json:"cursor"`
	DeviceID       string    `json:"deviceId"`
	MemberID       string    `json:"memberId"`
	Scope          string    `json:"scope"`
	LeaseUntil     time.Time `json:"leaseUntil"`
}

// State is a complete authorized replacement. A response without a record
// retires it on this device, including any previously shared documents.
// Hash only the authorized projection. Neither a private write nor another
// account's unrelated cursor can be detected from the change token.
func (st *state) syncState(ctx context.Context, tx *sql.Tx, r *http.Request) (any, error) {
	key := sessionDigest(r)
	scope := r.URL.Query().Get("scope")
	if scope == "" {
		scope = "mine"
	}
	sync := financeSync{ScanWrites: true, AccountWrites: true, PlanWrites: true, ScheduleWrites: true, DeviceID: deviceID(key), MemberID: st.Me.ID, Scope: scope}
	if err := tx.QueryRowContext(ctx, `SELECT least(s.expires,clock_timestamp()+interval '15 minutes'),coalesce(a.version,0)
 FROM sessions s LEFT JOIN lifeos_avatar a ON a.member=s.member AND a.data IS NOT NULL
 WHERE s.digest=$1 AND s.member=$2 AND s.expires>clock_timestamp()`, key, st.Me.ID).Scan(&sync.LeaseUntil, &st.Me.AvatarVersion); err != nil {
		return nil, err
	}
	if st.FinanceLock.Enabled {
		expires, err := time.Parse(time.RFC3339Nano, st.FinanceLock.ExpiresAt)
		if err != nil || !time.Now().Before(expires) {
			return nil, financeLocked
		}
		if expires.Before(sync.LeaseUntil) {
			sync.LeaseUntil = expires
		}
	}
	projection, err := json.Marshal(st)
	if err != nil {
		return nil, err
	}
	sync.Cursor = digest("finance/v1\x00" + key + "\x00" + scope + "\x00" + string(projection))
	if r.URL.Query().Get("cursor") == sync.Cursor {
		return map[string]any{"unchanged": true, "sync": sync, "financeLock": st.FinanceLock}, nil
	}
	st.Sync = &sync
	return st, nil
}
