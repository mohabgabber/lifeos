package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

const hobbySchema = hobbyTurnSchema + morseSchema + arenaSchema

type hobbyAttempt struct {
	ID          string `json:"id"`
	Topic       string `json:"topic"`
	Drill       string `json:"drill"`
	Level       int    `json:"level"`
	Correct     int    `json:"correct"`
	Total       int    `json:"total"`
	Millis      int    `json:"millis"`
	Review      string `json:"review"`
	Signal      string `json:"signal,omitempty"`
	At          int64  `json:"at"`
	Input       string `json:"input,omitempty"`
	Timed       bool   `json:"timed,omitempty"`
	Comparison  string `json:"comparison,omitempty"`
	SameSession bool   `json:"sameSession,omitempty"`
}

const kochSequence = "KMURESNAPTLWI.JZ=FOY,VG5/Q9H38B?427C1D60X"

// Keep the highest quiz level independent of the rolling practice log.
// A delayed answer from another device cannot undo a completed level.
func updateKoch(course []hobbyAttempt, p hobbyAttempt) []hobbyAttempt {
	if len(course) > 0 {
		level := course[0].Level
		if p.Level < level {
			return course
		}
		if p.Level > level {
			course = nil
		} else if len(course) == 10 {
			hits := 0
			latest := false
			for _, v := range course {
				hits += v.Correct
				if v.Correct == 1 && v.Signal == kochSequence[level:level+1] {
					latest = true
				}
			}
			if hits >= 9 && latest {
				return course
			}
		}
	}
	grade := hobbyAttempt{ID: p.ID, Topic: p.Topic, Drill: p.Drill, Level: p.Level, Signal: p.Signal, Correct: p.Correct, Total: 1, At: p.At}
	return append([]hobbyAttempt{grade}, course[:min(9, len(course))]...)
}

var practiceSignal = regexp.MustCompile(`^[A-Z0-9.,?/=+@!:();-]{1,6}$`)

type hobbyRequest struct {
	Attempt   hobbyAttempt    `json:"attempt"`
	Name      string          `json:"name"`
	Game      json.RawMessage `json:"game"`
	Action    string          `json:"action"`
	ID        string          `json:"id"`
	Move      string          `json:"move"`
	Minutes   int             `json:"minutes"`
	Increment int             `json:"increment"`
	Opponent  string          `json:"opponent"`
	Ply       int             `json:"ply"`
	Revision  int             `json:"revision"`
}

func (s *server) hobbyRoutes(register func(string, endpoint)) {
	register("GET /api/v1/hobbies/wire", s.morseSocket)
	register("POST /api/v1/hobbies/alert-key", s.morseAlerts)
	s.registerApp(register, "hobbies", strings.Fields("practice arena checkpoint"), s.hobbiesAPI)
}
func (s *server) hobbiesAPI(a appRequest, op string, r *http.Request) (any, error) {
	if op == "checkpoint" {
		return experienceCheckpoints(a, r)
	}
	var in hobbyRequest
	if e := decode(r, &in); e != nil {
		return nil, e
	}
	switch op {
	case "arena":
		if in.Action == "audio" {
			m, e := s.appPolicy(a.ctx, a.tx, appSession{member: a.member, App: "music", Session: a.Session})
			if e != nil {
				return nil, e
			}
			if e = m.check(); e != nil {
				return nil, e
			}
			return morseLesson(appRequest{a.ctx, a.tx, m}, in)
		}
		return hobbyArena(a, in)
	case "practice":
		x, e := a.personal("practice", "")
		if e != nil {
			return nil, e
		}
		log := []hobbyAttempt{}
		if x.Version > 0 {
			if e = json.Unmarshal(x.Data, &log); e != nil {
				return nil, e
			}
		}
		var checkpoint appItem
		var course []hobbyAttempt
		if in.Action != "record" || in.Attempt.Drill == "Koch quiz" {
			checkpoint, e = a.personal("koch", "")
			if e != nil {
				return nil, e
			}
			course = []hobbyAttempt{}
			if checkpoint.Version > 0 {
				if e = json.Unmarshal(checkpoint.Data, &course); e != nil {
					return nil, e
				}
			}
		}
		// Keep the session grouping key inside the encrypted history. Clients
		// receive only a comparison result, never a transferable identifier.
		group := digest("hobbies/reaction/" + a.Session)
		if in.Action == "record" {
			p := in.Attempt
			p.Comparison, p.SameSession = "", false
			if p.Input != "" {
				if p.Topic != "Lab" || p.Drill != "Reaction" || p.Total != 1 || !slices.Contains([]string{"touch", "mouse", "keyboard", "pen", "other"}, p.Input) {
					return nil, bad("Check the reaction input")
				}
				p.Comparison = group
			}
			if p.Topic != "Lab" {
				p.Timed = false
			}
			maxLevel := 30
			if p.Topic == "Morse" {
				maxLevel = len(kochSequence) - 1
			}
			if p.Signal != "" && (p.Topic != "Morse" || p.Total != 1 || !practiceSignal.MatchString(p.Signal)) {
				return nil, bad("Check the practice signal")
			}
			if p.Drill == "Koch quiz" && (p.Topic != "Morse" || len(p.Signal) != 1 || p.Level < 1 || p.Level > maxLevel || !strings.Contains(kochSequence[:p.Level+1], p.Signal)) {
				return nil, bad("Check the quiz signal")
			}
			if !slices.Contains([]string{"Morse", "Lab"}, p.Topic) || p.ID == "" || len(p.ID) > 96 || strings.TrimSpace(p.Drill) == "" || len(p.Drill) > 126 || p.Total < 1 || p.Total > 1000 || p.Correct < 0 || p.Correct > p.Total || p.Level < 1 || p.Level > maxLevel || len(p.Review) > 600 || p.Millis < 0 || p.Millis > 86400000 {
				return nil, bad("Check the practice result")
			}
			p.At = time.Now().UnixMilli()
			duplicate := func(v hobbyAttempt) bool { return v.ID == p.ID }
			if !slices.ContainsFunc(log, duplicate) && !slices.ContainsFunc(course, duplicate) {
				log = append([]hobbyAttempt{p}, log[:min(len(log), 499)]...)
				if _, e = a.save(x, log); e != nil {
					return nil, e
				}
				if p.Drill == "Koch quiz" {
					course = updateKoch(course, p)
					if course[0].ID == p.ID {
						if _, e = a.save(checkpoint, course); e != nil {
							return nil, e
						}
					}
				}
			}
		}
		for i := range log {
			log[i].SameSession = log[i].Input != "" && log[i].Comparison == group
			log[i].Comparison = ""
		}
		progress, e := career(a, log)
		if e != nil {
			return nil, e
		}
		out := fields{"attempts": log, "progress": progress}
		if course != nil {
			out["course"] = course
		}
		return out, nil
	}
	return nil, missing
}

const hobbyPlayers = `SELECT m.id,m.name FROM members m LEFT JOIN lifeos_app_policy p ON m.id=p.member AND p.app='hobbies'
 LEFT JOIN lifeos_access l ON m.id=l.member WHERE m.active AND (m.role='owner' OR coalesce(p.enabled,NOT coalesce(l.restricted,false)))`

func gameParticipants(a appRequest) (fields, error) {
	people := map[string]string{}
	rows, e := a.tx.QueryContext(a.ctx, hobbyPlayers)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if e = rows.Scan(&id, &name); e != nil {
			return nil, e
		}
		people[id] = name
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	return fields{"players": people, "now": time.Now().UnixMilli(), "me": a.ID}, nil
}
