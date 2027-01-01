package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Preserve the identifiers accepted by pre-Daily clients. A read never rewrites
// a member's saved order. Favorite and unfavorite work across both generations.
func (p preferences) dailyView(modern bool) preferences {
	adapt := func(k string) string {
		if modern && (k == "mind" || k == "health") {
			return "daily"
		}
		if !modern && k == "daily" {
			return "health"
		}
		return k
	}
	group := func(keys []string) []string {
		out := []string{}
		for _, k := range keys {
			x := adapt(k)
			if !slices.Contains(out, x) {
				out = append(out, x)
			}
		}
		return out
	}
	p.Favorites = group(p.Favorites)
	p.AppOrder = group(p.AppOrder)
	p.DefaultApp = adapt(p.DefaultApp)
	return p
}

type dailyRecord struct {
	Browser    *browserMix        `json:"browser,omitempty"`
	Flow       []dailyStep        `json:"flow,omitempty"`
	Run        *dailyRun          `json:"run,omitempty"`
	Kind       string             `json:"kind"`
	Title      string             `json:"title"`
	Start      int64              `json:"start"`
	End        int64              `json:"end"`
	Zone       string             `json:"zone"`
	Category   string             `json:"category"`
	Note       string             `json:"note"`
	Repeat     string             `json:"repeat"`
	Priority   string             `json:"priority"`
	Color      string             `json:"color"`
	Source     string             `json:"source"`
	Confidence string             `json:"confidence"`
	Done       bool               `json:"done"`
	Shared     bool               `json:"shared"`
	Reminder   int                `json:"reminder"`
	Before     int                `json:"before"`
	After      int                `json:"after"`
	Value      float64            `json:"value"`
	Unit       string             `json:"unit"`
	Steps      []string           `json:"steps,omitempty"`
	Values     map[string]float64 `json:"values,omitempty"`
	Options    map[string]string  `json:"options,omitempty"`
}
type dailyChange struct {
	Token    string      `json:"token"`
	ID       string      `json:"id"`
	Version  int         `json:"version"`
	External string      `json:"external"`
	Remove   bool        `json:"remove"`
	Entry    dailyRecord `json:"entry"`
}
type dailyInput struct {
	PlanCheck     *dailyPlanCheck `json:"planCheck,omitempty"`
	Separate      bool            `json:"separate"`
	BrowserMember string          `json:"browserMember,omitempty"`
	Command       string          `json:"command"`
	PlanVersion   int             `json:"planVersion"`
	Day           string          `json:"day"`
	Zone          string          `json:"zone"`
	Days          int             `json:"days"`
	Changes       []dailyChange   `json:"changes"`
	Confirm       bool            `json:"confirm"`
	ID            string          `json:"id"`
	Version       int             `json:"version"`
}

var dailyKinds = strings.Fields("preferences event task appointment shift medication block work timeline routine routine-run completion profile rule focus-log override place usage browser activity sleep measurement nutrition grocery plan preset coffee reflection meditation thought soundscape budget classification suggestion photo recipe training")
var dailyBrowserHost = regexp.MustCompile(`^[a-z0-9_-][a-z0-9._-]*\.[a-z0-9_-]+\.?$`)
var dailyKey = regexp.MustCompile("^[a-zA-Z0-9._:/+-]{8,220}$")

