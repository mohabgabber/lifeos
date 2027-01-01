package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type deviceSelection struct {
	Sources []string `json:"sources"`
}

// The extension may submit only its own cumulative Chrome domain totals.
const dailyExtensionOrigin = "chrome-extension://dpkdaodfpjhoglekhbcfbbfdoeiakiog"

func dailyExtensionRequest(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == "/api/v1/daily/device-import" &&
		r.Header.Get("Origin") == dailyExtensionOrigin && r.Header.Get("Cookie") == "" &&
		strings.HasPrefix(r.Header.Get("Authorization"), "Device ")
}

var browserDeviceID = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")

type dailyEnrollment struct {
	Dashboard bool `json:"dashboard,omitempty"`
	Clock     bool `json:"clock,omitempty"`
	Reminders bool `json:"reminders,omitempty"`
	Limits    bool `json:"limits,omitempty"`
	deviceSelection
	BrowserDevice string `json:"browserDevice,omitempty"`
	BrowserMember string `json:"browserMember,omitempty"`
}

type deviceSample struct {
	External string      `json:"external"`
	Entry    dailyRecord `json:"entry"`
}

func (s *server) deviceAccess(a appRequest) (dailyAccess, error) {
	if a.Protected || a.check() != nil {
		return nil, forbidden
	}
	g, e := s.appPolicy(a.ctx, a.tx, appSession{member: a.member, Session: a.Session, App: "health"})
	if e != nil {
		return nil, e
	}
	if g.Protected || g.check() != nil {
		return nil, forbidden
	}
	return dailyAccess{"daily": a, "health": {a.ctx, a.tx, g}}, nil
}

func (s *server) deviceSettings(a appRequest, r *http.Request) (any, error) {
	var in dailyEnrollment
	if e := decode(r, &in); e != nil {
		return nil, e
	}
	return s.enrollDevice(a, in)
}
func (s *server) enrollDevice(a appRequest, in dailyEnrollment) (any, error) {
	if len(in.Sources) == 0 {
		_, e := a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_daily_device WHERE session_key=$1", a.Session)
		return done, e
	}
	if _, e := s.deviceAccess(a); e != nil {
		return nil, e
	}
	valid := strings.Fields("training rest vitals recovery movement usage calendar sleep fallback phone")
	if in.BrowserDevice != "" || in.BrowserMember != "" {
		if !browserDeviceID.MatchString(in.BrowserDevice) || in.BrowserMember != a.ID || !slices.Equal(in.Sources, []string{"browser"}) {
			return nil, forbidden
		}
		valid = []string{"browser"}
	}
	for i, k := range in.Sources {
		if !slices.Contains(valid, k) || slices.Contains(in.Sources[:i], k) {
			return nil, bad("Choose valid device sources")
		}
	}
	token := randomID()
	proof := digest("device-import/" + token)
	raw, _ := json.Marshal(in)
	sealed, e := appSeal("daily", a.ID, "device/"+proof, raw, true)
	if e != nil {
		return nil, e
	}
	_, e = a.tx.ExecContext(a.ctx, `INSERT INTO lifeos_daily_device(session_key,proof,selection) VALUES($1,$2,$3)
 ON CONFLICT(session_key) DO UPDATE SET proof=excluded.proof,selection=excluded.selection`, a.Session, proof, sealed)
	if e != nil {
		return nil, e
	}
	out := fields{"ticket": token}
	if in.BrowserDevice != "" {
		// A separate paired capability keeps the activity ticket write-only.
		key := randomID()
		row, err := a.personal("browser-profile-key", deviceID(a.Session))
		if err != nil {
			return nil, err
		}
		if _, err = a.save(row, digest("browser-profile/"+proof+"/"+key)); err != nil {
			return nil, err
		}
		out["profileTicket"] = key
		out["accountName"] = a.Name
	}
	if in.Reminders && in.BrowserDevice != "" {
		ticket := randomID()
		row, err := a.personal("browser-reminders", deviceID(a.Session))
		if err != nil {
			return nil, err
		}
		if _, err = a.save(row, digest("reminder/"+proof+"/"+ticket)); err != nil {
			return nil, err
		}
		out["reminderTicket"] = ticket
	}
	if in.Dashboard {
		if in.BrowserDevice == "" {
			return nil, forbidden
		}
		ticket := randomID()
		row, err := a.personal("browser-dashboard", deviceID(a.Session))
		if err != nil {
			return nil, err
		}
		if _, err = a.save(row, digest("dashboard/"+proof+"/"+ticket)); err != nil {
			return nil, err
		}
		out["dashboardTicket"] = ticket
	}
	if in.Clock {
		if in.BrowserDevice == "" {
			return nil, forbidden
		}
		ticket := randomID()
		row, err := a.personal("browser-clock", deviceID(a.Session))
		if err != nil {
			return nil, err
		}
		if _, err = a.save(row, digest("clock/"+proof+"/"+ticket)); err != nil {
			return nil, err
		}
		out["clockTicket"] = ticket
	}
	if in.Limits {
		if in.BrowserDevice == "" && !slices.Contains(in.Sources, "usage") {
			return nil, forbidden
		}
		ticket, err := a.issueLimitTicket(proof, false)
		if err != nil {
			return nil, err
		}
		out["limitsTicket"] = ticket
	}
	return out, nil
}

