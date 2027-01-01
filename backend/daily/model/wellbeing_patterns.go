package model

import (
	"lifeos/backend/internal/platform"
	"math"
	"slices"
	"strings"
	"time"
)

// These reports compare only completed days with an actual measurement.
// Same-weekday forecasts are evaluated against prior observations in order.
func ObservedMedian(values []float64) float64 {
	ordered := slices.Clone(values)
	slices.Sort(ordered)
	n := len(ordered)
	if n == 0 {
		return 0
	}
	return (ordered[(n-1)/2] + ordered[n/2]) / 2
}

func FilterCoachAdvice(tips []string, p map[string]string, now time.Time) []string {
	if until, err := time.Parse(time.RFC3339, p["resumeTips"]); err == nil && now.Before(until) {
		return []string{}
	}
	muted := strings.Split(strings.ToLower(p["hide"]), ",")
	visible := []string{}
	for _, tip := range tips {
		skip := false
		for _, k := range muted {
			if v := strings.TrimSpace(k); v != "" && strings.Contains(strings.ToLower(tip), v) {
				skip = true
				break
			}
		}
		if !skip {
			visible = append(visible, tip)
		}
	}
	return visible[:min(len(visible), 3)]
}

func CoachTopic(text string) string {
	for _, key := range []string{"sleep", "steps", "exercise", "social", "screen", "focus", "work", "protein", "kcal", "water"} {
		if strings.Contains(strings.ToLower(text), key) {
			return key
		}
	}
	return "general"
}

func RankedCoachAdvice(tips []string, p map[string]string, stats platform.Fields, now time.Time) ([]string, []string) {
	type idea struct {
		value string
		rank  float64
	}
	var ranked []idea
	responses := []string{}
	for _, key := range []string{"sleep", "steps", "exercise", "social", "screen", "focus", "work", "protein", "kcal", "water", "general"} {
		if v := p["response/"+key]; v != "" {
			responses = append(responses, key+" · "+v)
		}
	}
	for _, tip := range tips {
		key := CoachTopic(tip)
		state, at, _ := strings.Cut(p["response/"+key], " · ")
		when, _ := time.Parse(time.DateOnly, at)
		if state == "Dismiss" || state == "Defer" && now.Before(when.AddDate(0, 0, 2)) {
			continue
		}
		rank := 0.0
		if recent, ok := stats[key].(platform.Fields); ok {
			if n, ok := recent["observed"].(int); ok {
				rank += float64(n) / 7
			}
			if avg, ok := recent["weeklyMean"].(float64); ok {
				if baseline, ok := recent["baseline"].(float64); ok && baseline > 0 {
					rank += math.Min(1, math.Abs(avg/baseline-1))
				}
			}
		}
		if strings.Contains(strings.ToLower(p["goal"]), key) {
			rank += 1
		}
		if (key == "work" && strings.Contains(tip, "past your plan")) || key == "social" && strings.Contains(tip, "so far") || key == "sleep" && strings.Contains(tip, "short across") {
			rank += 1.3
		}
		if key == "kcal" && strings.Contains(strings.ToLower(p["goal"]), "eat") {
			rank++
		}
		if p["mode"] == "Recovery" && key == "sleep" || p["mode"] == "Exams" && key == "focus" {
			rank++
		}
		switch state {
		case "Accepted", "Tried", "Helped", "Kept":
			rank -= .7
		case "Unhelpful":
			rank -= 1.6
		}
		if key == "exercise" && p["time"] != "" {
			rank += .25
		}
		ranked = append(ranked, idea{tip, rank})
	}
	slices.SortStableFunc(ranked, func(a, b idea) int {
		if a.rank > b.rank {
			return -1
		}
		if b.rank > a.rank {
			return 1
		}
		return 0
	})
	final := []string{}
	for _, v := range ranked {
		final = append(final, v.value)
	}
	return FilterCoachAdvice(final, p, now), responses
}
