package main

import (
	"encoding/json"
	"slices"
	"strconv"
	"time"
)

// Category intervals have no URLs, navigation records or page text.
type browserMix struct {
	Categories map[string]float64 `json:"categories"`
	Labels     map[string]float64 `json:"labels"`
	Hours      map[string]float64 `json:"hours"`
	Switches   int                `json:"switches"`
	Sustained  float64            `json:"sustained"`
	Ranges     []browserRange     `json:"ranges,omitempty"`
}

type browserRange struct {
	At       int64  `json:"at"`
	End      int64  `json:"end"`
	Category string `json:"category"`
}

func (v *browserMix) bounded(start, end int64) bool {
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

func (v *browserMix) valid(minutes float64) bool {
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

type browserDashboard struct {
	Ticket     string `json:"ticket"`
	Disconnect bool   `json:"disconnect,omitempty"`
}

func (s *server) browserSummary(a appRequest, proof, device string, d browserDashboard) (any, error) {
	if len(d.Ticket) != 43 {
		return nil, forbidden
	}
	row, e := a.personal("browser-dashboard", deviceID(a.Session))
	if e != nil {
		return nil, e
	}
	var credential string
	if row.Version == 0 || json.Unmarshal(row.Data, &credential) != nil || credential != digest("dashboard/"+proof+"/"+d.Ticket) {
		return nil, forbidden
	}
	if d.Disconnect {
		_, e = a.save(row, "")
		return done, e
	}
	type slot struct {
		Title string `json:"title"`
		Start int64  `json:"start"`
	}
	slots := []slot{}
	now := time.Now()
	items, records, e := wellbeingCalendar(a, []string{"event", "appointment", "shift", "block"}, true)
	if e != nil {
		return nil, e
	}
	for i, v := range records {
		if v.Done || !items[i].Owned && !(items[i].Audience == "private" && v.Source == "Subscribed calendar") {
			continue
		}
		until := now.Add(48 * time.Hour)
		// The widget needs upcoming starts. Exclude already running events
		// without letting their duration obscure a future occurrence.
		v.End = v.Start
		for cursor := now; cursor.Before(until); {
			start, _, ok := dailyBetween(v, cursor, until)
			if !ok || start < cursor.UnixMilli() {
				break
			}
			if start >= now.UnixMilli() {
				slots = append(slots, slot{v.Title, start})
				slices.SortFunc(slots, func(x, y slot) int {
					if x.Start < y.Start {
						return -1
					}
					if x.Start > y.Start {
						return 1
					}
					return 0
				})
				slots = slots[:min(len(slots), 3)]
			}
			if v.Repeat == "" || v.Repeat == "none" {
				break
			}
			// Advance past the occurrence without skipping an overlapping one.
			cursor = time.UnixMilli(start + 1)
		}
	}
	jobs := []fields{}
	for _, app := range []string{"cinema", "music"} {
		policy, e := s.appPolicy(a.ctx, a.tx, appSession{member: a.member, Session: a.Session, App: app})
		if e != nil {
			return nil, e
		}
		if policy.Protected || policy.Restricted || policy.check() != nil {
			continue
		}
		other := appRequest{a.ctx, a.tx, policy}
		r, err := other.personalSnapshot("browser-actions", "accepted")
		if err != nil {
			return nil, err
		}
		var list []browserReceipt
		if r.Version == 0 || json.Unmarshal(r.Data, &list) != nil {
			continue
		}
		ids := []string{}
		for _, v := range list {
			if v.Job != "" && v.Device == device {
				ids = append(ids, v.Job)
			}
		}
		if len(ids) == 0 {
			continue
		}
		state, e := manageYoutube(other, youtubeInput{Op: "list"})
		if e != nil {
			return nil, e
		}
		for _, job := range state.(fields)["jobs"].([]fields) {
			if !slices.Contains(ids, job["id"].(string)) || !slices.Contains([]string{"queued", "running", "failed", "paused", "error"}, job["status"].(string)) {
				continue
			}
			// No media URLs, titles or raw errors in the browser.
			jobs = append(jobs, fields{"app": app, "status": job["status"], "bytes": job["bytes"], "total": job["totalBytes"]})
			if len(jobs) >= 4 {
				break
			}
		}
		if len(jobs) >= 4 {
			break
		}
	}
	return fields{"agenda": slots, "jobs": jobs}, nil
}
