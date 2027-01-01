package daily

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	dailysessions "lifeos/backend/daily/sessions"
	healthmodel "lifeos/backend/health/model"
	healthservice "lifeos/backend/health/service"
	homemodel "lifeos/backend/home/model"
	homeservice "lifeos/backend/home/service"
	"lifeos/backend/internal/platform"
	profilemodel "lifeos/backend/profile/model"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

func deviceImport(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Device ")
	if !ok || len(token) != 43 {
		return nil, platform.Unauthenticated
	}
	var in struct {
		Profile        *profilemodel.BrowserProfileRequest `json:"profile,omitempty"`
		ReminderTicket string                              `json:"reminderTicket,omitempty"`
		Dashboard      *homemodel.BrowserDashboard         `json:"dashboard,omitempty"`
		Clock          *dailymodel.BrowserClockRequest     `json:"clock,omitempty"`
		Reminder       *dailymodel.ReminderInput           `json:"reminder,omitempty"`
		Limits         *dailymodel.LimitRequest            `json:"limits,omitempty"`
		LimitsTicket   string                              `json:"limitsTicket,omitempty"`
		RevokeLimits   bool                                `json:"revokeLimits,omitempty"`
		Revoke         bool                                `json:"revoke"`
		Samples        []dailyrecords.DeviceSample         `json:"samples"`
	}
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	if len(in.Samples) > 50 {
		return nil, platform.Bad("Send up to 50 readings")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
	defer cancel()
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	proof := platform.Digest("device-import/" + token)
	base := platform.AppSession{App: "daily"}
	var payload []byte
	e = tx.QueryRowContext(ctx, `SELECT d.session_key,s.member,m.role,d.selection,m.name FROM lifeos_daily_device d
 JOIN sessions s ON s.digest=d.session_key JOIN members m ON m.id=s.member
 WHERE d.proof=$1 AND s.expires>now() AND m.active FOR SHARE OF s,m`, proof).Scan(&base.Session, &base.ID, &base.Role, &payload, &base.Name)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, platform.Unauthenticated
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
		return nil, platform.Unauthenticated
	}
	if e != nil {
		return nil, e
	}
	if in.Revoke {
		if len(in.Samples) != 0 || in.Profile != nil {
			return nil, platform.Forbidden
		}
		if _, e = tx.ExecContext(ctx, "DELETE FROM lifeos_daily_device WHERE proof=$1", proof); e != nil {
			return nil, e
		}
		return platform.Done, tx.Commit()
	}
	gate, e := s.AppPolicy(ctx, tx, base)
	if e != nil {
		return nil, e
	}
	a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: gate}
	access, e := dailymodel.DeviceAccess(s, a)
	if e != nil {
		return nil, e
	}
	raw, e := platform.AppSeal("daily", a.ID, "device/"+proof, payload, false)
	if e != nil {
		return nil, e
	}
	var selection dailymodel.DailyEnrollment
	if e = json.Unmarshal(raw, &selection); e != nil {
		return nil, e
	}
	if dailymodel.DailyExtensionRequest(r) && selection.BrowserDevice == "" {
		return nil, platform.Forbidden
	}
	if in.Profile != nil {
		if selection.BrowserDevice == "" || selection.BrowserMember != a.ID || !dailymodel.DailyExtensionRequest(r) ||
			len(in.Samples) > 0 || in.Dashboard != nil || in.Clock != nil || in.Limits != nil || in.RevokeLimits || in.Reminder != nil {
			return nil, platform.Forbidden
		}
		res, err := profilemodel.BrowserProfile(a, proof, *in.Profile)
		if err != nil {
			return nil, err
		}
		return res, tx.Commit()
	}
	if in.Dashboard != nil {
		if !selection.Dashboard || selection.BrowserDevice == "" || selection.BrowserMember != a.ID || !dailymodel.DailyExtensionRequest(r) || len(in.Samples) > 0 || in.Clock != nil || in.Limits != nil || in.RevokeLimits || in.Reminder != nil {
			return nil, platform.Forbidden
		}
		data, err := homeservice.BrowserSummary(s, a, proof, selection.BrowserDevice, *in.Dashboard)
		if err != nil {
			return nil, err
		}
		return data, tx.Commit()
	}
	if in.Clock != nil {
		if !selection.Clock || selection.BrowserDevice == "" || selection.BrowserMember != a.ID || !dailymodel.DailyExtensionRequest(r) || len(in.Samples) > 0 || in.Limits != nil || in.RevokeLimits || in.Reminder != nil {
			return nil, platform.Forbidden
		}
		data, err := dailysessions.BrowserClock(s, a, proof, *in.Clock)
		if err != nil {
			return nil, err
		}
		return data, tx.Commit()
	}
	if in.Reminder != nil {
		if !selection.Reminders || selection.BrowserDevice == "" || selection.BrowserMember != a.ID || !dailymodel.DailyExtensionRequest(r) || len(in.Samples) > 0 || in.Limits != nil || in.RevokeLimits {
			return nil, platform.Forbidden
		}
		row, err := a.PersonalSnapshot("browser-reminders", platform.DeviceID(a.Session))
		if err != nil {
			return nil, err
		}
		var secret string
		if len(in.ReminderTicket) != 43 || row.Version == 0 || json.Unmarshal(row.Data, &secret) != nil || secret != platform.Digest("reminder/"+proof+"/"+in.ReminderTicket) {
			return nil, platform.Forbidden
		}
		in.Reminder.Kind = "browser"
		data, err := dailysessions.NudgeCommand(s, a, *in.Reminder)
		if err != nil {
			return nil, err
		}
		return data, tx.Commit()
	}
	if in.Limits != nil || in.RevokeLimits {
		if len(in.LimitsTicket) != 43 {
			return nil, platform.Forbidden
		}
		grant, err := a.Personal("limit-access", platform.DeviceID(a.Session))
		if err != nil {
			return nil, err
		}
		var credential string
		if grant.Version == 0 || json.Unmarshal(grant.Data, &credential) != nil || credential != platform.Digest("limit/"+proof+"/"+in.LimitsTicket) {
			return nil, platform.Forbidden
		}
		if in.RevokeLimits {
			if _, err = a.Save(grant, ""); err != nil {
				return nil, err
			}
			return platform.Done, tx.Commit()
		}
		if len(in.Samples) > 0 || in.Limits.Rules != nil {
			return nil, platform.Forbidden
		}
		source := "android"
		if selection.BrowserDevice != "" && selection.BrowserMember == a.ID && slices.Contains(selection.Sources, "browser") {
			if in.Limits.Review != nil && !dailymodel.DailyExtensionRequest(r) {
				return nil, platform.Forbidden
			}
			source = "browser"
		} else if !slices.Contains(selection.Sources, "usage") {
			return nil, platform.Forbidden
		}
		result, err := handleLimits(s, a, *in.Limits, source)
		if err != nil {
			return nil, err
		}
		return result, tx.Commit()
	}
	now := time.Now()
	for _, m := range in.Samples {
		source := m.Source(now)
		if source == "" || m.Entry.Browser != nil && source != "browser" || !slices.Contains(selection.Sources, source) {
			return nil, platform.Forbidden
		}
		v := m.Entry
		if source == "browser" {
			if selection.BrowserMember != a.ID || !dailymodel.BrowserDeviceID.MatchString(selection.BrowserDevice) || m.External != "chrome/"+selection.BrowserDevice+"/"+strconv.FormatInt(v.Start, 10) {
				return nil, platform.Forbidden
			}
			// Strip any unrelated fields before applying the snapshot.
			m.Entry = dailyrecords.DailyRecord{Kind: "browser", Browser: v.Browser, Title: "Browsing time", Source: "Chrome", Start: v.Start, End: v.End, Zone: v.Zone, Values: v.Values}
			v = m.Entry
		}
		if source == "phone" {
			entry := healthmodel.HealthEntry{Name: "Steps", Type: "steps", Source: v.Source, Value: v.Value, Mode: "sensor", Zone: v.Zone, At: time.UnixMilli(v.Start), End: time.UnixMilli(v.End)}
			_, e = healthservice.SaveHealth(access["health"], healthmodel.HealthInput{Confirm: true, Entry: entry}, true)
		} else {
			encoded, _ := json.Marshal(m)
			e = dailysessions.DailyApply(a, access, dailyrecords.DailyChange{Token: "device/" + platform.Digest(string(encoded)), External: m.External, Entry: v})
		}
		if e != nil {
			return nil, e
		}
	}
	for _, g := range access {
		if e = g.Check(); e != nil {
			return nil, e
		}
	}
	return platform.Done, tx.Commit()
}
