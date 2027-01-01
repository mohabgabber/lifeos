package packages

import (
	"encoding/json"
	academymodel "lifeos/backend/academy/model"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	dailysessions "lifeos/backend/daily/sessions"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	musicservice "lifeos/backend/music/service"
)

func addTypedRecord(a platform.AppRequest, raw json.RawMessage, id, base, module string) error {
	kind := typedPackages[a.App][module]
	if kind == "" || a.App == "hobbies" {
		return addRecord(a, raw, id, base)
	}
	invalid := platform.Bad("Check fields for " + module + " in the LifeOS package prompt")
	switch a.App {
	case "music":
		if kind == "stations" {
			var station struct{ Name, URL, Country, Language, Genre string }
			if !academymodel.StrictData(raw, &station) || len(station.URL) > 4096 {
				return invalid
			}
			_, err := musicservice.RadioAPI(a, musicmodel.RadioRequest{Action: "save", Name: station.Name, URL: station.URL, Country: station.Country, Language: station.Language, Genre: station.Genre})
			return err
		}
		var mix musicmodel.MusicMix
		if !academymodel.StrictData(raw, &mix) || len(mix.IDs) == 0 && mix.Rule == "" {
			return invalid
		}
		if mix.IDs == nil {
			mix.IDs = []string{}
		}
		_, err := musicservice.MusicEdit(a, "playlist", musicservice.MusicInput{Audience: "private", Mix: mix})
		return err
	case "daily":
		var v struct {
			Title, Note, Category, Zone, Repeat, Priority string
			Start, End                                    int64
			Steps                                         []string
		}
		if !academymodel.StrictData(raw, &v) || v.Start < 1 || kind == "routine" && len(v.Steps) == 0 {
			return invalid
		}
		if v.End == 0 {
			v.End = v.Start
		}
		r := dailyrecords.DailyRecord{Kind: kind, Title: v.Title, Note: v.Note, Category: v.Category, Zone: v.Zone, Repeat: v.Repeat, Priority: v.Priority, Start: v.Start, End: v.End, Steps: v.Steps, Source: "LifeOS package"}
		if dailymodel.DailyScope(kind) != "daily" {
			return platform.Forbidden
		}
		return dailysessions.DailyApply(a, dailymodel.DailyAccess{"daily": a}, dailyrecords.DailyChange{Token: "pack/" + id, Entry: r})

	}
	return invalid
}