// Reconstruct the allowed operation from a reading. There is no item id,
// change command, reminder, audience, rule, or caller-selected mutation id.
func (m deviceSample) source(now time.Time) string {
	v := m.Entry
	retention := 12 * 24 * time.Hour
	if v.Kind == "browser" {
		retention = 365 * 24 * time.Hour
	}
	if !dailyKey.MatchString(m.External) || v.Start <= 0 || v.Start < now.Add(-retention).UnixMilli() ||
		v.End < v.Start || v.Shared || v.Done || v.Reminder != 0 || v.Before != 0 || v.After != 0 || v.Note != "" ||
		v.Repeat != "" || v.Run != nil || len(v.Flow)+len(v.Steps)+len(v.Options) != 0 {
		return ""
	}
	prefix := func(s string) bool { return strings.HasPrefix(m.External, s+"/") }
	if v.Kind == "event" && v.Source == "Android calendar" && prefix("calendar") && v.Start <= now.Add(31*24*time.Hour).UnixMilli() {
		return "calendar"
	}
	if v.Start > now.Add(5*time.Minute).UnixMilli() {
		return ""
	}
	if v.Source == "Phone sensor" && v.Kind == "measurement" && v.Category == "steps" && prefix("steps") && v.Value > 0 {
		return "phone"
	}
	if v.End > now.Add(5*time.Minute).UnixMilli() {
		return ""
	}
	switch v.Kind {
	case "browser":
		if v.Source == "Chrome" && prefix("chrome") && v.Title == "Browsing time" && v.Category == "" && v.Value == 0 && v.Unit == "" {
			return "browser"
		}
	case "sleep":
		switch {
		case v.Source == "Health Connect" && prefix("connect/sleep"):
			return "rest"
		case v.Source == "Sleep API" && prefix("sleep/gms") && (v.Confidence == "high estimate" || v.Confidence == "low estimate"):
			return "sleep"
		case v.Source == "Screen, charging and alarm" && prefix("fallback/night") && v.Confidence == "low estimate":
			return "fallback"
		}
	case "usage":
		if (v.Source == "Windows" && prefix("pc")) || (v.Source == "Android" && prefix("usage")) {
			return "usage"
		}
	case "activity":
		if v.Source == "Activity recognition" && prefix("movement") {
			return "movement"
		}
		if v.Source == "Health Connect" && prefix("connect/exercise") {
			return "training"
		}
	case "measurement":
		if v.Source == "Health Connect" && prefix("connect") && v.Start == v.End {
			switch v.Category {
			case "steps", "distance", "active kcal", "floors":
				return "training"
			case "resting heart", "breathing", "HRV":
				return "recovery"
			case "weight", "height", "heart", "oxygen", "body fat", "lean mass":
				return "vitals"
			}
		}
	}
	return ""
}

