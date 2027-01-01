package model

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

type DeviceSelection struct {
	Sources []string `json:"sources"`
}

// The extension may submit only its own cumulative Chrome domain totals.
const DailyExtensionOrigin = "chrome-extension://dpkdaodfpjhoglekhbcfbbfdoeiakiog"

func DailyExtensionRequest(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == "/api/v1/daily/device-import" &&
		r.Header.Get("Origin") == DailyExtensionOrigin && r.Header.Get("Cookie") == "" &&
		strings.HasPrefix(r.Header.Get("Authorization"), "Device ")
}

var BrowserDeviceID = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")

type DailyEnrollment struct {
	Dashboard bool `json:"dashboard,omitempty"`
	Clock     bool `json:"clock,omitempty"`
	Reminders bool `json:"reminders,omitempty"`
	Limits    bool `json:"limits,omitempty"`
	DeviceSelection
	BrowserDevice string `json:"browserDevice,omitempty"`
	BrowserMember string `json:"browserMember,omitempty"`
}

func DeviceAccess(s *platform.Server, a platform.AppRequest) (DailyAccess, error) {
	if a.Protected || a.Check() != nil {
		return nil, platform.Forbidden
	}
	g, e := s.AppPolicy(a.Ctx, a.Tx, platform.AppSession{Member: a.Member, Session: a.Session, App: "health"})
	if e != nil {
		return nil, e
	}
	if g.Protected || g.Check() != nil {
		return nil, platform.Forbidden
	}
	return DailyAccess{"daily": a, "health": {Ctx: a.Ctx, Tx: a.Tx, AppSession: g}}, nil
}

func DeviceSettings(s *platform.Server, a platform.AppRequest, r *http.Request) (any, error) {
	var in DailyEnrollment
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	return EnrollDevice(s, a, in)
}

func EnrollDevice(s *platform.Server, a platform.AppRequest, in DailyEnrollment) (any, error) {
	if len(in.Sources) == 0 {
		_, e := a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_daily_device WHERE session_key=$1", a.Session)
		return platform.Done, e
	}
	if _, e := DeviceAccess(s, a); e != nil {
		return nil, e
	}
	valid := strings.Fields("training rest vitals recovery movement usage calendar sleep fallback phone")
	if in.BrowserDevice != "" || in.BrowserMember != "" {
		if !BrowserDeviceID.MatchString(in.BrowserDevice) || in.BrowserMember != a.ID || !slices.Equal(in.Sources, []string{"browser"}) {
			return nil, platform.Forbidden
		}
		valid = []string{"browser"}
	}
	for i, k := range in.Sources {
		if !slices.Contains(valid, k) || slices.Contains(in.Sources[:i], k) {
			return nil, platform.Bad("Choose valid device sources")
		}
	}
	token := platform.RandomID()
	proof := platform.Digest("device-import/" + token)
	raw, _ := json.Marshal(in)
	sealed, e := platform.AppSeal("daily", a.ID, "device/"+proof, raw, true)
	if e != nil {
		return nil, e
	}
	_, e = a.Tx.ExecContext(a.Ctx, `INSERT INTO lifeos_daily_device(session_key,proof,selection) VALUES($1,$2,$3)
 ON CONFLICT(session_key) DO UPDATE SET proof=excluded.proof,selection=excluded.selection`, a.Session, proof, sealed)
	if e != nil {
		return nil, e
	}
	out := platform.Fields{"ticket": token}
	if in.BrowserDevice != "" {
		// A separate paired capability keeps the activity ticket write-only.
		key := platform.RandomID()
		row, err := a.Personal("browser-profile-key", platform.DeviceID(a.Session))
		if err != nil {
			return nil, err
		}
		if _, err = a.Save(row, platform.Digest("browser-profile/"+proof+"/"+key)); err != nil {
			return nil, err
		}
		out["profileTicket"] = key
		out["accountName"] = a.Name
	}
	if in.Reminders && in.BrowserDevice != "" {
		ticket := platform.RandomID()
		row, err := a.Personal("browser-reminders", platform.DeviceID(a.Session))
		if err != nil {
			return nil, err
		}
		if _, err = a.Save(row, platform.Digest("reminder/"+proof+"/"+ticket)); err != nil {
			return nil, err
		}
		out["reminderTicket"] = ticket
	}
	if in.Dashboard {
		if in.BrowserDevice == "" {
			return nil, platform.Forbidden
		}
		ticket := platform.RandomID()
		row, err := a.Personal("browser-dashboard", platform.DeviceID(a.Session))
		if err != nil {
			return nil, err
		}
		if _, err = a.Save(row, platform.Digest("dashboard/"+proof+"/"+ticket)); err != nil {
			return nil, err
		}
		out["dashboardTicket"] = ticket
	}
	if in.Clock {
		if in.BrowserDevice == "" {
			return nil, platform.Forbidden
		}
		ticket := platform.RandomID()
		row, err := a.Personal("browser-clock", platform.DeviceID(a.Session))
		if err != nil {
			return nil, err
		}
		if _, err = a.Save(row, platform.Digest("clock/"+proof+"/"+ticket)); err != nil {
			return nil, err
		}
		out["clockTicket"] = ticket
	}
	if in.Limits {
		if in.BrowserDevice == "" && !slices.Contains(in.Sources, "usage") {
			return nil, platform.Forbidden
		}
		ticket, err := issueLimitTicket(a, proof, false)
		if err != nil {
			return nil, err
		}
		out["limitsTicket"] = ticket
	}
	return out, nil
}

// The telemetry credential alone can never read preferences or allowance.
// Bind a revocable second secret to this exact enrollment, not just a member.
func issueLimitTicket(a platform.AppRequest, proof string, revoke bool) (string, error) {
	row, e := a.Personal("limit-access", platform.DeviceID(a.Session))
	if e != nil {
		return "", e
	}
	ticket, credential := "", ""
	if !revoke {
		ticket = platform.RandomID()
		credential = platform.Digest("limit/" + proof + "/" + ticket)
	}
	_, e = a.Save(row, credential)
	return ticket, e
}

func LimitEnrollment(s *platform.Server, a platform.AppRequest, r *http.Request) (any, error) {
	var in struct {
		Enable bool `json:"enable"`
	}
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	if in.Enable {
		if _, e := DeviceAccess(s, a); e != nil {
			return nil, e
		}
	}
	var proof string
	if in.Enable {
		var payload []byte
		if e := a.Tx.QueryRowContext(a.Ctx, "SELECT proof,selection FROM lifeos_daily_device WHERE session_key=$1 FOR SHARE", a.Session).Scan(&proof, &payload); e != nil {
			return nil, platform.Bad("Enable automatic app usage sync first")
		}
		raw, e := platform.AppSeal("daily", a.ID, "device/"+proof, payload, false)
		if e != nil {
			return nil, e
		}
		var grant DailyEnrollment
		if json.Unmarshal(raw, &grant) != nil || !slices.Contains(grant.Sources, "usage") {
			return nil, platform.Bad("Enable app usage sync first")
		}
	}
	token, e := issueLimitTicket(a, proof, !in.Enable)
	return platform.Fields{"limitsTicket": token}, e
}

type BrowserClockRequest struct {
	Ticket  string `json:"ticket"`
	Command string `json:"command"`
	Version int    `json:"version"`
}
