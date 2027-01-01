package model

import (
	"strings"
)

type AcademyStep struct {
	Target   string `json:"target,omitempty"`
	Archive  string `json:"archive,omitempty"`
	Criteria string `json:"criteria,omitempty"`
	Title    string `json:"title"`
	Area     string `json:"area"`
	Course   string `json:"course"`
	Done     bool   `json:"done"`
}

type AcademyPath struct {
	Title string        `json:"title"`
	Steps []AcademyStep `json:"steps"`
}

func (p AcademyPath) Valid() bool {
	if !LearnText(p.Title, 180) || len(p.Steps) < 1 || len(p.Steps) > 200 {
		return false
	}
	for _, s := range p.Steps {
		if !LearnText(s.Title, 300) || len(s.Criteria) > 640 || s.Target != "" && (len(s.Target) > 220 || strings.ContainsAny(s.Target, "/\\\r\n\x00")) || s.Archive != "" && !LearnID.MatchString(s.Archive) || s.Area == "Research" && (s.Archive == "") != (s.Target == "") {
			return false
		}
		switch s.Area {
		case "Courses", "Flashcards", "Assessment":
			if s.Course != "" && !LearnID.MatchString(s.Course) {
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
