package main

import (
	"encoding/json"
)

func addTypedRecord(a appRequest, raw json.RawMessage, id, base, module string) error {
	kind := typedPackages[a.App][module]
	if kind == "" || a.App == "hobbies" {
		return addRecord(a, raw, id, base)
	}
	invalid := bad("Check fields for " + module + " in the LifeOS package prompt")
	switch a.App {
	case "music":
		if kind == "stations" {
			var station struct{ Name, URL, Country, Language, Genre string }
			if !strictData(raw, &station) || len(station.URL) > 4096 {
				return invalid
			}
			_, err := radioAPI(a, radioRequest{Action: "save", Name: station.Name, URL: station.URL, Country: station.Country, Language: station.Language, Genre: station.Genre})
			return err
		}
		var mix musicMix
		if !strictData(raw, &mix) || len(mix.IDs) == 0 && mix.Rule == "" {
			return invalid
		}
		if mix.IDs == nil {
			mix.IDs = []string{}
		}
		_, err := musicEdit(a, "playlist", musicInput{Audience: "private", Mix: mix})
		return err
	case "daily":
		var v struct {
			Title, Note, Category, Zone, Repeat, Priority string
			Start, End                                    int64
			Steps                                         []string
		}
		if !strictData(raw, &v) || v.Start < 1 || kind == "routine" && len(v.Steps) == 0 {
			return invalid
		}
		if v.End == 0 {
			v.End = v.Start
		}
		r := dailyRecord{Kind: kind, Title: v.Title, Note: v.Note, Category: v.Category, Zone: v.Zone, Repeat: v.Repeat, Priority: v.Priority, Start: v.Start, End: v.End, Steps: v.Steps, Source: "LifeOS package"}
		if dailyScope(kind) != "daily" {
			return forbidden
		}
		return dailyApply(a, dailyAccess{"daily": a}, dailyChange{Token: "pack/" + id, Entry: r})

	}
	return invalid
}
