package service

import (
	dailyrecords "lifeos/backend/daily/records"
	homemodel "lifeos/backend/home/model"
	"lifeos/backend/internal/platform"
	"strings"
)

func CoachSummary(app string, in dailyrecords.CoachInput, profile map[string]string, stats platform.Fields, advice []string) platform.Fields {
	record := platform.Fields{"app": app}
	if n := len(in.Days); n > 0 {
		day := in.Days[n-1]
		latest := platform.Fields{}
		trends := platform.Fields{}
		for key, row := range stats {
			if v, ok := day.Values[key]; ok {
				latest[homemodel.CoachName(key)] = v
			}
			if st, ok := row.(platform.Fields); ok && st["weeklyMean"] != nil {
				trends[homemodel.CoachName(key)] = st
			}
		}
		record["date"] = day.Day
		record["recorded so far"] = latest
		if len(trends) > 0 {
			record["last seven complete days, baseline from earlier days"] = trends
		}
	}
	if in.Op != "event" && (strings.HasSuffix(in.Period, " AM") || strings.HasSuffix(in.Period, " PM")) {
		record["time of request"] = strings.TrimSpace(in.Period[len(in.Period)-2:])
	}
	person := map[string]string{}
	for _, key := range strings.Fields("goal gender height weight diet routine wellbeing experience equipment limits feedback mode") {
		if value := strings.TrimSpace(profile[key]); value != "" {
			person[homemodel.CoachName(key)] = value
		}
	}
	for _, key := range strings.Fields("sleep focus screen training time protein steps kcal water") {
		if v := profile[key]; v != "" {
			person["target "+homemodel.CoachName(key)] = v
		}
	}
	record["person"] = person
	if len(in.Context) > 0 {
		record["details"] = in.Context
	}
	if in.Op == "ask" {
		record["question"] = in.Question
	} else if len(advice) > 0 {
		record["suggested action and evidence"] = advice[0]
	}
	return record
}
