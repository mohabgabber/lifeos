package daily

import (
	"encoding/json"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	dailysessions "lifeos/backend/daily/sessions"
	healthmodel "lifeos/backend/health/model"
	homeservice "lifeos/backend/home/service"
	"lifeos/backend/internal/platform"
	"lifeos/backend/projects"
	projectsmodel "lifeos/backend/projects/model"
	"lifeos/backend/storage"
	"net/http"
	"slices"
	"strings"
	"time"
)

type DailyInput struct {
	PlanCheck     *projects.DailyPlanCheck   `json:"planCheck,omitempty"`
	Separate      bool                       `json:"separate"`
	BrowserMember string                     `json:"browserMember,omitempty"`
	Command       string                     `json:"command"`
	PlanVersion   int                        `json:"planVersion"`
	Day           string                     `json:"day"`
	Zone          string                     `json:"zone"`
	Days          int                        `json:"days"`
	Changes       []dailyrecords.DailyChange `json:"changes"`
	Confirm       bool                       `json:"confirm"`
	ID            string                     `json:"id"`
	Version       int                        `json:"version"`
}

func DailyRoutes(s *platform.Server, register func(string, platform.Endpoint)) {
	storage.RegisterApp(s, register, "daily", strings.Fields("life-progress journey continuation recaps agenda coach board sync export purge routine purchases widget device browser-connect browser-action calendar limits limit-enroll work-links clock-summary media-summary wellbeing"), platform.BindApp(s, dailyAPI))
	register("POST /api/v1/daily/widget-refresh", platform.BindEndpoint(s, dailyrecords.WidgetRefresh))
	register("POST /api/v1/daily/route-import", platform.BindEndpoint(s, dailyrecords.RouteImport))
	register("POST /api/v1/daily/device-import", platform.BindEndpoint(s, deviceImport))
}

