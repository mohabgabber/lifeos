package academy

import (
	"encoding/json"
	academymodel "lifeos/backend/academy/model"
	"lifeos/backend/internal/platform"
	"net/http"
	"strconv"
)

func academyAPI(a platform.AppRequest, r *http.Request) (any, error) {
	var in struct {
		Goal    academymodel.StudyGoal     `json:"goal"`
		Options *academymodel.AcademyPrefs `json:"options"`
		Action  string                     `json:"action"`

		Path academymodel.AcademyPath `json:"path"`

		ID      string `json:"id"`
		Version int    `json:"version"`
		Cursor  string `json:"cursor"`
	}
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	switch in.Action {
	case "studyPlan", "dailyCard":
		return StudyPlan(a, in.Cursor, in.Action == "dailyCard")
	case "examGoal":
		return setStudyGoal(a, in.ID, in.Goal, in.Version)
	case "journey":
		return journey(a, in.Options)
	case "paths":
		list, next, err := a.Items([]string{"academy-path"}, in.Cursor)
		if err != nil {
			return nil, err
		}
		for _, item := range list {
			if !item.Owned || item.Audience != "private" {
				return nil, platform.Forbidden
			}
		}
		return platform.Fields{"items": list, "next": next}, nil
	case "path", "deletePath":
		row := platform.AppItem{Kind: "academy-path", Audience: "private"}
		if in.ID != "" {
			old, e := a.Get(in.ID, true)
			if e != nil || old.Kind != row.Kind || !old.Owned || old.Audience != "private" {
				return nil, platform.Missing
			}
			if old.Version != in.Version {
				return nil, platform.Problem{Code: 409, Text: "This path changed. Open Paths again."}
			}
			if in.Action == "deletePath" {
				return platform.Done, a.Erase(in.ID, in.Version)
			}
			row = old
		}
		if in.Action != "path" || !in.Path.Valid() {
			return nil, platform.Bad("Add a name and at least one learning step")
		}
		saved, err := a.Save(row, in.Path)
		if err == nil && row.Version > 0 {
			var prior academymodel.AcademyPath
			if json.Unmarshal(row.Data, &prior) == nil {
				for i, step := range in.Path.Steps {
					if step.Done && i < len(prior.Steps) && !prior.Steps[i].Done && prior.Steps[i].Title == step.Title {
						saved.Award, err = StudyReward(a, "path", saved.ID+"/"+strconv.Itoa(i), 1)
						break
					}
				}
			}
		}
		return saved, err
	}
	return nil, platform.Bad("Choose a study action")
}
