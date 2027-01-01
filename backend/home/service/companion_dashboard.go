package service

import (
	"encoding/json"
	dailyrecords "lifeos/backend/daily/records"
	homemodel "lifeos/backend/home/model"
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	"slices"
	"time"
)

func BrowserSummary(s *platform.Server, a platform.AppRequest, proof, device string, d homemodel.BrowserDashboard) (any, error) {
	if len(d.Ticket) != 43 {
		return nil, platform.Forbidden
	}
	row, e := a.Personal("browser-dashboard", platform.DeviceID(a.Session))
	if e != nil {
		return nil, e
	}
	var credential string
	if row.Version == 0 || json.Unmarshal(row.Data, &credential) != nil || credential != platform.Digest("dashboard/"+proof+"/"+d.Ticket) {
		return nil, platform.Forbidden
	}
	if d.Disconnect {
		_, e = a.Save(row, "")
		return platform.Done, e
	}
	type slot struct {
		Title string `json:"title"`
		Start int64  `json:"start"`
	}
	slots := []slot{}
	now := time.Now()
	items, records, e := dailyrecords.WellbeingCalendar(a, []string{"event", "appointment", "shift", "block"}, true)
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
			start, _, ok := dailyrecords.DailyBetween(v, cursor, until)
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
	jobs := []platform.Fields{}
	for _, app := range []string{"cinema", "music"} {
		policy, e := s.AppPolicy(a.Ctx, a.Tx, platform.AppSession{Member: a.Member, Session: a.Session, App: app})
		if e != nil {
			return nil, e
		}
		if policy.Protected || policy.Restricted || policy.Check() != nil {
			continue
		}
		other := platform.AppRequest{Ctx: a.Ctx, Tx: a.Tx, AppSession: policy}
		r, err := other.PersonalSnapshot("browser-actions", "accepted")
		if err != nil {
			return nil, err
		}
		var list []homemodel.BrowserReceipt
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
		state, e := mediamodel.ManageYoutube(other, mediamodel.YoutubeInput{Op: "list"})
		if e != nil {
			return nil, e
		}
		for _, job := range state.(platform.Fields)["jobs"].([]platform.Fields) {
			if !slices.Contains(ids, job["id"].(string)) || !slices.Contains([]string{"queued", "running", "failed", "paused", "error"}, job["status"].(string)) {
				continue
			}
			// No media URLs, titles or raw errors in the browser.
			jobs = append(jobs, platform.Fields{"app": app, "status": job["status"], "bytes": job["bytes"], "total": job["totalBytes"]})
			if len(jobs) >= 4 {
				break
			}
		}
		if len(jobs) >= 4 {
			break
		}
	}
	return platform.Fields{"agenda": slots, "jobs": jobs}, nil
}