func (s *server) deviceImport(_ http.ResponseWriter, r *http.Request) (any, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Device ")
	if !ok || len(token) != 43 {
		return nil, unauthenticated
	}
	var in struct {
		Profile        *browserProfileRequest `json:"profile,omitempty"`
		ReminderTicket string                 `json:"reminderTicket,omitempty"`
		Dashboard      *browserDashboard      `json:"dashboard,omitempty"`
		Clock          *browserClockRequest   `json:"clock,omitempty"`
		Reminder       *reminderInput         `json:"reminder,omitempty"`
		Limits         *limitRequest          `json:"limits,omitempty"`
		LimitsTicket   string                 `json:"limitsTicket,omitempty"`
		RevokeLimits   bool                   `json:"revokeLimits,omitempty"`
		Revoke         bool                   `json:"revoke"`
		Samples        []deviceSample         `json:"samples"`
	}
	if e := decode(r, &in); e != nil {
		return nil, e
	}
	if len(in.Samples) > 50 {
		return nil, bad("Send up to 50 readings")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
	defer cancel()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	proof := digest("device-import/" + token)
	base := appSession{App: "daily"}
	var payload []byte
	e = tx.QueryRowContext(ctx, `SELECT d.session_key,s.member,m.role,d.selection,m.name FROM lifeos_daily_device d
 JOIN sessions s ON s.digest=d.session_key JOIN members m ON m.id=s.member
 WHERE d.proof=$1 AND s.expires>now() AND m.active FOR SHARE OF s,m`, proof).Scan(&base.Session, &base.ID, &base.Role, &payload, &base.Name)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, unauthenticated
	}
	if e != nil {
		return nil, e
	}
	if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,943))", base.ID); e != nil {
		return nil, e
	}
	// Recheck the proof under lock after any concurrent purge or rotation.
	var active int
	e = tx.QueryRowContext(ctx, "SELECT 1 FROM lifeos_daily_device WHERE proof=$1 FOR SHARE", proof).Scan(&active)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, unauthenticated
	}
	if e != nil {
		return nil, e
	}
	if in.Revoke {
		if len(in.Samples) != 0 || in.Profile != nil {
			return nil, forbidden
		}
		if _, e = tx.ExecContext(ctx, "DELETE FROM lifeos_daily_device WHERE proof=$1", proof); e != nil {
			return nil, e
		}
		return done, tx.Commit()
	}
	gate, e := s.appPolicy(ctx, tx, base)
	if e != nil {
		return nil, e
	}
	a := appRequest{ctx, tx, gate}
	access, e := s.deviceAccess(a)
	if e != nil {
		return nil, e
	}
	raw, e := appSeal("daily", a.ID, "device/"+proof, payload, false)
	if e != nil {
		return nil, e
	}
	var selection dailyEnrollment
	if e = json.Unmarshal(raw, &selection); e != nil {
		return nil, e
	}
	if dailyExtensionRequest(r) && selection.BrowserDevice == "" {
		return nil, forbidden
	}
	if in.Profile != nil {
		if selection.BrowserDevice == "" || selection.BrowserMember != a.ID || !dailyExtensionRequest(r) ||
			len(in.Samples) > 0 || in.Dashboard != nil || in.Clock != nil || in.Limits != nil || in.RevokeLimits || in.Reminder != nil {
			return nil, forbidden
		}
		res, err := a.browserProfile(proof, *in.Profile)
		if err != nil {
			return nil, err
		}
		return res, tx.Commit()
	}
	if in.Dashboard != nil {
		if !selection.Dashboard || selection.BrowserDevice == "" || selection.BrowserMember != a.ID || !dailyExtensionRequest(r) || len(in.Samples) > 0 || in.Clock != nil || in.Limits != nil || in.RevokeLimits || in.Reminder != nil {
			return nil, forbidden
		}
		data, err := s.browserSummary(a, proof, selection.BrowserDevice, *in.Dashboard)
		if err != nil {
			return nil, err
		}
		return data, tx.Commit()
	}
	if in.Clock != nil {
		if !selection.Clock || selection.BrowserDevice == "" || selection.BrowserMember != a.ID || !dailyExtensionRequest(r) || len(in.Samples) > 0 || in.Limits != nil || in.RevokeLimits || in.Reminder != nil {
			return nil, forbidden
		}
		data, err := s.browserClock(a, proof, *in.Clock)
		if err != nil {
			return nil, err
		}
		return data, tx.Commit()
	}
	if in.Reminder != nil {
		if !selection.Reminders || selection.BrowserDevice == "" || selection.BrowserMember != a.ID || !dailyExtensionRequest(r) || len(in.Samples) > 0 || in.Limits != nil || in.RevokeLimits {
			return nil, forbidden
		}
		row, err := a.personalSnapshot("browser-reminders", deviceID(a.Session))
		if err != nil {
			return nil, err
		}
		var secret string
		if len(in.ReminderTicket) != 43 || row.Version == 0 || json.Unmarshal(row.Data, &secret) != nil || secret != digest("reminder/"+proof+"/"+in.ReminderTicket) {
			return nil, forbidden
		}
		in.Reminder.Kind = "browser"
		data, err := s.nudgeCommand(a, *in.Reminder)
		if err != nil {
			return nil, err
		}
		return data, tx.Commit()
	}
	if in.Limits != nil || in.RevokeLimits {
		if len(in.LimitsTicket) != 43 {
			return nil, forbidden
		}
		grant, err := a.personal("limit-access", deviceID(a.Session))
		if err != nil {
			return nil, err
		}
		var credential string
		if grant.Version == 0 || json.Unmarshal(grant.Data, &credential) != nil || credential != digest("limit/"+proof+"/"+in.LimitsTicket) {
			return nil, forbidden
		}
		if in.RevokeLimits {
			if _, err = a.save(grant, ""); err != nil {
				return nil, err
			}
			return done, tx.Commit()
		}
		if len(in.Samples) > 0 || in.Limits.Rules != nil {
			return nil, forbidden
		}
		source := "android"
		if selection.BrowserDevice != "" && selection.BrowserMember == a.ID && slices.Contains(selection.Sources, "browser") {
			if in.Limits.Review != nil && !dailyExtensionRequest(r) {
				return nil, forbidden
			}
			source = "browser"
		} else if !slices.Contains(selection.Sources, "usage") {
			return nil, forbidden
		}
		result, err := s.handleLimits(a, *in.Limits, source)
		if err != nil {
			return nil, err
		}
		return result, tx.Commit()
	}
	now := time.Now()
	for _, m := range in.Samples {
		source := m.source(now)
		if source == "" || m.Entry.Browser != nil && source != "browser" || !slices.Contains(selection.Sources, source) {
			return nil, forbidden
		}
		v := m.Entry
		if source == "browser" {
			if selection.BrowserMember != a.ID || !browserDeviceID.MatchString(selection.BrowserDevice) || m.External != "chrome/"+selection.BrowserDevice+"/"+strconv.FormatInt(v.Start, 10) {
				return nil, forbidden
			}
			// Strip any unrelated fields before applying the snapshot.
			m.Entry = dailyRecord{Kind: "browser", Browser: v.Browser, Title: "Browsing time", Source: "Chrome", Start: v.Start, End: v.End, Zone: v.Zone, Values: v.Values}
			v = m.Entry
		}
		if source == "phone" {
			entry := healthEntry{Name: "Steps", Type: "steps", Source: v.Source, Value: v.Value, Mode: "sensor", Zone: v.Zone, At: time.UnixMilli(v.Start), End: time.UnixMilli(v.End)}
			_, e = saveHealth(access["health"], healthInput{Confirm: true, Entry: entry}, true)
		} else {
			encoded, _ := json.Marshal(m)
			e = dailyApply(a, access, dailyChange{Token: "device/" + digest(string(encoded)), External: m.External, Entry: v})
		}
		if e != nil {
			return nil, e
		}
	}
	for _, g := range access {
		if e = g.check(); e != nil {
			return nil, e
		}
	}
	return done, tx.Commit()
}

