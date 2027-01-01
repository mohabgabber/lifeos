package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

type browserReceipt struct {
	Key, Signature, Job, Device string
	At                          int64
}
type browserReference struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Assignment string `json:"assignment"`
	URL        string `json:"url"`
	Text       string `json:"text"`
}
type browserActionInput struct {
	Member, Device, Key, Kind, Title, Text, URL, Assignment, Due, Zone string
	Start, End                                                         int64
	Version                                                            int
	Command                                                            string
	Minutes                                                            int
}

// Only a signed-in portal session can perform these explicit actions. Device
// upload credentials are not accepted. The pairing's member must still match
// when the save commits, even if a second tab switched accounts.
func (s *server) browserAction(owner appRequest, r *http.Request) (any, error) {
	var in browserActionInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Member != owner.ID || !browserDeviceID.MatchString(in.Key) || len(in.Title) > 480 || len(in.Text) > 12000 || len(in.URL) > 4096 {
		return nil, forbidden
	}
	// The portal cookie is not itself permission to submit a browser action.
	// Require this session's live browser enrollment. Previous clients did
	// not supply the device id, but still prove a matching browser session.
	var proof string
	var sealed []byte
	if err := owner.tx.QueryRowContext(owner.ctx, "SELECT proof,selection FROM lifeos_daily_device WHERE session_key=$1 FOR SHARE", owner.Session).Scan(&proof, &sealed); err != nil {
		return nil, forbidden
	}
	contents, err := appSeal("daily", owner.ID, "device/"+proof, sealed, false)
	var enrollment dailyEnrollment
	if err != nil || json.Unmarshal(contents, &enrollment) != nil || enrollment.BrowserMember != owner.ID || enrollment.BrowserDevice == "" || in.Device != "" && enrollment.BrowserDevice != in.Device {
		return nil, forbidden
	}
	app := map[string]string{"Card": "learning", "Project": "projects", "Event": "daily", "Assignment": "careers", "Assignments": "careers", "Podcast": "music", "Follow": "music", "Music": "music", "Cinema": "cinema", "Focus": "mind"}[in.Kind]
	if app == "" {
		return nil, forbidden
	}
	policy, e := s.appPolicy(owner.ctx, owner.tx, appSession{member: owner.member, Session: owner.Session, App: app})
	if e != nil {
		return nil, e
	}
	if e = policy.check(); e != nil {
		return nil, e
	}
	a := appRequest{owner.ctx, owner.tx, policy}
	if in.Kind == "Assignments" {
		out := []fields{}
		for _, l := range careerLessons() {
			out = append(out, fields{"id": l.ID, "title": l.Title, "track": l.Track})
		}
		return fields{"assignments": out}, nil
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Kind != "Focus" {
		source, err := url.Parse(in.URL)
		if err != nil || source.Hostname() == "" || source.User != nil || source.Scheme != "https" || in.Title == "" {
			return nil, bad("Check the title and provide an HTTPS source without credentials")
		}
	}
	if in.Kind == "Focus" && in.Command == "" {
		return mindTimer(a, mindInput{})
	}
	// Atomically journal successful actions with their destination. No copies
	// of page content are held outside the chosen destination.
	row, e := a.personal("browser-actions", "accepted")
	if e != nil {
		return nil, e
	}
	var receipts []browserReceipt
	if row.Version > 0 {
		if e = json.Unmarshal(row.Data, &receipts); e != nil {
			return nil, e
		}
	}
	key := in.Key
	in.Key = ""
	raw, _ := json.Marshal(in)
	sig := digest(string(raw))
	now := time.Now().UnixMilli()
	for _, prev := range receipts {
		if prev.Key == key && prev.Signature != sig {
			return nil, problem{409, "That save already completed with different values."}
		}
		if prev.Key == key || (prev.Signature == sig && now-prev.At < 300000) {
			return fields{"duplicate": true, "job": prev.Job}, nil
		}
	}
	pack := func(data fields) *http.Request {
		b, _ := json.Marshal(data)
		req, _ := http.NewRequestWithContext(a.ctx, "POST", "/", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		return req
	}
	result := fields{"accepted": true}
	job := ""
	switch in.Kind {
	case "Event":
		if _, err := time.LoadLocation(in.Zone); err != nil || in.Zone == "" || in.Start <= 0 || in.End <= in.Start || in.End-in.Start > 86400000 {
			return nil, bad("Check the time, timezone and duration")
		}
		e = dailyApply(a, dailyAccess{"daily": a}, dailyChange{Token: key, Entry: dailyRecord{Kind: "event", Title: in.Title, Source: "manual", Start: in.Start, End: in.End, Zone: in.Zone, Note: in.URL}})
	case "Project":
		if in.Due != "" {
			if _, err := time.Parse(time.DateOnly, in.Due); err != nil {
				return nil, bad("Check the due date")
			}
		}
		_, e = projectsWorkspace(a, "workspace", pack(fields{"tab": "Home", "op": "captureTask", "values": fields{"title": in.Title, "link": in.URL, "due": in.Due}}))
	case "Card":
		_, e = a.studyLinks(pack(fields{"command": "create", "key": key, "card": studyLink{Source: studyLocator{App: "web", ID: key, Document: in.URL}, Question: in.Title, Answer: in.Text}}))
	case "Assignment":
		if !slices.ContainsFunc(careerLessons(), func(l careerLesson) bool { return l.ID == in.Assignment }) {
			return nil, missing
		}
		x, err := careerRow(a, "profile", true)
		if err != nil {
			return nil, err
		}
		profile := newCareerProfile()
		if x.Version > 0 {
			if err = json.Unmarshal(x.Data, &profile); err != nil {
				return nil, err
			}
		}
		if len(profile.References) >= 150 {
			return nil, bad("Remove an old assignment reference first")
		}
		profile.References = append(profile.References, browserReference{ID: randomID(), Title: in.Title, Assignment: in.Assignment, URL: in.URL, Text: in.Text})
		_, e = a.save(x, profile)
	case "Music", "Cinema":
		host := strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(mustBrowserHost(in.URL), "www."), "m."))
		action := "direct"
		if host == "youtube.com" || host == "youtu.be" {
			action = "add"
		}
		var out any
		out, e = manageYoutube(a, youtubeInput{Op: action, URL: in.URL, Title: in.Title})
		if e == nil {
			job, _ = out.(fields)["id"].(string)
			if job == "" {
				return nil, missing
			}
			result["job"] = job
		}
	case "Podcast", "Follow":
		var out any
		out, e = musicPodcasts(a, "subscribe", musicInput{Feed: podcastConfig{URL: in.URL, Title: in.Title, Private: true}})
		if e == nil {
			data := out.(fields)
			result["existing"] = data["existing"]
			if in.Kind == "Follow" {
				id, _ := data["id"].(string)
				item, err := a.get(id, true)
				if err != nil {
					return nil, err
				}
				var cfg podcastConfig
				if !item.Owned || item.Kind != "feed" || json.Unmarshal(item.Data, &cfg) != nil {
					return nil, forbidden
				}
				if !cfg.Notify {
					cfg.Notify = true
					_, e = a.save(item, cfg)
				}
			}
		}
	case "Focus":
		if !slices.Contains([]string{"start", "pause", "resume", "finish"}, in.Command) {
			return nil, forbidden
		}
		cmd := mindInput{Command: in.Command, Version: in.Version}
		if in.Command == "start" {
			cmd.Mode = "Focus"
			cmd.Activity = "Work"
			cmd.Plan = focusPlan{Label: in.Title, Work: in.Minutes, Rest: 5, Long: 10, Every: 1, Rounds: 1, Goal: in.Minutes}
			if in.Title == "" || !cmd.Plan.valid() {
				return nil, bad("Check the objective and duration")
			}
		}
		var data any
		data, e = mindTimer(a, cmd)
		if e == nil {
			d := data.(fields)
			if d["stale"] == true {
				return nil, problem{409, "Focus changed on another device"}
			}
			result["timer"] = d["timer"]
		}
	}
	if e != nil {
		return nil, e
	}
	receipts = append([]browserReceipt{{key, sig, job, enrollment.BrowserDevice, now}}, receipts[:min(199, len(receipts))]...)
	if _, e = a.save(row, receipts); e != nil {
		return nil, e
	}
	return result, a.check()
}

func mustBrowserHost(address string) string {
	u, _ := url.Parse(address)
	return strings.ToLower(u.Hostname())
}
