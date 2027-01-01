package games

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"lifeos/backend/internal/platform"
	"strconv"
	"time"
)

const sprintLength = 45 * time.Second

type sprintQuiz struct {
	prompt  string
	choices []string
	answer  int
}

// Both players see the same sequence at their own pace. The seed and answers
// never leave the server. Each submitted choice must refer to the current turn.
func sprintChallenge(game, seed string, turn int) (sprintQuiz, bool) {
	h := sha256.Sum256([]byte(seed + "/" + strconv.Itoa(turn)))
	a, b, k := 2+int(h[0])%18, 2+int(h[1])%11, 2+int(h[2])%8
	var q sprintQuiz
	var value int
	switch game {
	case "Arithmetic":
		switch h[3] % 3 {
		case 0:
			q.prompt, value = fmt.Sprintf("%d + %d", a*3, b), a*3+b
		case 1:
			q.prompt, value = fmt.Sprintf("%d − %d", a+b, b), a
		case 2:
			q.prompt, value = fmt.Sprintf("%d × %d", a, b), a*b
		}
	case "Percentages":
		q.prompt, value = fmt.Sprintf("%d%% of %d", 5*b, 20*a), a*b
	case "Common factors":
		q.prompt = fmt.Sprintf("Greatest common factor of %d and %d", a*k, b*k)
		for b != 0 {
			a, b = b, a%b
		}
		value = a * k
	case "Remainders":
		k += 2
		x := a*b + int(h[3])%k
		q.prompt, value = fmt.Sprintf("Remainder of %d ÷ %d", x, k), x%k
	case "Square sprint":
		q.prompt, value = fmt.Sprintf("%d²", a+3), (a+3)*(a+3)
	case "Parity":
		x := 100 + int(h[0])*3 + int(h[1])%12
		return sprintQuiz{fmt.Sprintf("%d", x), []string{"Even", "Odd"}, x % 2}, true
	case "Pattern lock":
		// Successive gaps increase by k.
		next := func(i int) int { return a + b*i + k*i*(i+1)/2 }
		q.prompt, value = fmt.Sprintf("%d · %d · %d · %d · ?", a, next(1), next(2), next(3)), next(4)
	default:
		return sprintQuiz{}, false
	}
	// Nearby answers, with a random position for the correct choice.
	q.answer = int(h[4]) % 4
	stride := 1 + int(h[5])%max(1, min(value/4, 12))
	q.choices = make([]string, 4)
	for i := range q.choices {
		offset := i - q.answer
		if value+offset*stride < 0 {
			offset += 4
		}
		if game == "Remainders" && value+offset*stride >= k {
			offset -= 4
		}
		q.choices[i] = strconv.Itoa(value + offset*stride)
	}
	return q, true
}

