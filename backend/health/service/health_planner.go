package service

import (
	"encoding/json"
	dailymodel "lifeos/backend/daily/model"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/internal/platform"
	"net/http"
	"slices"
	"time"
)

func HealthPlanAPI(a platform.AppRequest, r *http.Request) (any, error) {
	var in healthmodel.HealthPlanCommand
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	x, e := a.Personal("planner", "health")
	if e != nil {
		return nil, e
	}
	var p healthmodel.HealthPlanner
	if x.Version > 0 {
		if e = json.Unmarshal(x.Data, &p); e != nil {
			return nil, e
		}
	}
	if in.Op != "read" {
		if in.Version != x.Version {
			return nil, platform.Problem{Code: 409, Text: "Your plan changed on another device. Refresh before continuing."}
		}
		if in.Op == "plan" {
			rec, err := a.Get(in.Recipe, false)
			if err != nil || !rec.Owned || rec.Kind != "entry" {
				return nil, platform.Missing
			}
			var v healthmodel.HealthEntry
			if err = json.Unmarshal(rec.Data, &v); err != nil {
				return nil, err
			}
			if v.Type != "recipe" && v.Type != "meal" {
				return nil, platform.Bad("Select a meal or recipe")
			}
			in.Name = v.Name
		}
		v, err := p.Move(in, time.Now())
		if err != nil {
			return nil, err
		}
		if v != nil {
			if _, err = SaveHealth(a, healthmodel.HealthInput{Entry: *v}, false); err != nil {
				return nil, err
			}
		}
		if p.Workout != nil && slices.Contains([]string{"start", "set", "undo", "skip"}, in.Op) {
			p.Workout.Device = dailymodel.WellbeingClient(r)
		}
		x, e = a.Save(x, p)
		if e != nil {
			return nil, e
		}
	}
	return platform.Fields{"version": x.Version, "plan": p, "now": time.Now().UnixMilli()}, nil
}
