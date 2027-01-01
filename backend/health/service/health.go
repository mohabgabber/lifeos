package service

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/internal/platform"
	profilemodel "lifeos/backend/profile/model"
	projectsmodel "lifeos/backend/projects/model"
	"maps"
	"net/http"
	"strings"
	"time"
)

func HealthAPI(a platform.AppRequest, op string, r *http.Request) (any, error) {
	if strings.HasPrefix(op, "photo") {
		return healthmodel.HealthPhotos(a, op, r)
	}
	if op == "recognize" {
		return recognizeMeal(a, r)
	}
	var in healthmodel.HealthInput
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	switch op {
	case "product":
		return KitchenBarcode(a.Ctx, in.Query, in.Confirm)
	case "recipe-import":
		return ImportRecipe(a.Ctx, in.Query)
	case "foods":
		return platform.Fields{"foods": healthmodel.FindFoods(in.Query), "ingredients": healthmodel.Ingredients(in.ID)}, nil
	case "snapshot":
		raw, err := healthmodel.HealthSnapshot(a, in)
		if err != nil {
			return nil, err
		}
		data := raw.(platform.Fields)
		profile, details, err := dailymodel.DecodeCoach(a.PersonalSnapshot("coach-profile", "settings"))
		if err != nil {
			return nil, err
		}
		entries := data["entries"].([]healthmodel.HealthRow)
		data["body"] = healthmodel.BodySummary(entries, details, profile.Changed, time.Now())
		if _, err := projectsmodel.ProjectDaily(a, r, "daily"); err == nil {
			if m, err := projectsmodel.ProjectDaily(a, r, "mind"); err == nil {
				zone, _ := time.LoadLocation(in.Zone)
				today, _ := time.ParseInLocation(time.DateOnly, in.Day, zone)
				times, err := dailyrecords.SleepFromTimers(m, today.AddDate(0, 0, 1-in.Days).UnixMilli(), today.AddDate(0, 0, 1).UnixMilli())
				if err != nil {
					return nil, err
				}
				for _, v := range times {
					entries = append(entries, healthmodel.HealthRow{ID: "daily-" + v.ID, Entry: healthmodel.HealthEntry{Type: "sleep", At: time.UnixMilli(v.Start), End: time.UnixMilli(v.End)}})
				}
				if len(times) > 0 {
					data["days"] = healthmodel.HealthDays(entries, today, in.Days)
				}
			}
		}
		return data, nil
	case "targets":
		if in.Goals == nil || len(in.Goals) > 40 || len(in.ClearGoals) > 40 {
			return nil, platform.Bad("Choose up to 40 targets")
		}
		for key, v := range in.Goals {
			if strings.TrimSpace(key) == "" || len(key) > 90 || v < 0 || v > 1e8 {
				return nil, platform.Bad("Check the target amount")
			}
		}
		x, e := a.Personal("goals", "health")
		if e != nil {
			return nil, e
		}
		previous := map[string]float64{}
		if x.Version > 0 {
			if e = json.Unmarshal(x.Data, &previous); e != nil {
				return nil, e
			}
		}
		next, e := healthmodel.MergedHealthGoals(previous, in.Goals, in.ClearGoals)
		if e != nil {
			return nil, e
		}
		if maps.Equal(previous, next) {
			return x, nil
		}
		if x.Version != in.Version {
			return nil, platform.Problem{Code: 409, Text: "Targets changed on another device. Refresh and review."}
		}
		if x.Version > 0 {
			h, err := a.Personal("goal-history", "health")
			if err != nil {
				return nil, err
			}
			var recent []healthmodel.GoalRevision
			if h.Version > 0 {
				if err = json.Unmarshal(h.Data, &recent); err != nil {
					return nil, err
				}
			}
			recent = append([]healthmodel.GoalRevision{{Changed: x.Changed, Targets: previous}}, recent...)
			if _, err = a.Save(h, recent[:min(len(recent), 12)]); err != nil {
				return nil, err
			}
		}
		return a.Save(x, next)
	case "erase":
		x, e := a.Get(in.ID, true)
		if e != nil {
			return nil, e
		}
		if !x.Owned || (x.Kind != "entry" && x.Kind != "pantry") || !in.Confirm {
			return nil, platform.Missing
		}
		if e := dailymodel.InvalidateBriefs(a); e != nil {
			return nil, e
		}
		return platform.Done, a.Erase(x.ID, in.Version)
	case "save":
		return SaveHealth(a, in, false)
	}
	return nil, platform.Missing
}