func dailyAPI(s *platform.Server, a platform.AppRequest, op string, r *http.Request) (any, error) {
	if op == "limit-enroll" {
		return dailymodel.LimitEnrollment(s, a, r)
	}
	if op == "limits" {
		var in dailymodel.LimitRequest
		if e := platform.Decode(r, &in); e != nil {
			return nil, e
		}
		return handleLimits(s, a, in, "")
	}
	if op == "work-links" {
		return projects.DailyWorkLinks(a, r)
	}
	if op == "clock-summary" {
		return dailysessions.DailyClockSummary(s, a, r)
	}
	if op == "media-summary" {
		return dailyrecords.DailyMediaSummary(s, a, r)
	}
	if op == "wellbeing" {
		return dailysessions.DailyNudge(s, a, r)
	}
	if op == "life-progress" {
		return LifeProgress(s, a, r)
	}
	if op == "continuation" {
		return dailyrecords.WellbeingContinuation(s, a, r)
	}
	if op == "recaps" {
		return dailyrecords.WellbeingRecap(s, a, r)
	}
	if op == "agenda" {
		return dailysessions.WellbeingAgenda(s, a, r)
	}
	if op == "journey" {
		return dailyrecords.DailyJourney(a, r)
	}
	if op == "coach" {
		return CoachAPI(s, a, r)
	}
	if op == "calendar" {
		return dailyrecords.DailyCalendarAPI(a, r)
	}
	if op == "browser-action" {
		return homeservice.BrowserAction(s, a, r)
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
		if err := platform.Decode(r, &req); err != nil {
			return nil, err
		}
		if !dailymodel.BrowserDeviceID.MatchString(req.Device) || (req.Member != "" && req.Member != a.ID) {
			return nil, platform.Forbidden
		}
		out, err := dailymodel.EnrollDevice(s, a, dailymodel.DailyEnrollment{Dashboard: req.Dashboard, Limits: req.Limits, Reminders: req.Reminders, Clock: req.Clock, DeviceSelection: dailymodel.DeviceSelection{Sources: []string{"browser"}}, BrowserDevice: req.Device, BrowserMember: a.ID})
		if err != nil {
			return nil, err
		}
		out.(platform.Fields)["member"] = a.ID
		return out, nil
	}
	if op == "device" {
		return dailymodel.DeviceSettings(s, a, r)
	}
	if op == "widget" {
		return dailymodel.WidgetSettings(s, a, r)
	}
	if op == "purchases" {
		return dailymodel.RecipePurchases(s, a, r)
	}
	var in DailyInput
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	loc, e := time.LoadLocation(in.Zone)
	if e != nil || in.Zone == "" || in.Zone == "Local" {
		return nil, platform.Bad("Choose a valid local zone")
	}
	date, e := time.ParseInLocation(time.DateOnly, in.Day, loc)
	if e != nil || in.Days < 1 || in.Days > 366 {
		return nil, platform.Bad("Choose up to one year")
	}
	access := dailymodel.DailyAccess{"daily": a}
	grants := platform.Fields{}
	for _, name := range []string{"health", "mind"} {
		g, err := s.AppSession(a.Ctx, a.Tx, r, name)
		if err != nil {
			return nil, err
		}
		grants[name] = platform.Fields{"allowed": g.Allowed, "locked": g.Locked, "expires": g.Until, "pinEnabled": g.Protected, "widgetAllowed": !a.Protected && !g.Protected && g.Check() == nil}
		if g.Check() == nil {
			access[name] = platform.AppRequest{Ctx: a.Ctx, Tx: a.Tx, AppSession: g}
		}
	}
	if op == "sync" || op == "purge" || op == "routine" {
		if _, e = a.Tx.ExecContext(a.Ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,943))", a.ID); e != nil {
			return nil, e
		}
		if op == "routine" {
			if err := routineCommand(a, in, time.Now()); err != nil {
				return nil, err
			}
			return platform.Done, nil
		}
		if op == "purge" {
			if !in.Confirm || len(access) != 3 {
				return nil, platform.Bad("Unlock Body and Mind and confirm removal of Daily records")
			}
			if e = dailymodel.ClearRoutes(a); e != nil {
				return nil, e
			}
			if _, e = a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_daily_device WHERE session_key IN (SELECT digest FROM sessions WHERE member=$1)", a.ID); e != nil {
				return nil, e
			}
			if _, e = a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_daily_widget WHERE session_key IN (SELECT digest FROM sessions WHERE member=$1)", a.ID); e != nil {
				return nil, e
			}
			_, e = a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_item WHERE app='daily' AND owner=$1", a.ID)
			if e != nil {
				return nil, e
			}
			_, e = a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_notice WHERE member=$1 AND app='daily'", a.ID)
			return platform.Done, e
		}
		if len(in.Changes) == 0 || len(in.Changes) > 250 {
			return nil, platform.Bad("Send between 1 and 250 changes")
		}
		if in.PlanCheck != nil {
			replay, err := in.PlanCheck.Validate(a, r)
			if err != nil {
				return nil, err
			}
			if replay {
				return platform.Done, nil
			}
		}
		for _, change := range in.Changes {
			// A session cookie may have changed in another tab since the extension
			// checked its pairing. Never write this profile into a different account.
			if change.Entry.Kind == "browser" && !change.Remove && in.BrowserMember != a.ID {
				return nil, platform.Forbidden
			}
			if e = dailysessions.DailyApply(a, access, change); e != nil {
				return nil, e
			}
		}
		return platform.Done, nil
	}
	key, e := platform.AppProof("daily", a.ID, "offline", "v1")
	if e != nil {
		return nil, e
	}
	out := platform.Fields{"grants": grants, "key": key, "day": in.Day, "zone": loc.String()}
	all := []platform.AppItem{}
	records := []dailyrecords.DailyRecord{}
	sharing := true
	if in.Separate && op == "board" {
		_, p, e := dailymodel.GetCoach(a)
		if e != nil {
			return nil, e
		}
		sharing = p["share"] == "yes"
	}
	allowed := []string{}
	for _, k := range dailymodel.DailyKinds {
		if !sharing && (dailymodel.DailyScope(k) == "health" || slices.Contains([]string{"reflection", "meditation", "thought"}, k)) {
			continue
		}
		if _, ok := access[dailymodel.DailyScope(k)]; ok {
			allowed = append(allowed, k)
		}
	}
	cursor := ""
	for {
		items, next, err := a.Items(allowed, cursor)
		if err != nil {
			return nil, err
		}
		for _, x := range items {
			if !x.Owned && (op == "export" || x.Kind != "event" || x.Audience != "household") {
				continue
			}
			var v dailyrecords.DailyRecord
			if err = json.Unmarshal(x.Data, &v); err != nil {
				return nil, err
			}
			if op != "export" && dailyrecords.DailyTransient(v) && v.End > 0 && v.End < date.AddDate(0, 0, -in.Days-1).UnixMilli() {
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
	if e = dailyrecords.AppendSubscriptions(a, out, &all, &records); e != nil {
		return nil, e
	}
	out["items"] = all
	if op == "board" {
		out["calendarRevision"] = projectsmodel.CalendarRevision(all)
	}
	var entries []healthmodel.HealthRow
	var targets map[string]float64
	if h, ok := access["health"]; ok && sharing {
		v, err := healthmodel.HealthSnapshot(h, healthmodel.HealthInput{Day: in.Day, Zone: in.Zone, Days: in.Days})
		if err != nil {
			return nil, err
		}
		body := v.(platform.Fields)
		delete(body, "key")
		entries = body["entries"].([]healthmodel.HealthRow)
		targets = body["targets"].(map[string]float64)
		out["body"] = body
	}
	var state dailymodel.FocusState
	var mind []dailymodel.MindRecord
	if m, ok := access["mind"]; ok {
		response, err := dailysessions.MindTimer(m, dailymodel.MindInput{})
		if err != nil {
			return nil, err
		}
		out["focus"] = response
		state = response.(platform.Fields)["timer"].(dailymodel.FocusState)
		history := []platform.AppItem{}
		cursor = ""
		for {
			if !sharing {
				break
			}
			group, next, err := m.Items(dailymodel.MindKinds("mind"), cursor)
			if err != nil {
				return nil, err
			}
			for _, x := range group {
				if !x.Owned {
					continue
				}
				var item dailymodel.MindRecord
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
		report := dailyrecords.DailyReport(date, in.Days, records, entries, targets, state, mind, all)
		if date.Format(time.DateOnly) == time.Now().In(loc).Format(time.DateOnly) {
			report["patterns"] = dailyrecords.DailyPatterns(date, in.Days, all, records, state)
		}
		out["report"] = report
	}
	for _, gate := range access {
		if e = gate.Check(); e != nil {
			return nil, e
		}
	}
	return out, nil
}