func dailyScope(kind string) string {
	switch kind {
	case "sleep", "activity", "measurement", "nutrition", "photo", "recipe", "training", "coffee", "medication":
		return "health"
	case "reflection", "meditation", "thought", "soundscape", "profile", "rule", "focus-log":
		return "mind"
	}
	return "daily"
}
func (v *dailyRecord) validate() error {
	if v.Kind != "browser" && v.Browser != nil {
		return bad("Browsing summaries require a browser entry")
	}
	if e := v.validateFocus(); e != nil {
		return e
	}
	if e := v.checkRoutine(); e != nil {
		return e
	}
	v.Title = strings.TrimSpace(v.Title)
	if !slices.Contains(dailyKinds, v.Kind) || v.Title == "" || len(v.Title) > 380 || len(v.Note) > 24000 || len(v.Category) > 180 || len(v.Unit) > 48 || len(v.Priority) > 32 || len(v.Color) > 32 || len(v.Source) > 64 || len(v.Confidence) > 32 || len(v.Zone) > 90 || v.Start < 0 || v.Start > 7258118400000 || v.End < v.Start || v.End-v.Start > int64(367*24*time.Hour/time.Millisecond) || v.Reminder < 0 || v.Reminder > 43200 || v.Before < 0 || v.After < 0 || v.Before > 1440 || v.After > 1440 || v.Value < -1e10 || v.Value > 1e10 {
		return bad("Check the Daily entry, times and amounts")
	}
	if v.Zone == "" || v.Zone == "Local" {
		return bad("Choose a time zone")
	}
	if _, e := time.LoadLocation(v.Zone); e != nil {
		return bad("Unknown time zone")
	}
	if v.Kind == "measurement" && v.Category == "" {
		return bad("Choose a measurement category")
	}
	if v.Shared && (v.Kind != "event" || v.Source != "manual" || len(v.Steps)+len(v.Values)+len(v.Options) != 0) {
		return bad("Only a manually shared calendar event can be visible to the household")
	}
	if !slices.Contains([]string{"", "none", "daily", "weekdays", "weekends", "weekly", "monthly", "yearly"}, v.Repeat) {
		return bad("Choose a repeat pattern")
	}
	if v.Repeat != "" && v.Repeat != "none" && v.Start == 0 {
		return bad("A repeating item needs a date")
	}
	if len(v.Options) > 220 || len(v.Steps) > 300 || len(v.Values) > 730 {
		return bad("This entry has too many fields")
	}
	for _, s := range v.Steps {
		if len(s) > 2000 {
			return bad("Shorten a step")
		}
	}
	for k, s := range v.Options {
		if len(k) > 200 || len(s) > 24000 {
			return bad("Shorten the setting")
		}
	}
	for k, n := range v.Values {
		if len(k) > 200 || n < -1e12 || n > 1e12 {
			return bad("Check the values")
		}
	}
	switch v.Kind {
	case "place":
		if v.Start <= 0 || v.End <= v.Start || v.End-v.Start > 24*60*60*1000 || v.Source != "Daily places" || v.Shared || len(v.Title) > 160 || len(v.Note) > 0 || len(v.Values)+len(v.Options)+len(v.Steps) > 0 {
			return bad("Only private, named visits up to one day are supported")
		}
	case "reflection":
		for _, key := range []string{"mood", "energy", "stress", "motivation"} {
			if n := v.Values[key]; n < 0 || n > 5 || n != float64(int(n)) {
				return bad("Use whole ratings from 1 to 5 or leave a rating empty")
			}
		}
	case "work", "sleep", "activity", "timeline", "block", "shift", "event", "appointment", "meditation":
		if v.Start == 0 || v.End <= v.Start {
			return bad("The end must follow the start")
		}
	case "budget":
		if v.Value < 1 || v.Value > 1440 || v.Value != float64(int(v.Value)) {
			return bad("Choose one to 1440 whole minutes per day")
		}
		v.Unit = "min"
	case "browser":
		if v.Source != "Chrome" || v.Start <= 0 || v.End <= v.Start || v.End-v.Start > 27*3600000 || len(v.Values) == 0 {
			return bad("Invalid browsing summary")
		}
		var minutes float64
		for k, n := range v.Values {
			host, ok := strings.CutPrefix(k, "site:")
			if !ok || !dailyBrowserHost.MatchString(host) || strings.Contains(host, "..") || n < 0 || n > 1620 {
				return bad("Invalid domain summary")
			}
			minutes += n
		}
		if !v.Browser.valid(minutes) || !v.Browser.bounded(v.Start, v.End) {
			return bad("Invalid browser category or switching summary")
		}
		if minutes*60000 > float64(v.End-v.Start)+1 {
			return bad("Browsing time exceeds the observed window")
		}
	case "usage":
		if (v.Source != "Android" && v.Source != "Windows") || v.Start == 0 || v.End <= v.Start || v.End-v.Start > 27*3600000 || v.Value < 0 || v.Value > 1620 {
			return bad("Check the usage interval")
		}
	case "rule":
		if v.Options["approved"] != "yes" {
			return bad("Review the rule before enabling it")
		}
	case "preferences":
		for k, s := range v.Options {
			if key, auto := strings.CutPrefix(k, "auto/"); auto && (!slices.Contains(dailyControlKeys, key) || s != "yes" && s != "no") {
				return bad("Choose a valid automation switch")
			}
		}
		if n := v.Options["patternDays"]; n != "" && !slices.Contains([]string{"5", "7", "10", "14"}, n) {
			return bad("Choose the minimum days for schedule suggestions")
		}
		if v.Options["mode"] != "" && !slices.Contains([]string{"Passive", "Assisted", "Proactive", "Custom"}, v.Options["mode"]) {
			return bad("Choose an automation mode")
		}
	}
	if v.Kind == "sleep" && v.End-v.Start > 48*3600000 {
		return bad("Check sleep times")
	}
	return nil
}

