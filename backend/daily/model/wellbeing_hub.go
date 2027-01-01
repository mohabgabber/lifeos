package model

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	"net/http"
	"strings"
	"time"
)

func WellbeingClient(r *http.Request) string {
	switch r.Header.Get("X-Client") {
	case "android":
		return "Android"
	case "windows":
		return "Windows"
	}
	return "Web"
}

func WellbeingZone(s *platform.Server, name string) (*time.Location, error) {
	if name == "" {
		if s.Zone == nil {
			return time.UTC, nil
		}
		return s.Zone, nil
	}
	z, e := time.LoadLocation(name)
	if e != nil || name == "Local" {
		return nil, platform.Bad("Check your time zone")
	}
	return z, nil
}

func WellbeingSource(s *platform.Server, a platform.AppRequest, name string, widget bool) (platform.AppRequest, bool, error) {
	g, e := s.AppPolicy(a.Ctx, a.Tx, platform.AppSession{Member: a.Member, Session: a.Session, App: name})
	return platform.AppRequest{Ctx: a.Ctx, Tx: a.Tx, AppSession: g}, e == nil && g.Check() == nil && (!widget || !g.Protected), e
}

func WellbeingFocus(a platform.AppRequest) (FocusState, error) {
	// Home and Health may visit the timer and health goals in opposite
	// orders. This snapshot advances only an in-memory copy of the timer.
	item, e := a.PersonalSnapshot("timer", "focus")
	if e != nil {
		return FocusState{}, e
	}
	t := DefaultFocus()
	if item.Version > 0 {
		if e = json.Unmarshal(item.Data, &t); e != nil {
			return t, e
		}
	}
	t.Advance(time.Now().UnixMilli(), false)
	return t, nil
}

var ScheduleKinds = strings.Fields("task event appointment shift block plan routine")

type DayProposal struct {
	Title    string `json:"title"`
	Start    int64  `json:"start"`
	End      int64  `json:"end"`
	Why      string `json:"why"`
	Category string `json:"category"`
	Key      string `json:"key"`
}

type SlotObstruction struct {
	Start, End int64 `json:"-"`
}

type DayChoice struct {
	Day     string   `json:"day"`
	Zone    string   `json:"zone"`
	From    int      `json:"from"`
	To      int      `json:"to"`
	Buffer  int      `json:"buffer"`
	Workout int      `json:"workout"`
	Minutes int      `json:"minutes"`
	Apply   []string `json:"apply"`
}