func SaveHealth(a platform.AppRequest, in healthmodel.HealthInput, sensorSync bool) (any, error) {
	v := in.Entry
	kind := "entry"
	if v.Type == "pantry" {
		kind = "pantry"
	}
	if err := v.Validate(); err != nil {
		return nil, err
	}
	if len(v.Meal) > 0 && !in.Review {
		return nil, platform.Bad("Review ingredients and amounts before saving")
	}
	if v.Source == "Health Connect" || v.Source == "Phone sensor" {
		if v.Type != "steps" || v.Mode != "sensor" || !in.Confirm {
			return nil, platform.Bad("Confirm the aggregate step import")
		}
		loc, _ := time.LoadLocation(v.Zone)
		at := v.At.In(loc)
		if at.Hour() != 0 || at.Minute() != 0 || at.Second() != 0 || at.Nanosecond() != 0 || !v.End.Equal(at.AddDate(0, 0, 1)) {
			return nil, platform.Bad("Import one local day per aggregate")
		}
		v.External = "steps/" + at.Format(time.DateOnly) + "/" + v.Zone
	} else if v.Source != "manual" || v.Mode == "sensor" {
		return nil, platform.Bad("Check the activity source")
	}
	if len(v.External) < 12 || len(v.External) > 160 {
		return nil, platform.Bad("Supply a unique log identifier")
	}
	key, e := platform.AppProof("health", a.ID, "record/"+v.Source, v.External)
	if e != nil {
		return nil, e
	}
	id := platform.Digest(key)
	if err := profilemodel.PrivacyLock(a); err != nil {
		return nil, err
	}
	if v.Mode == "sensor" {
		cutoff, err := profilemodel.PrivacyCutoff(a, "health")
		if err != nil {
			return nil, err
		}
		if cutoff > 0 && v.At.UnixMilli() <= cutoff {
			if sensorSync {
				return platform.Done, nil
			}
			return nil, platform.Problem{Code: 409, Text: "This step summary begins before your Health deletion. New full days will sync."}
		}
	}
	if in.ID != "" && in.ID != id {
		return nil, platform.Missing
	}
	if _, e = a.Tx.ExecContext(a.Ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,144))", id); e != nil {
		return nil, e
	}
	x, e := a.Get(id, true)
	if errors.Is(e, sql.ErrNoRows) {
		if in.Version != 0 || in.ID != "" {
			return nil, platform.Problem{Code: 409, Text: "This entry was removed. Review the pending change."}
		}
		if removed, err := profilemodel.PrivacyErased(a, id); err != nil {
			return nil, err
		} else if removed {
			return nil, platform.Problem{Code: 409, Text: "This record was deleted from Privacy Center. Discard this pending edit."}
		}
		x = platform.AppItem{ID: id, Kind: kind, Audience: "private"}
	} else if e != nil {
		return nil, e
	} else {
		if !x.Owned || x.Kind != kind {
			return nil, platform.Missing
		}
		raw, e := json.Marshal(v)
		if e != nil {
			return nil, e
		}
		if bytes.Equal(raw, x.Data) {
			return x, nil
		}
		if sensorSync && v.Mode == "sensor" {
			var old healthmodel.HealthEntry
			if e = json.Unmarshal(x.Data, &old); e != nil {
				return nil, e
			}
			if old.Mode != "sensor" || old.Source != v.Source || old.External != v.External || old.Value >= v.Value {
				return x, nil
			}
		} else if x.Version != in.Version {
			return nil, platform.Problem{Code: 409, Text: "Another device changed this entry. Refresh and review."}
		}
	}
	return a.Save(x, v)
}