// The telemetry credential alone can never read preferences or allowance.
// Bind a revocable second secret to this exact enrollment, not just a member.
func (a appRequest) issueLimitTicket(proof string, revoke bool) (string, error) {
	row, e := a.personal("limit-access", deviceID(a.Session))
	if e != nil {
		return "", e
	}
	ticket, credential := "", ""
	if !revoke {
		ticket = randomID()
		credential = digest("limit/" + proof + "/" + ticket)
	}
	_, e = a.save(row, credential)
	return ticket, e
}

func (s *server) limitEnrollment(a appRequest, r *http.Request) (any, error) {
	var in struct {
		Enable bool `json:"enable"`
	}
	if e := decode(r, &in); e != nil {
		return nil, e
	}
	if in.Enable {
		if _, e := s.deviceAccess(a); e != nil {
			return nil, e
		}
	}
	var proof string
	if in.Enable {
		var payload []byte
		if e := a.tx.QueryRowContext(a.ctx, "SELECT proof,selection FROM lifeos_daily_device WHERE session_key=$1 FOR SHARE", a.Session).Scan(&proof, &payload); e != nil {
			return nil, bad("Enable automatic app usage sync first")
		}
		raw, e := appSeal("daily", a.ID, "device/"+proof, payload, false)
		if e != nil {
			return nil, e
		}
		var grant dailyEnrollment
		if json.Unmarshal(raw, &grant) != nil || !slices.Contains(grant.Sources, "usage") {
			return nil, bad("Enable app usage sync first")
		}
	}
	token, e := a.issueLimitTicket(proof, !in.Enable)
	return fields{"limitsTicket": token}, e
}