// A custom switch can only narrow an existing approval. Omitted switches
// preserve choices made before the individual controls were introduced.
var dailyControlKeys = strings.Fields("routineTime routineWake routineWork routineAfter focusTime focusWork focusAfter focusStep focusComplete goalReview linksReview appReview quiet")

func (v dailyRecord) permits(key string) bool {
	return v.Options["mode"] != "Passive" && (v.Options["mode"] != "Custom" || v.Options["auto/"+key] != "no")
}

func dailyStartControl(trigger string, focus bool) string {
	if focus {
		switch trigger {
		case "Scheduled":
			return "focusTime"
		case "Work":
			return "focusWork"
		case "After work":
			return "focusAfter"
		case "Routine":
			return "focusStep"
		case "Completion":
			return "focusComplete"
		}
	} else {
		switch trigger {
		case "Scheduled":
			return "routineTime"
		case "Wake":
			return "routineWake"
		case "Work":
			return "routineWork"
		case "After work":
			return "routineAfter"
		}
	}
	return ""
}

type dailyAccess map[string]appRequest

func (s *server) dailyRoutes(register func(string, endpoint)) {
	s.registerApp(register, "daily", strings.Fields("life-progress journey continuation recaps agenda coach board sync export purge routine purchases widget device browser-connect browser-action calendar limits limit-enroll work-links clock-summary media-summary wellbeing"), s.dailyAPI)
	register("POST /api/v1/daily/widget-refresh", s.widgetRefresh)
	register("POST /api/v1/daily/route-import", s.routeImport)
	register("POST /api/v1/daily/device-import", s.deviceImport)
}
func (s *server) dailyAPI(a appRequest, op string, r *http.Request) (any, error) {
	if op == "limit-enroll" {
		return s.limitEnrollment(a, r)
	}
	if op == "limits" {
		var in limitRequest
		if e := decode(r, &in); e != nil {
			return nil, e
		}
		return s.handleLimits(a, in, "")
	}
	if op == "work-links" {
		return dailyWorkLinks(a, r)
	}
	if op == "clock-summary" {
		return s.dailyClockSummary(a, r)
	}
	if op == "media-summary" {
		return s.dailyMediaSummary(a, r)
	}
	if op == "wellbeing" {
		return s.dailyNudge(a, r)
	}
	if op == "life-progress" {
		return s.lifeProgress(a, r)
	}
	if op == "continuation" {
		return s.wellbeingContinuation(a, r)
	}
	if op == "recaps" {
		return s.wellbeingRecap(a, r)
	}
	if op == "agenda" {
		return s.wellbeingAgenda(a, r)
	}
	if op == "journey" {
		return dailyJourney(a, r)
	}
	if op == "coach" {
		return s.coachAPI(a, r)
	}
	if op == "calendar" {
		return dailyCalendarAPI(a, r)
	}
	if op == "browser-action" {
		return s.browserAction(a, r)
	}
	if op == "browser-connect" {
		var req struct {
			Device    string `json:"device"`
			Limits    bool   `json:"limits"`
			Reminders bool   `json:"reminders,omitempty"`
			Dashboard bool   `json:"dashboard,omitempty"`
			Clock     bool   `json:"clock,omitempty"`
			Member    string `json:"member"`
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		if !browserDeviceID.MatchString(req.Device) || (req.Member != "" && req.Member != a.ID) {
			return nil, forbidden
		}
		out, err := s.enrollDevice(a, dailyEnrollment{Dashboard: req.Dashboard, Limits: req.Limits, Reminders: req.Reminders, Clock: req.Clock, deviceSelection: deviceSelection{Sources: []string{"browser"}}, BrowserDevice: req.Device, BrowserMember: a.ID})
		if err != nil {
			return nil, err
		}
		out.(fields)["member"] = a.ID
		return out, nil
	}
	if op == "device" {
		return s.deviceSettings(a, r)
	}
	if op == "widget" {
		return s.widgetSettings(a, r)
	}
	if op == "purchases" {
		return s.recipePurchases(a, r)
	}
	var in dailyInput
	if e := decode(r, &in); e != nil {
		return nil, e
	}
	loc, e := time.LoadLocation(in.Zone)
	if e != nil || in.Zone == "" || in.Zone == "Local" {
		return nil, bad("Choose a valid local zone")
	}
	date, e := time.ParseInLocation(time.DateOnly, in.Day, loc)
	if e != nil || in.Days < 1 || in.Days > 366 {
		return nil, bad("Choose up to one year")
	}
	access := dailyAccess{"daily": a}
	grants := fields{}
	for _, name := range []string{"health", "mind"} {
		g, err := s.appSession(a.ctx, a.tx, r, name)
		if err != nil {
			return nil, err
		}
		grants[name] = fields{"allowed": g.Allowed, "locked": g.Locked, "expires": g.Until, "pinEnabled": g.Protected, "widgetAllowed": !a.Protected && !g.Protected && g.check() == nil}
		if g.check() == nil {
			access[name] = appRequest{a.ctx, a.tx, g}
		}
	}
	if op == "sync" || op == "purge" || op == "routine" {
		if _, e = a.tx.ExecContext(a.ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,943))", a.ID); e != nil {
			return nil, e
		}
		if op == "routine" {
			if err := a.routineCommand(in, time.Now()); err != nil {
				return nil, err
			}
			return done, nil
		}
		if op == "purge" {
			if !in.Confirm || len(access) != 3 {
				return nil, bad("Unlock Body and Mind and confirm removal of Daily records")
			}
			if e = clearRoutes(a); e != nil {
				return nil, e
			}
			if _, e = a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_daily_device WHERE session_key IN (SELECT digest FROM sessions WHERE member=$1)", a.ID); e != nil {
				return nil, e
			}
			if _, e = a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_daily_widget WHERE session_key IN (SELECT digest FROM sessions WHERE member=$1)", a.ID); e != nil {
				return nil, e
			}
			_, e = a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_item WHERE app='daily' AND owner=$1", a.ID)
			if e != nil {
				return nil, e
			}
			_, e = a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_notice WHERE member=$1 AND app='daily'", a.ID)
			return done, e
		}
		if len(in.Changes) == 0 || len(in.Changes) > 250 {
			return nil, bad("Send between 1 and 250 changes")
		}
		if in.PlanCheck != nil {
			replay, err := in.PlanCheck.validate(a, r)
			if err != nil {
				return nil, err
			}
			if replay {
				return done, nil
			}
		}
		for _, change := range in.Changes {
			// A session cookie may have changed in another tab since the extension
			// checked its pairing. Never write this profile into a different account.
			if change.Entry.Kind == "browser" && !change.Remove && in.BrowserMember != a.ID {
				return nil, forbidden
			}
			if e = dailyApply(a, access, change); e != nil {
				return nil, e
			}
		}
		return done, nil
	}
	key, e := appProof("daily", a.ID, "offline", "v1")
	if e != nil {
		return nil, e
	}
	out := fields{"grants": grants, "key": key, "day": in.Day, "zone": loc.String()}
	all := []appItem{}
	records := []dailyRecord{}
	sharing := true
	if in.Separate && op == "board" {
		_, p, e := getCoach(a)
		if e != nil {
			return nil, e
		}
		sharing = p["share"] == "yes"
	}
	allowed := []string{}
	for _, k := range dailyKinds {
		if !sharing && (dailyScope(k) == "health" || slices.Contains([]string{"reflection", "meditation", "thought"}, k)) {
			continue
		}
		if _, ok := access[dailyScope(k)]; ok {
			allowed = append(allowed, k)
		}
	}
	cursor := ""
	for {
		items, next, err := a.items(allowed, cursor)
		if err != nil {
			return nil, err
		}
		for _, x := range items {
			if !x.Owned && (op == "export" || x.Kind != "event" || x.Audience != "household") {
				continue
			}
			var v dailyRecord
			if err = json.Unmarshal(x.Data, &v); err != nil {
				return nil, err
			}
			if op != "export" && dailyTransient(v) && v.End > 0 && v.End < date.AddDate(0, 0, -in.Days-1).UnixMilli() {
				continue
			}
			all = append(all, x)
			records = append(records, v)
		}
		if next == "" {
			break
		}
		cursor = next
	}
	if e = appendSubscriptions(a, out, &all, &records); e != nil {
		return nil, e
	}
	out["items"] = all
	if op == "board" {
		out["calendarRevision"] = calendarRevision(all)
	}
	var entries []healthRow
	var targets map[string]float64
	if h, ok := access["health"]; ok && sharing {
		v, err := healthSnapshot(h, healthInput{Day: in.Day, Zone: in.Zone, Days: in.Days})
		if err != nil {
			return nil, err
		}
		body := v.(fields)
		delete(body, "key")
		entries = body["entries"].([]healthRow)
		targets = body["targets"].(map[string]float64)
		out["body"] = body
	}
	var state focusState
	var mind []mindRecord
	if m, ok := access["mind"]; ok {
		response, err := mindTimer(m, mindInput{})
		if err != nil {
			return nil, err
		}
		out["focus"] = response
		state = response.(fields)["timer"].(focusState)
		history := []appItem{}
		cursor = ""
		for {
			if !sharing {
				break
			}
			group, next, err := m.items(mindKinds("mind"), cursor)
			if err != nil {
				return nil, err
			}
			for _, x := range group {
				if !x.Owned {
					continue
				}
				var item mindRecord
				if err = json.Unmarshal(x.Data, &item); err != nil {
					return nil, err
				}
				mind = append(mind, item)
				history = append(history, x)
			}
			if next == "" {
				break
			}
			cursor = next
		}
		out["mind"] = history
	}
	if op == "export" {
		delete(out, "key")
	} else {
		report := dailyReport(date, in.Days, records, entries, targets, state, mind, all)
		if date.Format(time.DateOnly) == time.Now().In(loc).Format(time.DateOnly) {
			report["patterns"] = dailyPatterns(date, in.Days, all, records, state)
		}
		out["report"] = report
	}
	for _, gate := range access {
		if e = gate.check(); e != nil {
			return nil, e
		}
	}
	return out, nil
}
func dailyTransient(v dailyRecord) bool {
	return slices.Contains([]string{"usage", "browser", "place", "timeline", "sleep", "work", "activity", "coffee", "measurement", "completion", "override", "meditation", "reflection"}, v.Kind)
}
func dailyApply(a appRequest, access dailyAccess, c dailyChange) error {
	if !dailyKey.MatchString(c.Token) || len(c.ID) > 150 || c.Version < 0 {
		return bad("Choose a valid change identifier")
	}
	k, e := appProof("daily", a.ID, "mutation", c.Token)
	if e != nil {
		return e
	}
	n, e := a.tx.ExecContext(a.ctx, "INSERT INTO lifeos_daily_mutation(member,proof) VALUES($1,$2) ON CONFLICT DO NOTHING", a.ID, digest(k))
	if e != nil {
		return e
	}
	if count, _ := n.RowsAffected(); count == 0 {
		return nil
	}
	v := c.Entry
	// Skip historical imports without failing newer samples in the same batch.
	if c.External != "" && c.ID == "" && !c.Remove && v.Start > 0 {
		scope := ""
		switch v.Kind {
		case "browser", "usage":
			scope = "browser"
		case "place":
			scope = "routes"
		case "activity", "sleep", "measurement":
			scope = "wellbeing"
		case "event":
			scope = "planning"
		case "timeline", "completion":
			scope = "time"
		}
		if scope != "" {
			cutoff, err := privacyCutoff(a, scope)
			if err != nil {
				return err
			}
			if v.Start <= cutoff {
				return nil
			}
		}
	}
	x := appItem{Kind: v.Kind, Audience: "private"}
	if c.ID != "" {
		x, e = a.get(c.ID, true)
		if errors.Is(e, sql.ErrNoRows) {
			return missing
		}
		if e != nil {
			return e
		}
		if !x.Owned || x.Kind == "subscription" || x.Kind == "routine-run" || x.Kind == "focus-log" {
			return missing
		}
		if _, ok := access[dailyScope(x.Kind)]; !ok {
			return forbidden
		}
		if x.Version != c.Version {
			return problem{409, "This entry changed elsewhere. Your edit remains on this device."}
		}
		if c.Remove {
			if e := invalidateBriefs(a); e != nil {
				return e
			}
			if x.Kind == "profile" || x.Kind == "rule" {
				logRow, err := a.personal("focus-log", x.ID)
				if err != nil {
					return err
				}
				if logRow.Version > 0 {
					if err = a.erase(logRow.ID, logRow.Version); err != nil {
						return err
					}
				}
			}
			if x.Kind == "routine" {
				slot, err := a.personal("routine-run", x.ID)
				if err != nil {
					return err
				}
				if slot.Version > 0 {
					if err = a.erase(slot.ID, slot.Version); err != nil {
						return err
					}
				}
			}
			if err := a.resolveDailyNotices(x.ID); err != nil {
				return err
			}
			return a.erase(x.ID, x.Version)
		}
		if x.Kind != v.Kind {
			return bad("Keep the original entry type")
		}
		if x.Kind == "completion" && x.Parent != "" {
			var prior dailyRecord
			if e = json.Unmarshal(x.Data, &prior); e != nil {
				return e
			}
			if v.End != prior.End {
				return bad("Keep the original routine completion time")
			}
		}
	} else if c.Remove || c.Version != 0 {
		return bad("Choose an existing record")
	}
	if e = validateRecipeLinks(a.ID, v); e != nil {
		return e
	}
	if e = v.validate(); e != nil {
		return e
	}
	if _, ok := access[dailyScope(v.Kind)]; !ok {
		return forbidden
	}
	if v.approvedFocus() && v.needsRoutine() {
		if ok, err := a.focusRoutineCurrent(v); err != nil {
			return err
		} else if !ok {
			return bad("Select the current version of your own active routine")
		}
	}
	for _, step := range v.Flow {
		if step.Profile == "" {
			continue
		}
		if _, ok := access["mind"]; !ok {
			return bad("Unlock Mind before saving linked focus steps")
		}
		if _, _, ok, e := a.routineFocus(step); e != nil {
			return e
		} else if !ok {
			return bad("Choose the current approved routine profile or unlink the step")
		}
	}
	if v.Kind == "preferences" && c.ID == "" {
		c.External = "daily.preferences"
	}
	if c.External != "" {
		if c.ID != "" || !dailyKey.MatchString(c.External) || !slices.Contains([]string{"preferences", "place", "usage", "browser", "activity", "sleep", "measurement", "timeline", "completion", "event", "classification", "budget", "suggestion"}, v.Kind) {
			return bad("Invalid import identifier")
		}
		if v.Shared {
			return bad("Imported items stay private")
		}
		k, err := appProof("daily", a.ID, "source/"+v.Kind, c.External)
		if err != nil {
			return err
		}
		id := digest(k)
		current, err := a.get(id, true)
		if errors.Is(err, sql.ErrNoRows) {
			x.ID = id
		} else if err != nil {
			return err
		} else {
			if !current.Owned || current.Kind != v.Kind {
				return missing
			}
			var old dailyRecord
			if err = json.Unmarshal(current.Data, &old); err != nil {
				return err
			}
			if old.Options["corrected"] == "yes" {
				return nil
			}
			if old.Kind == "preferences" {
				return problem{409, "Settings changed on another device. Review the pending update."}
			}
			if (old.Kind == "browser" || old.Kind == "usage") && old.End > v.End {
				// Day summaries are cumulative snapshots, not deltas. An older
				// in-flight tab or background callback cannot replace a newer one.
				return nil
			}
			if old.Source != v.Source || old.Shared {
				return nil
			}
			raw, _ := json.Marshal(v)
			if bytes.Equal(current.Data, raw) {
				return nil
			}
			x = current
		}
	} else if c.ID != "" && slices.Contains([]string{"usage", "activity", "sleep", "measurement", "timeline", "event"}, v.Kind) {
		if v.Options == nil {
			v.Options = map[string]string{}
		}
		v.Options["corrected"] = "yes"
	}
	x.Audience = "private"
	if v.Shared {
		x.Audience = "household"
	}
	saved, e := a.save(x, v)
	if e != nil {
		return e
	}
	now := time.Now()
	if e = a.dailySchedule(saved.ID, v, now); e != nil {
		return e
	}
	if v.Kind == "shift" && c.ID == "" && !v.Done && v.Start <= now.UnixMilli() && now.UnixMilli() < min(v.End, v.Start+60000) {
		return a.dailySignal("Work", now)
	}
	return a.scheduleSignals(v, c.External != "", now)
}
