package academy

import (
	"encoding/json"
	academymodel "lifeos/backend/academy/model"
	"lifeos/backend/internal/platform"
	systemmodel "lifeos/backend/system/model"
	"time"
)

func studyProgress(a platform.AppRequest) (platform.AppItem, academymodel.AcademyJourney, time.Time, error) {
	var j academymodel.AcademyJourney
	row, err := a.Personal("academy-journey", "")
	if err == nil && row.Version != 0 {
		err = json.Unmarshal(row.Data, &j)
	}
	if err != nil {
		return row, j, time.Time{}, err
	}
	_, zone := systemmodel.MemberLocalTime(a)
	now := time.Now().In(zone)
	j.Prepare(now)
	return row, j, now, nil
}

func StudyReward(a platform.AppRequest, kind, key string, units int) (*platform.StudyAward, error) {
	if kind == "" || units <= 0 {
		return nil, nil
	}
	if a.App != "learning" {
		if a.Protected || a.Session == "" {
			return nil, nil
		}
		access, err := (&platform.Server{}).AppPolicy(a.Ctx, a.Tx, platform.AppSession{Member: a.Member, Session: a.Session, App: "learning"})
		if err != nil {
			return nil, err
		}
		if access.Check() != nil {
			return nil, nil
		}
		a.AppSession = access
	}
	row, j, _, err := studyProgress(a)
	if err != nil {
		return nil, err
	}
	reward := j.Earn(kind, key, units)
	if reward != nil {
		_, err = a.Save(row, j)
	}
	return reward, err
}

func journey(a platform.AppRequest, options *academymodel.AcademyPrefs) (platform.Fields, error) {
	row, j, now, err := studyProgress(a)
	if err != nil {
		return nil, err
	}
	if options != nil {
		if options.Goal < 10 || options.Goal > 200 {
			return nil, platform.Bad("Choose a goal between 10 and 200 XP")
		}
		if options.Weekly != 0 {
			if options.Weekly < 10 || options.Weekly > 1400 {
				return nil, platform.Bad("Choose a weekly goal between 10 and 1400 XP")
			}
			j.Weekly = options.Weekly
			j.Challenge = options.Challenge
		}
		j.Goal, j.Quiet, j.NoHaptics, j.Still = options.Goal, !options.Sound, !options.Haptics, !options.Motion
		if _, err = a.Save(row, j); err != nil {
			return nil, err
		}
	}
	week := []int{}
	for i := 6; i >= 0; i-- {
		week = append(week, j.Days[now.AddDate(0, 0, -i).Format(time.DateOnly)])
	}
	missions := []platform.Fields{}
	for _, m := range academymodel.StudyMissions {
		missions = append(missions, platform.Fields{"key": m.Key, "area": m.Area, "title": m.Title, "count": j.Counts[m.Key], "target": m.Target, "xp": m.Value * m.Target, "limit": m.Limit, "total": j.Total[m.Key]})
	}
	badges := []platform.Fields{}
	for _, b := range []struct {
		name          string
		count, target int
	}{
		{"First steps", j.XP, 1}, {"Three days in a row", j.Best, 3}, {"Lesson explorer", j.Total["lesson"], 10}, {"Card collector", j.Total["review"], 50}, {"Quiz regular", j.Total["quiz"], 5}, {"Field notes", j.Total["research"] + j.Total["note"], 10}, {"Pathfinder", j.Total["path"], 5},
	} {
		badges = append(badges, platform.Fields{"title": b.name, "count": b.count, "target": b.target})
	}
	activeDays := 0
	for i := 1; i <= now.Day(); i++ {
		if j.Days[now.AddDate(0, 0, i-now.Day()).Format(time.DateOnly)] > 0 {
			activeDays++
		}
	}
	return platform.Fields{"activeDays": activeDays, "welcome": j.Last != "" && j.Streak == 0, "level": j.XP/200 + 1, "xp": j.XP, "today": j.Days[j.Today], "streak": j.Streak, "best": j.Best, "week": week, "missions": missions, "badges": badges, "options": academymodel.AcademyPrefs{Weekly: j.Weekly, Challenge: j.Challenge, Goal: j.Goal, Sound: !j.Quiet, Haptics: !j.NoHaptics, Motion: !j.Still}}, nil
}