type browserClockRequest struct {
	Ticket  string `json:"ticket"`
	Command string `json:"command"`
	Version int    `json:"version"`
}

func (s *server) browserClock(a appRequest, proof string, in browserClockRequest) (any, error) {
	if len(in.Ticket) != 43 || !slices.Contains([]string{"", "pause", "resume", "finish", "disconnect"}, in.Command) || in.Command != "" && in.Command != "disconnect" && in.Version < 1 {
		return nil, forbidden
	}
	row, err := a.personal("browser-clock", deviceID(a.Session))
	if err != nil {
		return nil, err
	}
	var credential string
	if row.Version == 0 || json.Unmarshal(row.Data, &credential) != nil || credential != digest("clock/"+proof+"/"+in.Ticket) {
		return nil, forbidden
	}
	if in.Command == "disconnect" {
		_, err = a.save(row, "")
		return done, err
	}
	mind, err := s.appPolicy(a.ctx, a.tx, appSession{member: a.member, Session: a.Session, App: "mind"})
	if err != nil {
		return nil, err
	}
	if mind.check() != nil || mind.Protected {
		return fields{"locked": true}, nil
	}
	raw, err := mindTimer(appRequest{a.ctx, a.tx, mind}, mindInput{Command: in.Command, Version: in.Version})
	if err != nil {
		return nil, err
	}
	data := raw.(fields)
	f := data["timer"].(focusState)
	out := fields{"now": data["now"], "version": data["version"], "stale": data["stale"]}
	if f.active() && !f.AwaitingJoin {
		out["phase"] = f.Phase
		out["mode"] = f.Mode
		out["start"] = f.Start
		out["end"] = f.End
		out["pausedAt"] = f.PausedAt
		// No title, history, project link or custom activity in the browser.
		if slices.Contains([]string{"Work", "Learning", "Sleep", "Eating", "Exercise", "Travel", "Leisure", "Break"}, f.Activity) {
			out["activity"] = f.Activity
		}
	}
	return out, nil
}
