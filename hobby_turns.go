package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

const hobbyTurnSchema = `
CREATE TABLE IF NOT EXISTS hobby_turns (
 id text PRIMARY KEY,
 host text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 guest text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 changed timestamptz NOT NULL DEFAULT now(),
 active boolean NOT NULL DEFAULT true,
 payload bytea NOT NULL,
 CHECK(host<>guest)
);
CREATE INDEX IF NOT EXISTS hobby_turns_host ON hobby_turns(host, active, changed DESC);
CREATE INDEX IF NOT EXISTS hobby_turns_guest ON hobby_turns(guest, active, changed DESC);
`

type turnGame struct {
	ID, Host, Guest, Game, Current, State string
	Round, Revision                       int
	Score                                 [2]int
	Expires                               int64
}

func (g turnGame) puzzle() (string, int) {
	seed := digest(g.ID + "/" + strconv.Itoa(g.Round))
	a := int(seed[0])%11 + 4
	b := int(seed[1])%9 + 2
	c := int(seed[2])%8 + 1
	if g.Game == "Patterns" {
		n := func(i int) int { return a + i*b + (i*(i-1)/2)*c }
		return fmt.Sprintf("Continue the sequence · %d, %d, %d, %d, ?", n(0), n(1), n(2), n(3)), n(4)
	}
	if g.Round%3 == 0 {
		return fmt.Sprintf("%d × %d + %d", a, b, c), a*b + c
	}
	if g.Round%3 == 1 {
		return fmt.Sprintf("%d%% of %d", 10*b, 10*a), a * b
	}
	return fmt.Sprintf("(%d + %d) × %d", a, b, c), (a + b) * c
}
func scanTurn(row interface{ Scan(...any) error }) (turnGame, error) {
	var id, host string
	var raw []byte
	var g turnGame
	if e := row.Scan(&id, &host, &raw); e != nil {
		return g, e
	}
	data, e := appSeal("hobbies", host, "turn/"+id, raw, false)
	if e != nil {
		return g, e
	}
	e = json.Unmarshal(data, &g)
	return g, e
}

func writeTurn(a appRequest, g turnGame, fresh bool) error {
	raw, e := json.Marshal(g)
	if e != nil {
		return e
	}
	box, e := appSeal("hobbies", g.Host, "turn/"+g.ID, raw, true)
	if e != nil {
		return e
	}
	if fresh {
		_, e = a.tx.ExecContext(a.ctx, "INSERT INTO hobby_turns(id,host,guest,payload) VALUES($1,$2,$3,$4)", g.ID, g.Host, g.Guest, box)
	} else {
		_, e = a.tx.ExecContext(a.ctx, "UPDATE hobby_turns SET changed=now(),payload=$2,active=$3 WHERE id=$1", g.ID, box, g.Current != "")
	}
	if e != nil {
		return e
	}
	if _, e = a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_notice WHERE app='hobbies' AND event='games-turn' AND subject=$1", digest(g.ID)); e != nil {
		return e
	}
	if g.Current != "" {
		_, e = a.tx.ExecContext(a.ctx, "INSERT INTO lifeos_notice(member,app,event,subject) VALUES($1,'hobbies','games-turn',$2)", g.Current, digest(g.ID))
	}
	return e
}

