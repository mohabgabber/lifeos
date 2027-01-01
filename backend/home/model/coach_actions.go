package model

import (
	"fmt"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/internal/platform"
	"math"
	"strconv"
	"strings"
)

// A day in progress can establish a threshold already crossed. It can't
// establish a shortfall. Keep app and browser time distinct from screen time.
func CoachActions(app string, days []healthmodel.HealthDay, stats platform.Fields, p map[string]string) []string {
	tips := []string{}
	if len(days) == 0 {
		return tips
	}
	last := days[len(days)-1].Values
	week := days[max(0, len(days)-8) : len(days)-1]
	mean := func(key string) (float64, int, float64) {
		row, _ := stats[key].(platform.Fields)
		n, _ := row["observed"].(int)
		v, _ := row["weeklyMean"].(float64)
		base, _ := row["baseline"].(float64)
		if n < 3 || v < 0 {
			return 0, 0, 0
		}
		return v, n, base
	}
	goal := func(key string) float64 {
		v, _ := strconv.ParseFloat(strings.TrimSpace(p[key]), 64)
		if v > 0 && v < 1e7 {
			return v
		}
		return 0
	}
	add := func(format string, args ...any) { tips = append(tips, fmt.Sprintf(format, args...)) }
	rest := p["mode"] == "Recovery" || p["mode"] == "Vacation"
	if app == "health" {
		avg, n, base := mean("sleep")
		target := goal("sleep")
		switch {
		case n > 0 && target >= 3 && target <= 15 && target-avg >= .2:
			gap := 0.0
			for _, d := range week {
				if v, ok := d.Values["sleep"]; ok && v >= 0 && v <= 24 {
					gap += math.Max(0, target-v)
				}
			}
			add("Give yourself %d extra minutes for sleep tonight. You averaged %s against your %s goal, a total of %.1f hours short across %d recorded days.", min(30, int(math.Round((target-avg)*60))), coachDuration(avg*60), coachDuration(target*60), gap, n)
		case n > 0 && target == 0 && base-avg >= .5:
			add("Start winding down 20 minutes earlier tonight. Your sleep has averaged %s lately, down from %s.", coachDuration(avg*60), coachDuration(base*60))
		}
		protein, pn, _ := mean("protein")
		kcal, kn, _ := mean("kcal")
		if t := goal("protein"); pn > 0 && t > 0 && protein < t*.9 {
			add("If those were full days of meals, add a serving of a protein food you enjoy to your next meal. You logged %.0f g a day on average against your %.0f g goal.", protein, t)
		} else if t := goal("kcal"); kn > 0 && t > 0 && kcal < t*.9 {
			add("If you logged all your meals, make room for a snack you enjoy between meals. Your log averaged %.0f kcal across %d days against your %.0f kcal goal.", kcal, kn, t)
		}
		if !rest {
			steps, sn, usual := mean("steps")
			if t := goal("steps"); sn > 0 && ((t > 0 && steps < t*.9) || (t == 0 && usual > 0 && steps < usual*.85)) {
				against := fmt.Sprintf("your usual %.0f", usual)
				if t > 0 {
					against = fmt.Sprintf("your goal of %.0f", t)
				}
				add("Take a short walk after your next meal if you feel up to it. You averaged %.0f steps a day against %s.", steps, against)
			}
			if exercise, en, prior := mean("exercise"); en > 0 && prior > 0 && exercise < prior*.8 {
				minutes := 10
				if t := int(goal("time")); t > 0 {
					minutes = min(minutes, t)
				}
				add("Set aside %d minutes for an easy version of your usual exercise. Your sessions have averaged %.0f minutes per recorded day, down from %.0f.", minutes, exercise, prior)
			}
		}
		if water, wn, _ := mean("water"); wn > 0 && goal("water") > 0 && water < goal("water")*.85 {
			add("Put a glass of water beside your next meal. Your water log averaged %.0f mL a day against a goal of %.0f mL.", water, goal("water"))
		}
		if len(tips) == 0 {
			switch {
			case n > 0 && target > 0 && avg >= target:
				add("Keep the same bedtime tonight. Your sleep averaged %s over %d recorded days, meeting your %s goal.", coachDuration(avg*60), n, coachDuration(target*60))
			case last["exercise"] >= 10:
				add("You logged %s of exercise. Give yourself a quiet few minutes to cool down before your next task.", coachDuration(last["exercise"]))
			case last["steps"] > 0 && !rest:
				add("You've logged %.0f steps. If a walk feels good, take your next short call on foot.", last["steps"])
			case last["sleep"] > 0 || n > 0:
				if n == 0 {
					avg = last["sleep"]
				}
				add("Your sleep log shows %s%s. Set a reminder to put screens away 30 minutes before bed.", coachDuration(avg*60), map[bool]string{true: " a day on average", false: " so far"}[n > 0])
			case last["kcal"] > 0:
				add("You've logged %.0f kcal so far. For your next meal, pair a protein food you like with a fruit or vegetable that fits your diet.", last["kcal"])
			}
		}
		return tips
	}

	over, on, _ := mean("overtime")
	if last["overtime"] >= 15 {
		add("Finish the task in front of you and move one nonurgent item to tomorrow. You've already worked %s past your plan.", coachDuration(last["overtime"]))
	} else if on > 0 && over >= 15 {
		add("Set an alarm 15 minutes before work ends and use it to wrap up. You ran over your plan by %s a day on average.", coachDuration(over))
	}
	social, sn, prior := mean("social")
	if last["social"] >= 30 {
		add("You've spent %s on social apps so far. Skip the next scroll and save it for a ten-minute break.", coachDuration(last["social"]))
	} else if sn > 0 && (social >= 45 || prior > 0 && social-prior >= 15) {
		add("Keep social apps closed until after your first task. They averaged %s a day across %d recorded days.", coachDuration(social), sn)
	}
	if late, ln, _ := mean("night"); ln > 0 && late >= 30 && p["mode"] != "Shift work" {
		add("Put your phone on charge away from the bed 20 minutes before you turn in. You averaged %s of screen time between 10 pm and 6 am.", coachDuration(late))
	}
	screen, n, base := mean("screen")
	limit := goal("screen")
	if limit > 0 && last["screen"] >= limit {
		add("Take your next break away from a screen. You've already used %s of your %s screen time budget.", coachDuration(last["screen"]), coachDuration(limit))
	} else if n > 0 && (limit > 0 && screen-limit >= 10 || limit == 0 && base > 0 && screen-base >= 20) {
		if limit > 0 {
			add("Leave the phone out of reach for your next meal. Screen time has averaged %s a day against your %s goal.", coachDuration(screen), coachDuration(limit))
		} else {
			add("Try a screen-free lunch break. Screen time has risen from %s to %s a day.", coachDuration(base), coachDuration(screen))
		}
	}
	focus, fn, usual := mean("focus")
	t := goal("focus")
	if !rest && over < 15 && last["overtime"] == 0 && fn > 0 && (t > focus || t == 0 && usual > 0 && focus < usual*.85) {
		target := t
		if t == 0 {
			target = usual
		}
		add("Before opening messages, spend %d minutes on one task. Your focus time averaged %s a day against %s%s.", max(1, min(25, int(math.Ceil(target-focus)))), coachDuration(focus), map[bool]string{true: "your goal of ", false: "your usual "}[t > 0], coachDuration(target))
	}
	if !rest && len(tips) == 0 {
		var gap float64
		var pairs int
		for _, d := range week {
			work, ok := d.Values["work"]
			if planned := d.Values["planned"]; ok && planned > 0 && work >= 0 {
				gap += planned - work
				pairs++
			}
		}
		if pairs >= 3 && gap/float64(pairs) >= 25 {
			add("Reserve the first 20 minutes of your next workday for the task you most want to finish. You logged %s less work than planned per day across %d days.", coachDuration(gap/float64(pairs)), pairs)
		}
	}
	if len(tips) == 0 {
		switch {
		case last["focus"] > 0:
			add("You've had %s of focus time. Take five minutes away from the desk before the next block.", coachDuration(last["focus"]))
		case fn > 0 && t > 0 && focus >= t:
			add("Protect that first focus block tomorrow. You averaged %s a day, meeting your %s goal.", coachDuration(focus), coachDuration(t))
		case last["work"] > 0:
			add("You've logged %s of work. Before you finish, write down the first task for your next workday so you can switch off.", coachDuration(last["work"]))
		case last["screen"] >= 15:
			add("You've logged %s of screen time. Leave the phone behind for your next short break.", coachDuration(last["screen"]))
		case !rest && (fn > 0 || last["planned"] >= 15):
			if fn > 0 {
				add("You averaged %s of focus time. Start your next block with one task and mute messages for ten minutes.", coachDuration(focus))
			} else {
				add("You've planned %s of work. Reserve the first 15 minutes for your highest priority before opening email.", coachDuration(last["planned"]))
			}
		}
	}
	return tips
}

func coachDuration(minutes float64) string {
	n := int(math.Round(minutes))
	if n < 60 {
		return fmt.Sprintf("%d min", n)
	}
	if n%60 == 0 {
		return fmt.Sprintf("%d h", n/60)
	}
	return fmt.Sprintf("%d h %d min", n/60, n%60)
}
