package service

import (
	"bytes"
	"encoding/json"
	academymodel "lifeos/backend/academy/model"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	dailysessions "lifeos/backend/daily/sessions"
	homemodel "lifeos/backend/home/model"
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	musicmodel "lifeos/backend/music/model"
	musicservice "lifeos/backend/music/service"
	projectspkg "lifeos/backend/projects"
	"lifeos/backend/worklab"
	worklabmodel "lifeos/backend/worklab/model"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Only a signed-in portal session can perform these explicit actions. Device
// upload credentials are not accepted. The pairing's member must still match
// when the save commits, even if a second tab switched accounts.
func BrowserAction(s *platform.Server, owner platform.AppRequest, r *http.Request) (any, error) {
	var in homemodel.BrowserActionInput
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	if in.Member != owner.ID || !dailymodel.BrowserDeviceID.MatchString(in.Key) || len(in.Title) > 480 || len(in.Text) > 12000 || len(in.URL) > 4096 {
		return nil, platform.Forbidden
	}
	// The portal cookie is not itself permission to submit a browser action.
	// Require this session's live browser enrollment. Previous clients did
	// not supply the device id, but still prove a matching browser session.
	var proof string
	var sealed []byte
	if err := owner.Tx.QueryRowContext(owner.Ctx, "SELECT proof,selection FROM lifeos_daily_device WHERE session_key=$1 FOR SHARE", owner.Session).Scan(&proof, &sealed); err != nil {
		return nil, platform.Forbidden
	}
	contents, err := platform.AppSeal("daily", owner.ID, "device/"+proof, sealed, false)
	var enrollment dailymodel.DailyEnrollment
	if err != nil || json.Unmarshal(contents, &enrollment) != nil || enrollment.BrowserMember != owner.ID || enrollment.BrowserDevice == "" || in.Device != "" && enrollment.BrowserDevice != in.Device {
		return nil, platform.Forbidden
	}
	app := map[string]string{"Card": "learning", "Project": "projects", "Event": "daily", "Assignment": "careers", "Assignments": "careers", "Podcast": "music", "Follow": "music", "Music": "music", "Cinema": "cinema", "Focus": "mind"}[in.Kind]
	if app == "" {
		return nil, platform.Forbidden
	}
	policy, e := s.AppPolicy(owner.Ctx, owner.Tx, platform.AppSession{Member: owner.Member, Session: owner.Session, App: app})
	if e != nil {
		return nil, e
	}
	if e = policy.Check(); e != nil {
		return nil, e
	}
	a := platform.AppRequest{Ctx: owner.Ctx, Tx: owner.Tx, AppSession: policy}
	if in.Kind == "Assignments" {
		out := []platform.Fields{}
		for _, l := range worklabmodel.CareerLessons() {
			out = append(out, platform.Fields{"id": l.ID, "title": l.Title, "track": l.Track})
		}
		return platform.Fields{"assignments": out}, nil
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Kind != "Focus" {
		source, err := url.Parse(in.URL)
		if err != nil || source.Hostname() == "" || source.User != nil || source.Scheme != "https" || in.Title == "" {
			return nil, platform.Bad("Check the title and provide an HTTPS source without credentials")
		}
	}
	if in.Kind == "Focus" && in.Command == "" {
		return dailysessions.MindTimer(a, dailymodel.MindInput{})
	}
	// Atomically journal successful actions with their destination. No copies
	// of page content are held outside the chosen destination.
	row, e := a.Personal("browser-actions", "accepted")
	if e != nil {
		return nil, e
	}
	var receipts []homemodel.BrowserReceipt
	if row.Version > 0 {
		if e = json.Unmarshal(row.Data, &receipts); e != nil {
			return nil, e
		}
	}
	key := in.Key
	in.Key = ""
	raw, _ := json.Marshal(in)
	sig := platform.Digest(string(raw))
	now := time.Now().UnixMilli()
	for _, prev := range receipts {
		if prev.Key == key && prev.Signature != sig {
			return nil, platform.Problem{Code: 409, Text: "That save already completed with different values."}
		}
		if prev.Key == key || (prev.Signature == sig && now-prev.At < 300000) {
			return platform.Fields{"duplicate": true, "job": prev.Job}, nil
		}
	}
	pack := func(data platform.Fields) *http.Request {
		b, _ := json.Marshal(data)
		req, _ := http.NewRequestWithContext(a.Ctx, "POST", "/", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		return req
	}
	result := platform.Fields{"accepted": true}
	job := ""
	switch in.Kind {
	case "Event":
		if _, err := time.LoadLocation(in.Zone); err != nil || in.Zone == "" || in.Start <= 0 || in.End <= in.Start || in.End-in.Start > 86400000 {
			return nil, platform.Bad("Check the time, timezone and duration")
		}
		e = dailysessions.DailyApply(a, dailymodel.DailyAccess{"daily": a}, dailyrecords.DailyChange{Token: key, Entry: dailyrecords.DailyRecord{Kind: "event", Title: in.Title, Source: "manual", Start: in.Start, End: in.End, Zone: in.Zone, Note: in.URL}})
	case "Project":
		if in.Due != "" {
			if _, err := time.Parse(time.DateOnly, in.Due); err != nil {
				return nil, platform.Bad("Check the due date")
			}
		}
		_, e = projectspkg.ProjectsWorkspace(a, "workspace", pack(platform.Fields{"tab": "Home", "op": "captureTask", "values": platform.Fields{"title": in.Title, "link": in.URL, "due": in.Due}}))
	case "Card":
		_, e = academymodel.StudyLinks(a, pack(platform.Fields{"command": "create", "key": key, "card": academymodel.StudyLink{Source: academymodel.StudyLocator{App: "web", ID: key, Document: in.URL}, Question: in.Title, Answer: in.Text}}))
	case "Assignment":
		if !slices.ContainsFunc(worklabmodel.CareerLessons(), func(l worklabmodel.CareerLesson) bool { return l.ID == in.Assignment }) {
			return nil, platform.Missing
		}
		x, err := worklabmodel.CareerRow(a, "profile", true)
		if err != nil {
			return nil, err
		}
		profile := worklab.NewCareerProfile()
		if x.Version > 0 {
			if err = json.Unmarshal(x.Data, &profile); err != nil {
				return nil, err
			}
		}
		if len(profile.References) >= 150 {
			return nil, platform.Bad("Remove an old assignment reference first")
		}
		profile.References = append(profile.References, homemodel.BrowserReference{ID: platform.RandomID(), Title: in.Title, Assignment: in.Assignment, URL: in.URL, Text: in.Text})
		_, e = a.Save(x, profile)
	case "Music", "Cinema":
		host := strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(homemodel.MustBrowserHost(in.URL), "www."), "m."))
		action := "direct"
		if host == "youtube.com" || host == "youtu.be" {
			action = "add"
		}
		var out any
		out, e = mediamodel.ManageYoutube(a, mediamodel.YoutubeInput{Op: action, URL: in.URL, Title: in.Title})
		if e == nil {
			job, _ = out.(platform.Fields)["id"].(string)
			if job == "" {
				return nil, platform.Missing
			}
			result["job"] = job
		}
	case "Podcast", "Follow":
		var out any
		out, e = musicservice.MusicPodcasts(a, "subscribe", musicservice.MusicInput{Feed: musicmodel.PodcastConfig{URL: in.URL, Title: in.Title, Private: true}})
		if e == nil {
			data := out.(platform.Fields)
			result["existing"] = data["existing"]
			if in.Kind == "Follow" {
				id, _ := data["id"].(string)
				item, err := a.Get(id, true)
				if err != nil {
					return nil, err
				}
				var cfg musicmodel.PodcastConfig
				if !item.Owned || item.Kind != "feed" || json.Unmarshal(item.Data, &cfg) != nil {
					return nil, platform.Forbidden
				}
				if !cfg.Notify {
					cfg.Notify = true
					_, e = a.Save(item, cfg)
				}
			}
		}
	case "Focus":
		if !slices.Contains([]string{"start", "pause", "resume", "finish"}, in.Command) {
			return nil, platform.Forbidden
		}
		cmd := dailymodel.MindInput{Command: in.Command, Version: in.Version}
		if in.Command == "start" {
			cmd.Mode = "Focus"
			cmd.Activity = "Work"
			cmd.Plan = dailymodel.FocusPlan{Label: in.Title, Work: in.Minutes, Rest: 5, Long: 10, Every: 1, Rounds: 1, Goal: in.Minutes}
			if in.Title == "" || !cmd.Plan.Valid() {
				return nil, platform.Bad("Check the objective and duration")
			}
		}
		var data any
		data, e = dailysessions.MindTimer(a, cmd)
		if e == nil {
			d := data.(platform.Fields)
			if d["stale"] == true {
				return nil, platform.Problem{Code: 409, Text: "Focus changed on another device"}
			}
			result["timer"] = d["timer"]
		}
	}
	if e != nil {
		return nil, e
	}
	receipts = append([]homemodel.BrowserReceipt{{Key: key, Signature: sig, Job: job, Device: enrollment.BrowserDevice, At: now}}, receipts[:min(199, len(receipts))]...)
	if _, e = a.Save(row, receipts); e != nil {
		return nil, e
	}
	return result, a.Check()
}
