package daily

import (
	"encoding/json"
	academymodel "lifeos/backend/academy/model"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	"lifeos/backend/internal/platform"
	projectsmodel "lifeos/backend/projects/model"
	"slices"
	"time"
)

func lifeMeasurements(s *platform.Server, a platform.AppRequest, l dailymodel.LifeLog, now time.Time, scope string) (dailyrecords.LifeMeasures, error) {
	var m dailyrecords.LifeMeasures
	m.Init()
	loc := now.Location()
	today := dailymodel.LifeKey(now)
	after := dailymodel.LifeShift(today, -89)
	// Only query the relevant source when refreshing an opted-in goal.
	all := scope == "profile" || scope == "recap"
	okFor := func(app string) (platform.AppRequest, bool, error) {
		if app == a.App {
			return a, true, nil
		}
		if slices.Contains(l.Hidden, app) {
			return platform.AppRequest{}, false, nil
		}
		b, ok, e := dailymodel.WellbeingSource(s, a, app, true)
		return b, ok && !b.Restricted, e
	}
	if all {
		for _, app := range []string{"health", "daily"} {
			b, ok, e := okFor(app)
			if e != nil {
				return m, e
			}
			if !ok {
				continue
			}
			current := l
			if b.App != a.App {
				current = dailymodel.LifeLog{}
				if e = dailymodel.LifePrivate(b, "life-progress", func(x platform.AppItem) error { return json.Unmarshal(x.Data, &current) }); e != nil {
					return m, e
				}
			}
			for d, v := range current.Days {
				if d > today {
					continue
				}
				if app == "daily" && v.Sessions > 0 {
					m.Focus[d] = float64(v.Sessions)
				}
				if app == "health" && v.KM > 0 {
					m.Distance[d] = v.KM
				}
			}
		}
		if !slices.Contains(l.Hidden, "daily") {
			if _, ok, e := okFor("daily"); e != nil {
				return m, e
			} else if ok {
				if b, ok, e := okFor("mind"); e != nil {
					return m, e
				} else if ok {
					clock, err := dailymodel.WellbeingFocus(b)
					if err != nil {
						return m, err
					}
					clock.EachTrackedSegment(now.UnixMilli(), func(row dailymodel.TimeSegment) {
						k := dailymodel.ClockCategory(row)
						if k == "" {
							return
						}
						if m.Timed[k] == nil {
							m.Timed[k] = dailymodel.LifeMeasure{}
						}
						row.ClockMinutes(loc, func(day string, minutes float64) { m.Timed[k][day] += minutes })
					})
				}
			}
		}
		if b, ok, e := okFor("projects"); e != nil {
			return m, e
		} else if ok {
			e = lifeProjectHistory(b, func(_ platform.AppItem, task projectsmodel.ProjectTask) error {
				day := task.Completed[:10]
				if t, err := time.Parse(time.RFC3339, task.Completed); err == nil {
					day = dailymodel.LifeKey(t.In(loc))
				}
				if day <= today {
					m.Tasks[day]++
					if task.Kind == "Milestone" {
						m.Milestones[day]++
					}
				}
				return nil
			})
			if e != nil {
				return m, e
			}
		}
	}
	if all || scope == "study" {
		academy, allow, e := okFor("learning")
		if e != nil {
			return m, e
		}
		if allow {
			if all || scope == "study" {
				if b, ok, e := okFor("daily"); e != nil {
					return m, e
				} else if ok {
					if e = dailymodel.LifeHistoryItems(b, []string{"work"}, func(x platform.AppItem) error {
						var v dailyrecords.DailyRecord
						if err := json.Unmarshal(x.Data, &v); err != nil {
							return err
						}
						if v.Source != "Academy" || v.End <= v.Start || !v.Done || v.Value <= 0 {
							return nil
						}
						day := dailymodel.LifeKey(time.UnixMilli(v.Start).In(loc))
						if day > today {
							return nil
						}
						if v.Category == "Reading" {
							return nil
						}
						m.Study[day]++
						return nil
					}); e != nil {
						return m, e
					}
				}
			}
			if all {
				if e = dailyrecords.LifeReviewLogs(academy, func(_ string, events []academymodel.ReviewEvent) { m.Reviews(events, loc, after, today, nil) }); e != nil {
					return m, e
				}
			}
		}
	}
	if scope == "profile" && !slices.Contains(l.Hidden, "finance") {
		if ok, e := dailymodel.LifeFinanceVisible(a); e != nil {
			return m, e
		} else if ok {
			m.Savings, e = dailymodel.LifeSavings(a, now)
			if e != nil {
				return m, e
			}
		}
	}
	return m, nil
}