func mathSprint(a platform.AppRequest, q HobbyRequest) (any, error) {
	if len(q.ID) > 80 || len(q.Move) > 6 || q.Ply < 0 || (q.ID == "" && q.Move != "") {
		return nil, platform.Bad("Check race details")
	}
	if _, ok := sprintChallenge(q.Name, "", 0); !ok {
		return nil, platform.Bad("Choose a math duel")
	}
	// Matchmaking and turn commits share a short transaction lock so a join
	// from a second tab cannot enroll one member in two concurrent races.
	if _, err := a.Tx.ExecContext(a.Ctx, "SELECT pg_advisory_xact_lock(713492)"); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	ended := platform.Fields{"state": "ended"}
	if q.Move == "leave" {
		_, err := a.Tx.ExecContext(a.Ctx, `DELETE FROM hobby_sprint WHERE id=$1 AND game=$2 AND (host=$3 OR guest=$3) AND expires>$4`, q.ID, q.Name, a.ID, now)
		return ended, err
	}
	// Short heartbeat leases release abandoned games. Keep completed games
	// briefly so both clients can still read the final scores after a rematch.
	if _, err := a.Tx.ExecContext(a.Ctx, `DELETE FROM hobby_sprint WHERE expires<$1::timestamptz-interval '90 seconds'
        OR (expires>$1 AND (host_seen<$1::timestamptz-interval '18 seconds' OR guest_seen<$1::timestamptz-interval '18 seconds'))
        OR host NOT IN (SELECT id FROM (`+platform.HobbyPlayers+`) eligible)
        OR (guest IS NOT NULL AND guest NOT IN (SELECT id FROM (`+platform.HobbyPlayers+`) eligible))`, now); err != nil {
		return nil, err
	}
	var id, game, seed, host, guest, hostName, guestName string
	var start, readyA, readyB sql.NullTime
	var expires time.Time
	var plyA, plyB, scoreA, scoreB int
	// Empty id is an explicit join. Polls, answers and leave use an exact id
	// and can never join a different game after a timeout.
	err := a.Tx.QueryRowContext(a.Ctx, `SELECT s.id,s.game,s.seed,s.host,coalesce(s.guest,''),h.name,coalesce(g.name,''),
        s.started,s.expires,s.host_ply,s.guest_ply,s.host_score,s.guest_score,s.host_ready,s.guest_ready
        FROM hobby_sprint s JOIN members h ON h.id=s.host LEFT JOIN members g ON g.id=s.guest
        WHERE ($1<>'' AND s.id=$1 AND s.game=$2 AND (s.host=$3 OR s.guest=$3))
           OR ($1='' AND s.expires>$4 AND (s.host=$3 OR s.guest=$3 OR (s.guest IS NULL AND s.game=$2)))
        ORDER BY (s.host=$3 OR coalesce(s.guest=$3,false)) DESC, s.expires LIMIT 1 FOR UPDATE OF s`,
		q.ID, q.Name, a.ID, now).Scan(&id, &game, &seed, &host, &guest, &hostName, &guestName, &start, &expires, &plyA, &plyB, &scoreA, &scoreB, &readyA, &readyB)
	if errors.Is(err, sql.ErrNoRows) {
		if q.ID != "" {
			return ended, nil
		}
		id = platform.RandomID()
		_, err = a.Tx.ExecContext(a.Ctx, `INSERT INTO hobby_sprint(id,game,seed,host,expires,host_seen)
            VALUES($1,$2,$3,$4,$5,$6)`, id, q.Name, platform.RandomID(), a.ID, now.Add(2*time.Minute), now)
		return platform.Fields{"state": "waiting", "id": id}, err
	}
	if err != nil {
		return nil, err
	}
	if game != q.Name {
		return platform.Fields{"state": "busy", "game": game}, nil
	}
	if !start.Valid {
		if !expires.After(now) {
			return ended, nil
		}
		if host == a.ID {
			_, err = a.Tx.ExecContext(a.Ctx, "UPDATE hobby_sprint SET host_seen=$2 WHERE id=$1", id, now)
			return platform.Fields{"state": "waiting", "id": id}, err
		}
		start.Time = now.Add(3 * time.Second)
		expires = start.Time.Add(sprintLength)
		if _, err = a.Tx.ExecContext(a.Ctx, `UPDATE hobby_sprint SET guest=$2,started=$3,expires=$4,guest_seen=$5 WHERE id=$1`, id, a.ID, start.Time, expires, now); err != nil {
			return nil, err
		}
	}
	side, opponent, ply, score, rival, ready := "host", guestName, plyA, scoreA, scoreB, readyA
	if host != a.ID {
		side, opponent, ply, score, rival, ready = "guest", hostName, plyB, scoreB, scoreA, readyB
	}
	out := platform.Fields{"id": id, "opponent": opponent, "rival": rival, "score": score, "ply": ply}
	if !expires.After(now) {
		out["state"] = "finished"
		return out, nil
	}
	quiz, _ := sprintChallenge(game, seed, ply)
	if now.Before(start.Time) {
		out["state"] = "countdown"
		out["delay"] = start.Time.Sub(now).Milliseconds()
	} else {
		out["state"] = "playing"
		out["remaining"] = expires.Sub(now).Milliseconds()
		if q.Move != "" && q.Ply == ply && !now.Before(ready.Time) {
			index, e := strconv.Atoi(q.Move)
			if e != nil || index < 0 || index >= len(quiz.choices) {
				return nil, platform.Bad("Choose an answer")
			}
			out["answer"] = quiz.choices[quiz.answer]
			// A wrong guess costs one point. A short feedback delay prevents
			// button repeats from consuming the next question.
			if index == quiz.answer {
				score++
			} else {
				score--
			}
			ply++
			ready = sql.NullTime{Time: now.Add(500 * time.Millisecond), Valid: true}
			quiz, _ = sprintChallenge(game, seed, ply)
			out["score"], out["ply"] = score, ply
		}
		out["delay"] = max(int64(0), ready.Time.Sub(now).Milliseconds())
		out["prompt"], out["choices"] = quiz.prompt, quiz.choices
	}
	_, err = a.Tx.ExecContext(a.Ctx, "UPDATE hobby_sprint SET "+side+"_seen=$2,"+side+"_score=$3,"+side+"_ply=$4,"+side+"_ready=$5 WHERE id=$1", id, now, score, ply, ready)
	return out, err
}