func hobbyTurns(a appRequest, q hobbyRequest) (any, error) {
	now := time.Now()
	if q.Action == "table" {
		expired, e := a.tx.QueryContext(a.ctx, `UPDATE hobby_turns SET active=false WHERE active AND (host=$1 OR guest=$1) AND changed < now()-interval '3 days' RETURNING id`, a.ID)
		if e != nil {
			return nil, e
		}
		keys := []string{}
		for expired.Next() {
			var id string
			if e = expired.Scan(&id); e != nil {
				expired.Close()
				return nil, e
			}
			keys = append(keys, digest(id))
		}
		expired.Close()
		if e = expired.Err(); e != nil {
			return nil, e
		}
		if len(keys) > 0 {
			if _, e = a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_notice WHERE app='hobbies' AND event='games-turn' AND subject=ANY($1)", keys); e != nil {
				return nil, e
			}
		}
		out, e := gameParticipants(a)
		if e != nil {
			return nil, e
		}
		rows, e := a.tx.QueryContext(a.ctx, `SELECT id,host,payload FROM hobby_turns WHERE host=$1 OR guest=$1 ORDER BY active DESC,changed DESC LIMIT 50`, a.ID)
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		list := []fields{}
		for rows.Next() {
			g, e := scanTurn(rows)
			if e != nil {
				return nil, e
			}
			if g.Current != "" && g.Expires < now.UnixMilli() {
				g.Current = ""
				g.State = "Expired"
			}
			data := fields{"match": g}
			if g.Current == a.ID && g.State == "Playing" {
				data["prompt"], _ = g.puzzle()
			}
			list = append(list, data)
		}
		out["turns"] = list
		return out, rows.Err()
	}
	fresh := q.Action == "challenge"
	g := turnGame{}
	var result fields = fields{}
	if fresh {
		if q.Opponent == a.ID || q.Opponent == "" || q.Name != "Arithmetic" && q.Name != "Patterns" {
			return nil, bad("Choose another player and game")
		}
		var id, name string
		if e := a.tx.QueryRowContext(a.ctx, hobbyPlayers+" AND m.id=$1", q.Opponent).Scan(&id, &name); e != nil {
			return nil, missing
		}
		if _, e := a.tx.ExecContext(a.ctx, "SELECT pg_advisory_xact_lock(8127056)"); e != nil {
			return nil, e
		}
		var exists bool
		if e := a.tx.QueryRowContext(a.ctx, `SELECT EXISTS(SELECT 1 FROM hobby_turns WHERE active AND changed>now()-interval '3 days' AND ((host=$1 AND guest=$2) OR (host=$2 AND guest=$1)))`, a.ID, id).Scan(&exists); e != nil {
			return nil, e
		}
		if exists {
			return nil, bad("Finish your current round first")
		}
		g = turnGame{ID: randomID(), Host: a.ID, Guest: id, Game: q.Name, Current: id, State: "Invited"}
	} else {
		var e error
		g, e = scanTurn(a.tx.QueryRowContext(a.ctx, `SELECT id,host,payload FROM hobby_turns WHERE id=$1 AND (host=$2 OR guest=$2) AND active FOR UPDATE`, q.ID, a.ID))
		if e != nil {
			return nil, missing
		}
		if g.Revision != q.Revision || g.Current == "" || g.Expires < now.UnixMilli() {
			return nil, problem{409, "This challenge changed or expired. Refresh the table."}
		}
		switch q.Action {
		case "closeTurn":
			g.State = "Closed"
			g.Current = ""
		case "acceptTurn":
			if a.ID != g.Guest || g.State != "Invited" {
				return nil, forbidden
			}
			g.State = "Playing"
			g.Current = g.Host
		case "submitTurn":
			if g.Current != a.ID || g.State != "Playing" {
				return nil, forbidden
			}
			n, e := strconv.Atoi(q.Move)
			if e != nil || n < 0 || n > 10000 {
				return nil, bad("Enter a whole number")
			}
			_, answer := g.puzzle()
			result["correct"] = answer == n
			result["solution"] = answer
			if n == answer {
				g.Score[g.Round%2]++
			}
			g.Round++
			g.Current = g.Guest
			if g.Round%2 == 0 {
				g.Current = g.Host
			}
			if g.Round == 10 {
				g.Current = ""
				g.State = "Finished"
			}
		default:
			return nil, missing
		}
	}
	g.Expires = now.Add(72 * time.Hour).UnixMilli()
	g.Revision++
	return result, writeTurn(a, g, fresh)
}
