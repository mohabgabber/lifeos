package main

import (
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

//go:embed careers_data/missions.json
var careerCurriculum json.RawMessage

//go:embed careers_data/ecb.json
var careerRates json.RawMessage

const careerSource = "European Central Bank · Euro foreign exchange reference rates · 4 Jan 1999 – 31 Dec 2025 · units per EUR"

type careerQuestion struct {
	Prompt, Explanation, Hint string
	Options                   []string
	Answer                    int
}
type careerLesson struct {
	ID, Track, Skill, Title, Lesson, Assignment, Tool string
	Stage                                             int
	Questions                                         []careerQuestion
}

var careerLessons = sync.OnceValue(func() []careerLesson {
	var lessons []careerLesson
	if err := json.Unmarshal(careerCurriculum, &lessons); err != nil {
		panic(err)
	}
	return lessons
})

type careerInput struct {
	ID, Track, Employer, Note, Key string
	Answers                        []int
	Assisted                       bool
	Settings                       map[string]bool
	Content                        *string
	Version                        int
	Salary                         int
}

type careerProfile struct {
	References  []browserReference           `json:"references,omitempty"`
	Recruitment map[string]careerApplication `json:"recruitment,omitempty"`
	Jobs        []careerAppointment          `json:"jobs,omitempty"`
	Evidence    []skillAttempt               `json:"evidence,omitempty"`
	Version     int                          `json:"version"`
	Done        map[string]int               `json:"done"`
	Mistakes    map[string]int               `json:"mistakes"`
	Assisted    map[string]bool              `json:"assisted"`
	Wrong       map[string][]int             `json:"wrong"`
	Notes       map[string]string            `json:"notes"`
	Employer    map[string]string            `json:"employer"`
	Salary      map[string]int               `json:"salary"`
	Settings    map[string]bool              `json:"settings"`
	Dates       map[string]string            `json:"dates"`
	Last        string                       `json:"last"`
}

func newCareerProfile() careerProfile {
	return careerProfile{Done: map[string]int{}, Mistakes: map[string]int{}, Assisted: map[string]bool{}, Wrong: map[string][]int{}, Notes: map[string]string{}, Employer: map[string]string{}, Salary: map[string]int{}, Settings: map[string]bool{"motion": true, "haptics": true, "sound": true}, Dates: map[string]string{}}
}

// One deterministic private row per member and document. Concurrent first saves
// contend on the same primary key. Later edits require the version read by the editor.
func careerRow(a appRequest, key string, write bool) (appItem, error) {
	h := sha256.Sum256([]byte("careers/" + a.ID + "/" + key))
	id := base64.RawURLEncoding.EncodeToString(h[:])
	x, err := a.get(id, write)
	if errors.Is(err, sql.ErrNoRows) {
		return appItem{ID: id, Kind: key, Audience: "private"}, nil
	}
	if err != nil {
		return x, err
	}
	if !x.Owned || x.Audience != "private" || x.Kind != key {
		return x, forbidden
	}
	return x, nil
}

func (p *careerProfile) eligible(track string, stage int) bool {
	for _, l := range careerLessons() {
		if l.Track == track && l.Stage < stage && p.Done[l.ID] == 0 {
			return false
		}
	}
	return true
}

func (p *careerProfile) grade(in careerInput, now time.Time) (fields, error) {
	var lesson careerLesson
	for _, l := range careerLessons() {
		if l.ID == in.ID {
			lesson = l
			break
		}
	}
	if lesson.ID == "" || len(in.Answers) != len(lesson.Questions) {
		return nil, bad("Complete each question before submitting.")
	}
	if !p.eligible(lesson.Track, lesson.Stage) {
		return nil, bad("Finish the earlier assignments in this track first.")
	}
	note := strings.TrimSpace(in.Note)
	if len([]rune(note)) < 12 || len(note) > 6000 {
		return nil, bad("Explain your decision in 12 characters or more, up to 6 KB.")
	}
	wrong := []int{}
	for i, q := range lesson.Questions {
		if in.Answers[i] < 0 || in.Answers[i] >= len(q.Options) {
			return nil, bad("Choose a valid answer.")
		}
		if in.Answers[i] != q.Answer {
			wrong = append(wrong, i)
		}
	}
	earned := 0
	p.Evidence = append(p.Evidence, skillAttempt{in.ID, now.UTC(), wrong, in.Assisted, string([]rune(note)[:min(300, len([]rune(note)))])})
	if len(p.Evidence) > 300 {
		p.Evidence = p.Evidence[len(p.Evidence)-300:]
	}
	p.Last = lesson.ID
	if len(wrong) > 0 {
		p.Mistakes[in.ID]++
		p.Wrong[in.ID] = wrong
	} else {
		delete(p.Wrong, in.ID)
		if p.Done[in.ID] == 0 {
			earned = 100 + lesson.Stage*25
			if in.Assisted {
				earned = earned * 3 / 4
			}
			p.Done[in.ID] = earned
			p.Notes[in.ID] = note
			p.Assisted[in.ID] = in.Assisted
			p.Dates[in.ID] = now.UTC().Format(time.RFC3339)
		}
	}
	return fields{"correct": len(lesson.Questions) - len(wrong), "passed": len(wrong) == 0, "xp": earned}, nil
}

func (p *careerProfile) configure(in careerInput) error {
	if in.Key == "remove-reference" {
		if p.Version != in.Version {
			return problem{409, "Your assignments changed. Reload before removing a reference."}
		}
		i := slices.IndexFunc(p.References, func(v browserReference) bool { return in.ID != "" && v.ID == in.ID })
		if i < 0 {
			return missing
		}
		p.References = slices.Delete(p.References, i, i+1)
		return nil
	}
	if in.Employer != "" {
		if err := p.recruit(in, time.Now().UTC()); err != nil {
			return err
		}
	}
	for k, v := range in.Settings {
		if !slices.Contains([]string{"sound", "motion", "haptics", "insights"}, k) {
			return bad("Unknown preference.")
		}
		p.Settings[k] = v
	}
	return nil
}

func careersWorkspace(a appRequest, op string, r *http.Request) (any, error) {
	if op == "checkpoint" {
		return experienceCheckpoints(a, r)
	}
	var in careerInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if op == "bank" {
		return careerBank(a, in)
	}
	if op == "negotiation" {
		return careerNegotiation(a, in)
	}
	if op == "incubate" {
		return careerIncubation(a, in)
	}
	if op == "document" {
		if !slices.Contains([]string{"model", "notebook", "experiments", "desk", "portfolio", "workbook", "replay", "sheets", "science", "holdout", "runs", "world", "treasury", "bank", "reports", "archive"}, in.Key) {
			return nil, bad("Choose a workspace file.")
		}
		x, e := careerRow(a, in.Key, in.Content != nil)
		if e != nil {
			return nil, e
		}
		content := ""
		if in.Content != nil {
			if x.Version != in.Version {
				return nil, problem{409, "This file has newer edits. Export your copy before reloading."}
			}
			content = *in.Content
			if !json.Valid([]byte(content)) {
				return nil, bad("Invalid file format.")
			}
			x, e = a.save(x, content)
		} else if x.Version > 0 {
			e = json.Unmarshal(x.Data, &content)
		}
		if e != nil {
			return nil, e
		}
		return fields{"version": x.Version, "content": content}, nil
	}
	x, err := careerRow(a, "profile", op != "workspace" && op != "summary")
	if err != nil {
		return nil, err
	}
	p := newCareerProfile()
	if x.Version > 0 {
		if e := json.Unmarshal(x.Data, &p); e != nil {
			return nil, e
		}
	}
	p.Version = x.Version
	result := fields{}
	switch op {
	case "summary":
		if !p.Settings["insights"] {
			return fields{"enabled": false}, nil
		}
		skills := map[string]int{}
		for _, l := range careerLessons() {
			if p.Done[l.ID] > 0 && !p.Assisted[l.ID] && len(p.Wrong[l.ID]) == 0 {
				skills[l.Skill]++
			}
		}
		return fields{"enabled": true, "skills": skills}, nil
	case "workspace":
		return fields{"profile": p, "series": careerRates, "missions": careerCurriculum, "source": careerSource}, nil
	case "save":
		err = p.configure(in)
	case "submit":
		result, err = p.grade(in, time.Now())
	default:
		return nil, missing
	}
	if err != nil {
		return nil, err
	}
	x, err = a.save(x, p)
	if err != nil {
		return nil, err
	}
	p.Version = x.Version
	result["profile"] = p
	return result, nil
}

type skillAttempt struct {
	ID    string
	At    time.Time
	Wrong []int
	Help  bool
	Note  string
}
