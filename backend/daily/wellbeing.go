package daily

import (
	"encoding/json"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	homemodel "lifeos/backend/home/model"
	homeservice "lifeos/backend/home/service"
	"lifeos/backend/internal/platform"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func CoachAPI(s *platform.Server, a platform.AppRequest, r *http.Request) (any, error) {
	var in dailyrecords.CoachInput
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	if len(in.Question) > 650 || len(in.Profile) > 64 || len(in.Days) > 90 || len(in.Context) > 18 || len(in.Period) > 48 {
		return nil, platform.Bad("Shorten the question or time range")
	}
	for k, v := range in.Profile {
		if len(k) > 60 || len(v) > 450 {
			return nil, platform.Bad("Shorten the profile field")
		}
	}
	for _, v := range in.Context {
		if len(v) > 250 {
			return nil, platform.Bad("Shorten the context")
		}
	}
	return CoachReport(s, a, in)
}

func CoachReport(s *platform.Server, a platform.AppRequest, in dailyrecords.CoachInput) (any, error) {
	x, p, err := dailymodel.GetCoach(a)
	if err != nil {
		return nil, err
	}
	if in.Op == "save" {
		if in.Version != x.Version {
			return nil, platform.Problem{Code: 409, Text: "Preferences changed on another device. Reopen to review."}
		}
		if in.Profile == nil {
			return nil, platform.Bad("Missing profile")
		}
		x, err = a.Save(x, in.Profile)
		if err != nil {
			return nil, err
		}
		p = in.Profile
		if _, err = a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_item WHERE app=$1 AND owner=$2 AND kind IN ('coach-memo','coach-event')", a.App, a.ID); err != nil {
			return nil, err
		}
	} else if in.Op != "read" && in.Op != "ask" && in.Op != "brief" {
		return nil, platform.Bad("Choose a valid action")
	}
	effective := maps.Clone(p)
	if effective == nil {
		effective = map[string]string{}
	}
	if a.App == "health" && len(in.Days) > 0 {
		// Only writers need to lock the goals row.
		item, e := a.PersonalSnapshot("goals", "health")
		if e != nil {
			return nil, e
		}
		if item.Version > 0 {
			var targets map[string]float64
			if e = json.Unmarshal(item.Data, &targets); e != nil {
				return nil, e
			}
			for _, key := range []string{"sleep", "steps", "protein", "kcal", "water"} {
				if v := targets[key]; v > 0 && effective[key] == "" {
					effective[key] = strconv.FormatFloat(v, 'f', -1, 64)
				}
			}
		}
	}
	stats, advice := dailyrecords.CoachStats(a.App, in.Days, effective)
	advice, reactions := dailymodel.RankedCoachAdvice(advice, p, stats, time.Now())
	topics := []string{}
	for _, v := range advice {
		topics = append(topics, dailymodel.CoachTopic(v))
	}
	patterns := dailyrecords.CoachPatterns(a.App, in.Days, p)
	patterns = append(patterns, dailyrecords.ForecastSignals(a.App, in.Days, p)...)
	out := platform.Fields{"topics": topics, "reactions": reactions, "goal": dailyrecords.GoalProposal(a.App, in.Days, p), "configured": dailymodel.CoachConfigured(), "profile": p, "version": x.Version, "advice": advice, "patterns": patterns, "stats": stats, "mode": "local"}
	if in.Op == "ask" && strings.TrimSpace(in.Question) == "" {
		return nil, platform.Bad("Enter a question")
	}
	if in.Op == "brief" {
		out["answer"] = dailyrecords.LocalBrief(a.App, in.Days, advice)
	}
	if (in.Op == "ask" || in.Op == "brief") && (p["cloud"] != "yes" || !dailymodel.CoachConfigured()) {
		out["reason"] = "Cloud answers are unavailable on this server."
		if p["cloud"] != "yes" {
			out["reason"] = "Enable cloud analysis in this app’s preferences to get a personalized AI response."
		}
	}
	if in.Op != "ask" && len(advice) == 0 && (len(stats) == 0 || p["hide"] != "" || p["resumeTips"] != "" || len(reactions) > 0) {
		return out, nil
	}
	if in.Op == "save" || p["cloud"] != "yes" || !dailymodel.CoachConfigured() {
		return out, nil
	}
	cacheOnly := false
	var checkpoint platform.AppItem
	var seen struct {
		Tag, Key, Edition string
		At                time.Time
	}
	if in.Op == "read" {
		if p["events"] != "yes" || len(in.Days) == 0 {
			return out, nil
		}
		recent := in.Days[len(in.Days)-1]
		date, e := time.Parse(time.DateOnly, recent.Day)
		if e != nil || time.Since(date) > 40*time.Hour || time.Until(date) > 15*time.Hour {
			return out, nil
		}
		tag := dailyrecords.CoachEvent(a.App, recent)
		// An observed period close and a sustained shift count once. Empty
		// days and sensor gaps must never initiate interpretation.
		if len(in.Days) >= 2 {
			previous := in.Days[len(in.Days)-2]
			if previous.Day == date.AddDate(0, 0, -1).Format(time.DateOnly) {
				if previous.Values["work"] > 0 || previous.Values["focus"] > 0 || previous.Values["sleep"] > 0 || previous.Values["exercise"] > 0 {
					if tag == "" {
						tag = recent.Day + "/close"
					}
					if date.Weekday() == time.Monday {
						tag += "/week"
					}
				}
			}
		}
		for _, signal := range patterns {
			if strings.HasPrefix(signal, "Three recent readings shifted") {
				tag += "/shift/" + recent.Day
				break
			}
		}
		if tag == "" {
			return out, nil
		}
		checkpoint, e = a.Personal("coach-event", "recent")
		if e != nil {
			return out, nil
		}
		if checkpoint.Version > 0 {
			if json.Unmarshal(checkpoint.Data, &seen) != nil {
				return out, nil
			}
			cacheOnly = seen.Edition == homemodel.CoachEdition && (seen.Tag == tag && seen.Key != "" && time.Since(seen.At) < 24*time.Hour || time.Since(seen.At) < 30*time.Minute)
		}
		if !cacheOnly {
			seen.Tag = tag
			seen.Edition = homemodel.CoachEdition
			seen.At = time.Now()
			seen.Key = ""
			if checkpoint, e = a.Save(checkpoint, seen); e != nil {
				return nil, e
			}
		}
		in.Op = "event"
		in.Question = ""
		in.Period = tag
		in.Context = nil
	}
	// Only relevant, bounded metrics and explicitly provided context are submitted.
	summary := homeservice.CoachSummary(a.App, in, effective, stats, advice)
	if a.App == "daily" && in.Op == "ask" && p["routes"] == "yes" {
		q := strings.ToLower(in.Question)
		if strings.Contains(q, "location") || strings.Contains(q, "route") || strings.Contains(q, "commute") || strings.Contains(q, "travel") {
			now := time.Now().UnixMilli()
			var points []dailymodel.RoutePoint
			for d := now/dailymodel.RouteDay - 1; d <= now/dailymodel.RouteDay; d++ {
				part, e := dailymodel.RouteChunk(a, d)
				if e != nil {
					return nil, e
				}
				for _, v := range part {
					if v.At > now-dailymodel.RouteDay && v.At <= now {
						points = append(points, v)
					}
				}
			}
			compact := []dailymodel.RoutePoint{}
			for i, n := 0, min(10, len(points)); i < n; i++ {
				compact = append(compact, points[i*(len(points)-1)/max(1, n-1)])
			}
			if len(compact) > 0 {
				summary["sampledRouteLast24Hours"] = compact
			}
		}
	}
	prompt, ok := homemodel.CoachPrompt(summary)
	if !ok {
		out["reason"] = "Context too large. Showing local analysis."
		return out, nil
	}
	intent := homemodel.CoachInstruction(a.App, in.Op)
	if cacheOnly {
		// A scheduled brief belongs to the same source event even when the
		// client displays a different chart range. Preferences and source
		// deletion invalidate both the event pointer and the memo.
		item, e := a.Personal("coach-memo", "event")
		var entries []dailymodel.CoachMemo
		if e == nil && item.Version > 0 && json.Unmarshal(item.Data, &entries) == nil {
			key := platform.Digest(dailymodel.CoachModel + "|" + intent + "|" + prompt + "|")
			for _, v := range entries {
				if (v.Key == key || (seen.Tag == in.Period && v.Key == seen.Key)) && time.Since(v.Created) < 24*time.Hour {
					out["answer"] = v.Result
					out["mode"] = "cache"
					break
				}
			}
		}
		return out, nil
	}
	result, mode := dailyrecords.CoachCompletion(s, a, in.Op, intent, prompt, "", in.Op == "event")
	out["mode"] = mode
	if mode == "fallback" {
		out["mode"] = "local"
		if in.Op == "event" {
			out["answer"] = dailyrecords.LocalBrief(a.App, in.Days, advice)
		}
		return out, nil
	}
	if result != "" {
		out["answer"] = result
		if in.Op == "event" && checkpoint.Version > 0 {
			seen.Key = platform.Digest(dailymodel.CoachModel + "|" + intent + "|" + prompt + "|")
			if _, e := a.Save(checkpoint, seen); e != nil {
				return nil, e
			}
		}
	} else {
		out["reason"] = map[string]string{
			"offline": "The AI service did not return a complete response. Try again shortly.",
			"busy":    "Two other requests are running. Please try again shortly.",
			"limit":   "The free AI allowance is currently unavailable. Try again later.",
			"local":   "Could not save the response. Please try again.",
		}[mode]
	}
	return out, nil
}
