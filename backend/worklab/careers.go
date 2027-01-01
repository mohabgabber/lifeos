package worklab

import (
	"encoding/json"
	"lifeos/backend/careers_data"
	homemodel "lifeos/backend/home/model"
	"lifeos/backend/internal/platform"
	syncdatamodel "lifeos/backend/syncdata/model"
	worklabmodel "lifeos/backend/worklab/model"
	"net/http"
	"slices"
	"strings"
	"time"
)

type careerProfile struct {
	References  []homemodel.BrowserReference              `json:"references,omitempty"`
	Recruitment map[string]worklabmodel.CareerApplication `json:"recruitment,omitempty"`
	Jobs        []worklabmodel.CareerAppointment          `json:"jobs,omitempty"`
	Evidence    []worklabmodel.SkillAttempt               `json:"evidence,omitempty"`
	Version     int                                       `json:"version"`
	Done        map[string]int                            `json:"done"`
	Mistakes    map[string]int                            `json:"mistakes"`
	Assisted    map[string]bool                           `json:"assisted"`
	Wrong       map[string][]int                          `json:"wrong"`
	Notes       map[string]string                         `json:"notes"`
	Employer    map[string]string                         `json:"employer"`
	Salary      map[string]int                            `json:"salary"`
	Settings    map[string]bool                           `json:"settings"`
	Dates       map[string]string                         `json:"dates"`
	Last        string                                    `json:"last"`
}

func NewCareerProfile() careerProfile {
	return careerProfile{Done: map[string]int{}, Mistakes: map[string]int{}, Assisted: map[string]bool{}, Wrong: map[string][]int{}, Notes: map[string]string{}, Employer: map[string]string{}, Salary: map[string]int{}, Settings: map[string]bool{"motion": true, "haptics": true, "sound": true}, Dates: map[string]string{}}
}

func (p *careerProfile) eligible(track string, stage int) bool {
	for _, l := range worklabmodel.CareerLessons() {
		if l.Track == track && l.Stage < stage && p.Done[l.ID] == 0 {
			return false
		}
	}
	return true
}

func (p *careerProfile) grade(in worklabmodel.CareerInput, now time.Time) (platform.Fields, error) {
	var lesson worklabmodel.CareerLesson
	for _, l := range worklabmodel.CareerLessons() {
		if l.ID == in.ID {
			lesson = l
			break
		}
	}
	if lesson.ID == "" || len(in.Answers) != len(lesson.Questions) {
		return nil, platform.Bad("Complete each question before submitting.")
	}
	if !p.eligible(lesson.Track, lesson.Stage) {
		return nil, platform.Bad("Finish the earlier assignments in this track first.")
	}
	note := strings.TrimSpace(in.Note)
	if len([]rune(note)) < 12 || len(note) > 6000 {
		return nil, platform.Bad("Explain your decision in 12 characters or more, up to 6 KB.")
	}
	wrong := []int{}
	for i, q := range lesson.Questions {
		if in.Answers[i] < 0 || in.Answers[i] >= len(q.Options) {
			return nil, platform.Bad("Choose a valid answer.")
		}
		if in.Answers[i] != q.Answer {
			wrong = append(wrong, i)
		}
	}
	earned := 0
	p.Evidence = append(p.Evidence, worklabmodel.SkillAttempt{ID: in.ID, At: now.UTC(), Wrong: wrong, Help: in.Assisted, Note: string([]rune(note)[:min(300, len([]rune(note)))])})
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
	return platform.Fields{"correct": len(lesson.Questions) - len(wrong), "passed": len(wrong) == 0, "xp": earned}, nil
}

func (p *careerProfile) Configure(in worklabmodel.CareerInput) error {
	if in.Key == "remove-reference" {
		if p.Version != in.Version {
			return platform.Problem{Code: 409, Text: "Your assignments changed. Reload before removing a reference."}
		}
		i := slices.IndexFunc(p.References, func(v homemodel.BrowserReference) bool { return in.ID != "" && v.ID == in.ID })
		if i < 0 {
			return platform.Missing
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
			return platform.Bad("Unknown preference.")
		}
		p.Settings[k] = v
	}
	return nil
}

func careersWorkspace(a platform.AppRequest, op string, r *http.Request) (any, error) {
	if op == "checkpoint" {
		return syncdatamodel.ExperienceCheckpoints(a, r)
	}
	var in worklabmodel.CareerInput
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	if op == "bank" {
		return careerBank(a, in)
	}
	if op == "negotiation" {
		return worklabmodel.CareerNegotiation(a, in)
	}
	if op == "incubate" {
		return worklabmodel.CareerIncubation(a, in)
	}
	if op == "document" {
		if !slices.Contains([]string{"model", "notebook", "experiments", "desk", "portfolio", "workbook", "replay", "sheets", "science", "holdout", "runs", "world", "treasury", "bank", "reports", "archive"}, in.Key) {
			return nil, platform.Bad("Choose a workspace file.")
		}
		x, e := worklabmodel.CareerRow(a, in.Key, in.Content != nil)
		if e != nil {
			return nil, e
		}
		content := ""
		if in.Content != nil {
			if x.Version != in.Version {
				return nil, platform.Problem{Code: 409, Text: "This file has newer edits. Export your copy before reloading."}
			}
			content = *in.Content
			if !json.Valid([]byte(content)) {
				return nil, platform.Bad("Invalid file format.")
			}
			x, e = a.Save(x, content)
		} else if x.Version > 0 {
			e = json.Unmarshal(x.Data, &content)
		}
		if e != nil {
			return nil, e
		}
		return platform.Fields{"version": x.Version, "content": content}, nil
	}
	x, err := worklabmodel.CareerRow(a, "profile", op != "workspace" && op != "summary")
	if err != nil {
		return nil, err
	}
	p := NewCareerProfile()
	if x.Version > 0 {
		if e := json.Unmarshal(x.Data, &p); e != nil {
			return nil, e
		}
	}
	p.Version = x.Version
	result := platform.Fields{}
	switch op {
	case "summary":
		if !p.Settings["insights"] {
			return platform.Fields{"enabled": false}, nil
		}
		skills := map[string]int{}
		for _, l := range worklabmodel.CareerLessons() {
			if p.Done[l.ID] > 0 && !p.Assisted[l.ID] && len(p.Wrong[l.ID]) == 0 {
				skills[l.Skill]++
			}
		}
		return platform.Fields{"enabled": true, "skills": skills}, nil
	case "workspace":
		return platform.Fields{"profile": p, "series": careerdata.ECBRates, "missions": careerdata.Missions, "source": worklabmodel.CareerSource}, nil
	case "save":
		err = p.Configure(in)
	case "submit":
		result, err = p.grade(in, time.Now())
	default:
		return nil, platform.Missing
	}
	if err != nil {
		return nil, err
	}
	x, err = a.Save(x, p)
	if err != nil {
		return nil, err
	}
	p.Version = x.Version
	result["profile"] = p
	return result, nil
}
