package games

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	"lifeos/backend/storage"
	syncdatamodel "lifeos/backend/syncdata/model"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

const HobbySchema = hobbyTurnSchema + morseSchema + arenaSchema

type HobbyAttempt struct {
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
func updateKoch(course []HobbyAttempt, p HobbyAttempt) []HobbyAttempt {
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
	grade := HobbyAttempt{ID: p.ID, Topic: p.Topic, Drill: p.Drill, Level: p.Level, Signal: p.Signal, Correct: p.Correct, Total: 1, At: p.At}
	return append([]HobbyAttempt{grade}, course[:min(9, len(course))]...)
}

var practiceSignal = regexp.MustCompile(`^[A-Z0-9.,?/=+@!:();-]{1,6}$`)

type HobbyRequest struct {
	Attempt   HobbyAttempt    `json:"attempt"`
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

func HobbyRoutes(s *platform.Server, register func(string, platform.Endpoint)) {
	register("GET /api/v1/hobbies/wire", platform.BindEndpoint(s, morseSocket))
	register("POST /api/v1/hobbies/alert-key", platform.BindEndpoint(s, morseAlerts))
	storage.RegisterApp(s, register, "hobbies", strings.Fields("practice arena checkpoint"), platform.BindApp(s, hobbiesAPI))
}

func hobbiesAPI(s *platform.Server, a platform.AppRequest, op string, r *http.Request) (any, error) {
	if op == "checkpoint" {
		return syncdatamodel.ExperienceCheckpoints(a, r)
	}
	var in HobbyRequest
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	switch op {
	case "arena":
		if in.Action == "audio" {
			m, e := s.AppPolicy(a.Ctx, a.Tx, platform.AppSession{Member: a.Member, App: "music", Session: a.Session})
			if e != nil {
				return nil, e
			}
			if e = m.Check(); e != nil {
				return nil, e
			}
			return morseLesson(platform.AppRequest{Ctx: a.Ctx, Tx: a.Tx, AppSession: m}, in)
		}
		return hobbyArena(a, in)
	case "practice":
		x, e := a.Personal("practice", "")
		if e != nil {
			return nil, e
		}
		log := []HobbyAttempt{}
		if x.Version > 0 {
			if e = json.Unmarshal(x.Data, &log); e != nil {
				return nil, e
			}
		}
		var checkpoint platform.AppItem
		var course []HobbyAttempt
		if in.Action != "record" || in.Attempt.Drill == "Koch quiz" {
			checkpoint, e = a.Personal("koch", "")
			if e != nil {
				return nil, e
			}
			course = []HobbyAttempt{}
			if checkpoint.Version > 0 {
				if e = json.Unmarshal(checkpoint.Data, &course); e != nil {
					return nil, e
				}
			}
		}
		// Keep the session grouping key inside the encrypted history. Clients
		// receive only a comparison result, never a transferable identifier.
		group := platform.Digest("hobbies/reaction/" + a.Session)
		if in.Action == "record" {
			p := in.Attempt
			p.Comparison, p.SameSession = "", false
			if p.Input != "" {
				if p.Topic != "Lab" || p.Drill != "Reaction" || p.Total != 1 || !slices.Contains([]string{"touch", "mouse", "keyboard", "pen", "other"}, p.Input) {
					return nil, platform.Bad("Check the reaction input")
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
				return nil, platform.Bad("Check the practice signal")
			}
			if p.Drill == "Koch quiz" && (p.Topic != "Morse" || len(p.Signal) != 1 || p.Level < 1 || p.Level > maxLevel || !strings.Contains(kochSequence[:p.Level+1], p.Signal)) {
				return nil, platform.Bad("Check the quiz signal")
			}
			if !slices.Contains([]string{"Morse", "Lab"}, p.Topic) || p.ID == "" || len(p.ID) > 96 || strings.TrimSpace(p.Drill) == "" || len(p.Drill) > 126 || p.Total < 1 || p.Total > 1000 || p.Correct < 0 || p.Correct > p.Total || p.Level < 1 || p.Level > maxLevel || len(p.Review) > 600 || p.Millis < 0 || p.Millis > 86400000 {
				return nil, platform.Bad("Check the practice result")
			}
			p.At = time.Now().UnixMilli()
			duplicate := func(v HobbyAttempt) bool { return v.ID == p.ID }
			if !slices.ContainsFunc(log, duplicate) && !slices.ContainsFunc(course, duplicate) {
				log = append([]HobbyAttempt{p}, log[:min(len(log), 499)]...)
				if _, e = a.Save(x, log); e != nil {
					return nil, e
				}
				if p.Drill == "Koch quiz" {
					course = updateKoch(course, p)
					if course[0].ID == p.ID {
						if _, e = a.Save(checkpoint, course); e != nil {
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
		out := platform.Fields{"attempts": log, "progress": progress}
		if course != nil {
			out["course"] = course
		}
		return out, nil
	}
	return nil, platform.Missing
}

func gameParticipants(a platform.AppRequest) (platform.Fields, error) {
	people := map[string]string{}
	rows, e := a.Tx.QueryContext(a.Ctx, platform.HobbyPlayers)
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
	return platform.Fields{"players": people, "now": time.Now().UnixMilli(), "me": a.ID}, nil
}
