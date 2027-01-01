package model

import (
	"fmt"
	"lifeos/backend/internal/platform"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
)

type DailySpan struct {
	Start    int64  `json:"start"`
	End      int64  `json:"end"`
	Label    string `json:"label"`
	Category string `json:"category"`
	Source   string `json:"source"`
	Planned  bool   `json:"planned"`
}

type DailyDay struct {
	Day        string             `json:"day"`
	Values     map[string]float64 `json:"values"`
	Sources    map[string]string  `json:"sources"`
	Categories map[string]float64 `json:"categories"`
}

func DailyMinutes(spans []DailySpan, lo, hi int64) float64 {
	sort.Slice(spans, func(i, j int) bool { return spans[i].Start < spans[j].Start })
	n := int64(0)
	for _, s := range spans {
		from, to := max(lo, s.Start), min(hi, s.End)
		if to > from {
			n += to - from
			lo = to
		}
	}
	return float64(n) / 60000
}

func dailySleepRank(source string) int {
	switch {
	case strings.HasPrefix(source, "manual") || strings.HasPrefix(source, "Corrected"):
		return 4
	case strings.HasPrefix(source, "Health Connect"):
		return 3
	case strings.HasPrefix(source, "Sleep API"):
		return 2
	default:
		return 1
	}
}

// Resolve only overlapping detections. An unrelated manual nap must not
// suppress the entire overnight reading from a wearable.
func DailySleep(spans []DailySpan) []DailySpan {
	sort.SliceStable(spans, func(i, j int) bool { return dailySleepRank(spans[i].Source) > dailySleepRank(spans[j].Source) })
	kept := []DailySpan{}
	for _, s := range spans {
		if !slices.ContainsFunc(kept, func(k DailySpan) bool {
			return k.End > s.Start && s.End > k.Start && dailySleepRank(k.Source) > dailySleepRank(s.Source)
		}) {
			kept = append(kept, s)
		}
	}
	return kept
}

func DailyMean(v []float64) float64 {
	var sum float64
	for _, x := range v {
		sum += x
	}
	if len(v) == 0 {
		return 0
	}
	return sum / float64(len(v))
}

type DailyLink struct {
	X, Y, LabelX, UnitX, LabelY, UnitY, Experiment string `json:"-"`
	Next                                           bool   `json:"-"`
}

// Pair actual dates before comparing. Incomplete days and missing values
// stay unknown. Require meaningful support on both sides of the split.
func (link DailyLink) Summary(days []DailyDay) (platform.Fields, bool) {
	var x, y []float64
	first, last := "", ""
	for i, d := range days {
		j := i
		if link.Next {
			j++
			if j >= len(days) {
				break
			}
			date, e := time.Parse(time.DateOnly, d.Day)
			if e != nil || date.AddDate(0, 0, 1).Format(time.DateOnly) != days[j].Day {
				continue
			}
		}
		a, ok := d.Values[link.X]
		b, both := days[j].Values[link.Y]
		if !ok || !both {
			continue
		}
		if first == "" {
			first = d.Day
		}
		last = days[j].Day
		x = append(x, a)
		y = append(y, b)
	}
	if len(x) < 14 {
		return nil, false
	}
	mx, my := DailyMean(x), DailyMean(y)
	var xx, xy, yy float64
	var low, high []float64
	for i, v := range x {
		dx, dy := v-mx, y[i]-my
		xy += dx * dy
		xx += dx * dx
		yy += dy * dy
		if v >= mx {
			high = append(high, y[i])
		} else {
			low = append(low, y[i])
		}
	}
	if xx <= 0 || yy <= 0 || min(len(low), len(high)) < 4 {
		return nil, false
	}
	r := xy / math.Sqrt(xx*yy)
	// A family of approximately 24 exploratory pairs is screened. Require
	// stronger support with short histories to limit coincidental matches.
	if math.Abs(r) < math.Max(.45, math.Tanh(3.1/math.Sqrt(float64(len(x)-3)))) {
		return nil, false
	}
	// A single outlier must not reverse the direction shown in the card.
	hi, lo := DailyMean(high), DailyMean(low)
	if (hi-lo)*r <= 0 || math.Round(hi*10) == math.Round(lo*10) {
		return nil, false
	}
	label := func(n float64, u string) string {
		return strings.TrimSpace(fmt.Sprintf("%.1f %s", n, u))
	}
	// Suppress reversals after separating days off from working days.
	var strata [2][]int
	for i, d := range days {
		j := i
		if link.Next {
			j++
		}
		if j >= len(days) {
			continue
		}
		when, e := time.Parse(time.DateOnly, d.Day)
		if e != nil {
			continue
		}
		if _, ok := d.Values[link.X]; !ok {
			continue
		}
		if _, ok := days[j].Values[link.Y]; !ok {
			continue
		}
		group := 0
		if when.Weekday() == time.Saturday || when.Weekday() == time.Sunday {
			group = 1
		}
		strata[group] = append(strata[group], i)
	}
	for _, pool := range strata {
		var below, above []float64
		for _, i := range pool {
			j := i
			if link.Next {
				j++
			}
			if days[i].Values[link.X] >= mx {
				above = append(above, days[j].Values[link.Y])
			} else {
				below = append(below, days[j].Values[link.Y])
			}
		}
		if min(len(below), len(above)) >= 4 && (ObservedMedian(above)-ObservedMedian(below))*r < 0 {
			return nil, false
		}
	}
	return platform.Fields{
		"count": len(x), "mean": math.Round(r*100) / 100, "goal": 0, "from": first, "to": last,
		"title": link.LabelX + " and " + link.LabelY, "experiment": link.Experiment,
		"evidence": fmt.Sprintf("When %s reached %s or more, %s averaged %s across %d days. Below that, it averaged %s across %d days. This association can reflect other factors.", strings.ToLower(link.LabelX), label(mx, link.UnitX), link.LabelY, label(hi, link.UnitY), len(high), label(lo, link.UnitY), len(low)),
	}, true
}
