package games

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"lifeos/backend/internal/platform"
	"strings"
	"time"
)

const arenaSchema = `
CREATE TABLE IF NOT EXISTS hobby_sprint(
 id text PRIMARY KEY, game text NOT NULL, seed text NOT NULL,
 host text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 guest text REFERENCES members(id) ON DELETE CASCADE CHECK(guest<>host),
 started timestamptz, expires timestamptz NOT NULL,
 host_seen timestamptz NOT NULL, guest_seen timestamptz,
 host_ply int NOT NULL DEFAULT 0, guest_ply int NOT NULL DEFAULT 0,
 host_score int NOT NULL DEFAULT 0, guest_score int NOT NULL DEFAULT 0,
 host_ready timestamptz, guest_ready timestamptz);
CREATE TABLE IF NOT EXISTS hobby_scores(owner text PRIMARY KEY REFERENCES members(id),points int NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS hobby_duel(id text PRIMARY KEY, host text NOT NULL REFERENCES members(id), guest text REFERENCES members(id), started timestamptz,expires timestamptz NOT NULL DEFAULT now()+interval '3 minutes', left_score int DEFAULT 0,right_score int DEFAULT 0);
CREATE TABLE IF NOT EXISTS hobby_reminders(owner text PRIMARY KEY REFERENCES members(id) ON DELETE CASCADE, hour int NOT NULL CHECK(hour BETWEEN 0 AND 23),zone text NOT NULL, due timestamptz NOT NULL);
`

type CareerStats struct {
	XP     int
	Day    map[string]int
	Skills map[string]int
	Best   map[string]int
	Last   string
}

func career(a platform.AppRequest, log []HobbyAttempt) (CareerStats, error) {
	var c CareerStats
	item, e := a.Personal("career", "")
	if e != nil {
		return c, e
	}
	c.Day = map[string]int{}
	c.Skills = map[string]int{}
	c.Best = map[string]int{}
	if item.Version > 0 {
		if e = json.Unmarshal(item.Data, &c); e != nil {
			return c, e
		}
	}
	n := 0
	for n < len(log) && log[n].ID != c.Last {
		n++
	}
	if n == 0 {
		return c, nil
	}
	for i := n - 1; i >= 0; i-- {
		x := log[i]
		day := time.UnixMilli(x.At).UTC().Format("2006-01-02")
		key := x.Drill
		if _, ok := c.Skills[key]; !ok && len(c.Skills) >= 360 {
			key = x.Topic
		}
		pct := 100 * x.Correct / x.Total
		xp := 1 + pct/20
		if pct > c.Best[key] {
			xp += 5
			c.Best[key] = pct
		}
		if c.Day[day] == 0 {
			xp += 10
		}
		xp = max(0, min(xp, 180-c.Day[day]))
		c.Day[day] += xp
		c.Skills[key] += xp
		c.XP += xp
		c.Last = x.ID
	}
	if _, e = a.Save(item, c); e == nil {
		_, e = a.Tx.ExecContext(a.Ctx, "UPDATE hobby_scores SET points=$2 WHERE owner=$1", a.ID, c.XP)
	}
	return c, e
}

func hobbyArena(a platform.AppRequest, q HobbyRequest) (any, error) {
	switch q.Action {
	case "challenge", "table", "acceptTurn", "closeTurn", "submitTurn":
		return hobbyTurns(a, q)
	case "race":
		return mathSprint(a, q)
	case "remind":
		if q.Ply < 0 {
			_, e := a.Tx.ExecContext(a.Ctx, "DELETE FROM hobby_reminders WHERE owner=$1", a.ID)
			return platform.Done, e
		}
		if q.Ply > 23 || len(q.Name) > 64 || q.Name == "" {
			return nil, platform.Bad("Check reminder time")
		}
		zone, e := time.LoadLocation(q.Name)
		if e != nil {
			return nil, platform.Bad("Choose your time zone")
		}
		now := time.Now().In(zone)
		due := time.Date(now.Year(), now.Month(), now.Day(), q.Ply, 0, 0, 0, zone)
		if !due.After(now) {
			due = due.AddDate(0, 0, 1)
		}
		_, e = a.Tx.ExecContext(a.Ctx, "INSERT INTO hobby_reminders(owner,hour,zone,due) VALUES($1,$2,$3,$4) ON CONFLICT(owner) DO UPDATE SET hour=excluded.hour,zone=excluded.zone,due=excluded.due", a.ID, q.Ply, q.Name, due)
		return platform.Done, e
	case "duel", "answer", "leave":
		return signalDuel(a, q)
	case "board", "share", "hide":
		if q.Action == "hide" {
			if _, err := a.Tx.ExecContext(a.Ctx, "DELETE FROM hobby_scores WHERE owner=$1", a.ID); err != nil {
				return nil, err
			}
		}
		if q.Action == "share" {
			x, e := a.Personal("career", "")
			if e != nil {
				return nil, e
			}
			var c CareerStats
			if x.Version > 0 {
				if e = json.Unmarshal(x.Data, &c); e != nil {
					return nil, e
				}
			}
			if _, e = a.Tx.ExecContext(a.Ctx, "INSERT INTO hobby_scores(owner,points) VALUES($1,$2) ON CONFLICT DO NOTHING", a.ID, c.XP); e != nil {
				return nil, e
			}
		}
		list, e := a.Tx.QueryContext(a.Ctx, "SELECT x.name,s.points,s.owner=$1 FROM hobby_scores s JOIN ("+platform.HobbyPlayers+") x ON x.id=s.owner ORDER BY points DESC", a.ID)
		if e != nil {
			return nil, e
		}
		defer list.Close()
		out := []platform.Fields{}
		for list.Next() {
			var name string
			var xp int
			var me bool
			if e = list.Scan(&name, &xp, &me); e != nil {
				return nil, e
			}
			out = append(out, platform.Fields{"name": name, "xp": xp, "me": me})
		}
		return platform.Fields{"scores": out}, list.Err()
	}
	return nil, platform.Missing
}

