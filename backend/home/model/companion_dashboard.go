package model

import (
	"slices"
	"strconv"
)

// Category intervals have no URLs, navigation records or page text.
type BrowserMix struct {
	Categories map[string]float64 `json:"categories"`
	Labels     map[string]float64 `json:"labels"`
	Hours      map[string]float64 `json:"hours"`
	Switches   int                `json:"switches"`
	Sustained  float64            `json:"sustained"`
	Ranges     []BrowserRange     `json:"ranges,omitempty"`
}

type BrowserRange struct {
	At       int64  `json:"at"`
	End      int64  `json:"end"`
	Category string `json:"category"`
}

func (v *BrowserMix) Bounded(start, end int64) bool {
	if v == nil {
		return true
	}
	if len(v.Ranges) > 2400 {
		return false
	}
	spent := map[string]int64{}
	for _, r := range v.Ranges {
		if _, known := v.Categories[r.Category]; !known || r.At < start || r.End <= r.At || r.End > end {
			return false
		}
		spent[r.Category] += r.End - r.At
		if float64(spent[r.Category]) > 60000*v.Categories[r.Category]+1 {
			return false
		}
		start = r.End
	}
	return true
}

func (v *BrowserMix) Valid(minutes float64) bool {
	if v == nil {
		return true
	}
	total := func(m map[string]float64, allowed ...string) float64 {
		sum := 0.0
		for k, n := range m {
			if n < 0 || len(allowed) > 0 && !slices.Contains(allowed, k) {
				return 1e9
			}
			sum += n
		}
		return sum
	}
	for k := range v.Hours {
		h, e := strconv.Atoi(k)
		if e != nil || h < 0 || h >= 24 || strconv.Itoa(h) != k {
			return false
		}
	}
	return v.Switches >= 0 && v.Switches <= 2000000 && v.Sustained >= 0 && v.Sustained <= minutes+.0001 &&
		total(v.Categories, "Work", "Learning", "Social", "Leisure", "Other") <= minutes+.0001 &&
		total(v.Labels, "Productive", "Neutral", "Distracting") <= minutes+.0001 &&
		total(v.Hours) <= v.Labels["Distracting"]+.0001
}

type BrowserDashboard struct {
	Ticket     string `json:"ticket"`
	Disconnect bool   `json:"disconnect,omitempty"`
}
