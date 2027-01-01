package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

type academyStep struct {
	Target   string `json:"target,omitempty"`
	Archive  string `json:"archive,omitempty"`
	Criteria string `json:"criteria,omitempty"`
	Title    string `json:"title"`
	Area     string `json:"area"`
	Course   string `json:"course"`
	Done     bool   `json:"done"`
}
type academyPath struct {
	Title string        `json:"title"`
	Steps []academyStep `json:"steps"`
}

func (p academyPath) valid() bool {
	if !learnText(p.Title, 180) || len(p.Steps) < 1 || len(p.Steps) > 200 {
		return false
	}
	for _, s := range p.Steps {
		if !learnText(s.Title, 300) || len(s.Criteria) > 640 || s.Target != "" && (len(s.Target) > 220 || strings.ContainsAny(s.Target, "/\\\r\n\x00")) || s.Archive != "" && !learnID.MatchString(s.Archive) || s.Area == "Research" && (s.Archive == "") != (s.Target == "") {
			return false
		}
		switch s.Area {
		case "Courses", "Flashcards", "Assessment":
			if s.Course != "" && !learnID.MatchString(s.Course) {
				return false
			}
		case "Research", "Project", "Exercise":
			if s.Course != "" {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func academyAPI(a appRequest, r *http.Request) (any, error) {
	var in struct {
		Goal    studyGoal     `json:"goal"`
		Options *academyPrefs `json:"options"`
		Action  string        `json:"action"`

		Path academyPath `json:"path"`

		ID      string `json:"id"`
		Version int    `json:"version"`
		Cursor  string `json:"cursor"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	switch in.Action {
	case "studyPlan", "dailyCard":
		return a.studyPlan(in.Cursor, in.Action == "dailyCard")
	case "examGoal":
		return a.setStudyGoal(in.ID, in.Goal, in.Version)
	case "journey":
		return a.journey(in.Options)
	case "paths":
		list, next, err := a.items([]string{"academy-path"}, in.Cursor)
		if err != nil {
			return nil, err
		}
		for _, item := range list {
			if !item.Owned || item.Audience != "private" {
				return nil, forbidden
			}
		}
		return fields{"items": list, "next": next}, nil
	case "path", "deletePath":
		row := appItem{Kind: "academy-path", Audience: "private"}
		if in.ID != "" {
			old, e := a.get(in.ID, true)
			if e != nil || old.Kind != row.Kind || !old.Owned || old.Audience != "private" {
				return nil, missing
			}
			if old.Version != in.Version {
				return nil, problem{409, "This path changed. Open Paths again."}
			}
			if in.Action == "deletePath" {
				return done, a.erase(in.ID, in.Version)
			}
			row = old
		}
		if in.Action != "path" || !in.Path.valid() {
			return nil, bad("Add a name and at least one learning step")
		}
		saved, err := a.save(row, in.Path)
		if err == nil && row.Version > 0 {
			var prior academyPath
			if json.Unmarshal(row.Data, &prior) == nil {
				for i, step := range in.Path.Steps {
					if step.Done && i < len(prior.Steps) && !prior.Steps[i].Done && prior.Steps[i].Title == step.Title {
						saved.Award, err = a.studyReward("path", saved.ID+"/"+strconv.Itoa(i), 1)
						break
					}
				}
			}
		}
		return saved, err
	}
	return nil, bad("Choose a study action")
}
