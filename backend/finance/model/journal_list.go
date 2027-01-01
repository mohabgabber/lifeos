package model

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"lifeos/backend/internal/platform"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type JournalPage struct {
	Transactions []JournalTransaction `json:"transactions"`
	NextCursor   string               `json:"nextCursor,omitempty"`
}

func JournalCursor(j JournalTransaction) string {
	return base64.RawURLEncoding.EncodeToString([]byte(j.PostedAt.UTC().Format(time.RFC3339Nano) + "|" + j.ID))
}

func JournalBounds(r *http.Request) (time.Time, string, int, error) {
	q := r.URL.Query()
	limit := 50
	if q.Has("limit") {
		n, err := strconv.Atoi(q.Get("limit"))
		if err != nil || n < 1 || n > 200 {
			return time.Time{}, "", 0, platform.Bad("Limit must be between 1 and 200")
		}
		limit = n
	}
	from, to := q.Get("from"), q.Get("to")
	for _, d := range []string{from, to} {
		if d != "" {
			if _, err := time.Parse(time.DateOnly, d); err != nil {
				return time.Time{}, "", 0, platform.Bad("Use YYYY-MM-DD dates")
			}
		}
	}
	if to != "" && to < from {
		return time.Time{}, "", 0, platform.Bad("End date cannot precede start date")
	}
	if scope := q.Get("scope"); scope != "" && scope != "mine" && scope != "household" {
		return time.Time{}, "", 0, platform.Bad("Choose a valid account scope")
	}
	switch q.Get("kind") {
	case "", "expense", "income", "transfer", "fee", "refund", "adjustment":
	default:
		return time.Time{}, "", 0, platform.Bad("Choose a valid transaction type")
	}
	if cursor := q.Get("cursor"); cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		instant, id, found := strings.Cut(string(raw), "|")
		at, dateErr := time.Parse(time.RFC3339Nano, instant)
		if !found || err != nil || dateErr != nil || len(id) != 43 || strings.ContainsRune(id, 0) {
			return time.Time{}, "", 0, platform.Bad("Invalid transaction cursor")
		}
		return at, id, limit, nil
	}
	return time.Time{}, "", limit, nil
}

// Sharing follows the current projection and both currently accessible
// accounts, never the immutable original audience. Reversed audit records
// have no active projection and are visible only to the posting member.
func ListJournal(ctx context.Context, tx *sql.Tx, r *http.Request, actor string) (JournalPage, error) {
	page := JournalPage{Transactions: []JournalTransaction{}}
	at, id, limit, err := JournalBounds(r)
	if err != nil {
		return page, err
	}
	q := r.URL.Query()
	rows, err := tx.QueryContext(ctx, `
      SELECT j.id,j.owner,j.posted_at,j.body,coalesce(j.reversal_of,''),coalesce(rev.id,''),
             coalesce(e.body->>'visibility','private'),coalesce(e.body->>'memberId',''),
             coalesce((a.body->>'archived')::boolean, false) OR coalesce((b.body->>'archived')::boolean, false),
             (SELECT jsonb_agg(jsonb_build_object(
                'bucket',p.bucket,'accountId',p.account_id,'currency',p.currency,'amount',p.amount::text
              ) ORDER BY p.ordinal) FROM finance_posting p WHERE p.journal_id=j.id)
        FROM finance_journal j
        LEFT JOIN finance_journal rev ON rev.reversal_of=j.id
        LEFT JOIN entries e ON e.id='journal_'||j.id AND e.owner=j.owner
        JOIN entries a ON a.id=j.account_id AND a.owner=j.owner
        LEFT JOIN entries b ON b.id=j.to_id AND b.owner=j.owner
       WHERE ($3='' OR (j.posted_at,j.id)<($4,$3))
         AND ($5='' OR j.body->>'date'>=$5)
         AND ($6='' OR j.body->>'date'<=$6)
         AND ($7='' OR j.account_id=$7 OR j.to_id=$7)
         AND ($9='' OR j.body->>'kind'=$9)
         AND ((j.owner=$1 AND NOT $2) OR (
              (e.body->>'visibility'='household' OR (NOT $2 AND e.body->>'visibility'='member' AND e.body->>'memberId'=$1))
          AND (a.body->>'visibility'='household' OR (NOT $2 AND a.body->>'visibility'='member' AND a.body->>'memberId'=$1))
          AND (j.to_id IS NULL OR b.body->>'visibility'='household' OR (NOT $2 AND b.body->>'visibility'='member' AND b.body->>'memberId'=$1))
         ))
       ORDER BY j.posted_at DESC,j.id DESC LIMIT $8`,
		actor, q.Get("scope") == "household", id, at, q.Get("from"), q.Get("to"), q.Get("accountId"), limit+1, q.Get("kind"))
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(page.Transactions) == limit {
			page.NextCursor = JournalCursor(page.Transactions[limit-1])
			break
		}
		var j JournalTransaction
		var raw, postings []byte
		var visibility, memberID string
		var archived bool
		if err = rows.Scan(&j.ID, &j.Owner, &j.PostedAt, &raw, &j.ReversalOf, &j.ReversedBy, &visibility, &memberID, &archived, &postings); err != nil {
			return page, err
		}
		if err = json.Unmarshal(raw, &j.JournalBody); err != nil {
			return page, err
		}
		j.Visibility, j.MemberID = visibility, memberID
		j.Postings = postings
		j.PostedAt = j.PostedAt.UTC()
		j.CanReverse = j.Owner == actor && j.ReversalOf == "" && j.ReversedBy == "" && !archived
		page.Transactions = append(page.Transactions, j)
	}
	return page, rows.Err()
}
