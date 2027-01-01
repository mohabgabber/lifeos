package model

import (
	"math"
	"sort"
	"time"
)

type HealthDay struct {
	Day    string             `json:"day"`
	Values map[string]float64 `json:"values"`
	IDs    []string           `json:"ids"`
}

type StepSlice struct {
	Start, End time.Time `json:"-"`
	PerSecond  float64   `json:"-"`
	Priority   int       `json:"-"`
	Changed    time.Time `json:"-"`
}

// Health Connect returns an aggregate across origins. Never add another
// sensor on top. An explicit interval replaces just the intersecting span.
func ResolveSteps(parts []StepSlice) float64 {
	points := []time.Time{}
	for _, v := range parts {
		points = append(points, v.Start, v.End)
	}
	sort.Slice(points, func(i, j int) bool { return points[i].Before(points[j]) })
	var total float64
	for i := 1; i < len(points); i++ {
		t, u := points[i-1], points[i]
		if !u.After(t) {
			continue
		}
		var best StepSlice
		for _, p := range parts {
			if p.Start.After(t) || p.End.Before(u) {
				continue
			}
			if p.Priority > best.Priority || p.Priority == best.Priority && p.Changed.After(best.Changed) {
				best = p
			}
		}
		total += u.Sub(t).Seconds() * best.PerSecond
	}
	return total
}

func HealthDays(entries []HealthRow, day time.Time, count int) []HealthDay {
	out := make([]HealthDay, count)
	for i := range out {
		t := day.AddDate(0, 0, i-count+1)
		end := t.AddDate(0, 0, 1)
		totals := map[string]float64{}
		var override *HealthRow
		parts := []StepSlice{}
		sleeps := []StepSlice{}
		ids := []string{}
		latest := map[string]time.Time{}
		adjustment := 0.0
		for j := range entries {
			x := &entries[j]
			v := x.Entry
			if v.Type == "recipe" || v.Type == "routine" {
				continue
			}
			at, until := v.At, v.End
			if !at.Before(end) {
				continue
			}
			interval := v.Type == "sleep" || v.Type == "workout" || v.Type == "steps" && (v.Mode == "sensor" || v.Mode == "interval")
			if interval {
				if !until.After(t) || !until.After(at) {
					continue
				}
			} else if at.Before(t) {
				continue
			}
			ids = append(ids, x.ID)
			lo, hi := at, until
			if lo.Before(t) {
				lo = t
			}
			if hi.After(end) {
				hi = end
			}
			switch v.Type {
			case "steps":
				switch v.Mode {
				case "override":
					if override == nil || x.Changed.After(override.Changed) {
						override = x
					}
				case "adjustment":
					adjustment += v.Value
				default:
					rank := 1
					if v.Source == "Health Connect" {
						rank = 2
					}
					if v.Mode == "interval" {
						rank = 3
					}
					parts = append(parts, StepSlice{lo, hi, v.Value / until.Sub(at).Seconds(), rank, x.Changed})
				}
			case "water":
				totals["water"] += v.Value
			case "sleep":
				sleeps = append(sleeps, StepSlice{lo, hi, 1.0 / 3600, 1, x.Changed})
			case "workout":
				fraction := hi.Sub(lo).Seconds() / until.Sub(at).Seconds()
				totals["exercise"] += hi.Sub(lo).Minutes()
				totals["distance"] += fraction * v.Distance
				totals["active kcal"] += fraction * v.Energy
			case "meal":
				for _, p := range v.Meal {
					scale := p.Amount() * v.Servings / 100
					totals["kcal"] += p.Kcal * scale
					totals["protein"] += p.Protein * scale
					totals["carbs"] += p.Carbs * scale
					totals["fat"] += p.Fat * scale
					for key, mg := range p.Minerals {
						if key == "sugars" || key == "fiber" {
							totals[key+" g"] += mg * scale
							continue
						}
						totals[key+" mg"] += mg * scale
					}
				}
			default:
				key := v.Type
				if key == "custom" || key == "measurement" {
					key = v.Name + " · " + v.Unit
				}
				if key == "Coffee · cups" {
					totals[key] += v.Value
					continue
				}
				if !at.Before(latest[key]) {
					totals[key] = v.Value
					latest[key] = at
				}
			}
		}
		if len(sleeps) > 0 {
			totals["sleep"] = ResolveSteps(sleeps)
		}
		if override != nil {
			totals["steps"] = override.Entry.Value
		} else if len(parts) > 0 || adjustment != 0 {
			totals["steps"] = math.Max(0, math.Round(ResolveSteps(parts)+adjustment))
		}
		for k, n := range totals {
			totals[k] = math.Round(n*100) / 100
		}
		out[i] = HealthDay{t.Format(time.DateOnly), totals, ids}
	}
	return out
}