func signalDuel(a platform.AppRequest, q HobbyRequest) (any, error) {
	if _, e := a.Tx.ExecContext(a.Ctx, "SELECT pg_advisory_xact_lock(713491)"); e != nil {
		return nil, e
	}
	if _, e := a.Tx.ExecContext(a.Ctx, "DELETE FROM hobby_duel WHERE expires<now()"); e != nil {
		return nil, e
	}
	if q.Action == "leave" {
		_, e := a.Tx.ExecContext(a.Ctx, "DELETE FROM hobby_duel WHERE host=$1 OR guest=$1", a.ID)
		return platform.Done, e
	}
	var id, host string
	var start sql.NullTime
	var l, r int
	e := a.Tx.QueryRowContext(a.Ctx, "SELECT id,host,started,left_score,right_score FROM hobby_duel WHERE host=$1 OR guest=$1 OR guest IS NULL ORDER BY (host=$1 OR coalesce(guest=$1,false)) DESC LIMIT 1 FOR UPDATE", a.ID).Scan(&id, &host, &start, &l, &r)
	if errors.Is(e, sql.ErrNoRows) {
		if q.Action != "duel" {
			return nil, platform.Missing
		}
		id = platform.RandomID()
		host = a.ID
		_, e = a.Tx.ExecContext(a.Ctx, "INSERT INTO hobby_duel(id,host) VALUES($1,$2)", id, a.ID)
	} else if e == nil && !start.Valid && host != a.ID && q.Action == "duel" {
		e = a.Tx.QueryRowContext(a.Ctx, "UPDATE hobby_duel SET guest=$2,started=now(),expires=now()+interval '3 minutes' WHERE id=$1 RETURNING started", id, a.ID).Scan(&start)
	}
	if e != nil {
		return nil, e
	}
	if !start.Valid {
		return platform.Fields{"waiting": true}, nil
	}
	mine, other, col := l, r, "left_score"
	if host != a.ID {
		mine, other, col = r, l, "right_score"
	}
	next := func() string {
		h := platform.Digest(id + "/" + strings.Repeat(".", mine))
		return string(kochSequence[int(h[0]+h[2])%len(kochSequence)])
	}
	left := max(0, int(60-time.Since(start.Time).Seconds()))
	if q.Action == "answer" && q.ID == id && left > 0 && mine < 60 && q.Ply == mine && next() == q.Move {
		if _, e = a.Tx.ExecContext(a.Ctx, "UPDATE hobby_duel SET "+col+"="+col+"+1 WHERE id=$1", id); e != nil {
			return nil, e
		}
		mine++
	}
	return platform.Fields{"id": id, "score": mine, "rival": other, "left": left, "signal": next()}, nil
}

const hobbyEnabled = ` JOIN members m ON m.id=h.owner AND m.active LEFT JOIN lifeos_access l ON l.member=m.id LEFT JOIN lifeos_app_policy p ON p.member=m.id AND p.app='hobbies' WHERE NOT coalesce(l.restricted,false) AND (m.role='owner' OR coalesce(p.enabled,true)) `

func HobbyWorker(s *platform.Server, ctx context.Context) {
	practiceReminders(s, ctx)
}

func practiceReminders(s *platform.Server, ctx context.Context) {
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
		_, _ = s.Db.ExecContext(ctx, `WITH ready AS (UPDATE hobby_reminders r SET due=(((now() AT TIME ZONE r.zone)::date+1)+r.hour*interval '1 hour') AT TIME ZONE r.zone WHERE r.owner IN (SELECT h.owner FROM hobby_reminders h`+hobbyEnabled+`AND h.due<=now()) AND r.due<=now() RETURNING r.owner)
 INSERT INTO lifeos_notice(member,app,event,subject) SELECT owner,'hobbies','practice-due',current_date::text FROM ready ON CONFLICT DO NOTHING`)
	}
}
