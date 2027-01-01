package model

import (
	"database/sql"
	"encoding/json"
	"errors"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	"net/http"
	"regexp"
	"time"
)

func ProjectDaily(a platform.AppRequest, r *http.Request, name string) (platform.AppRequest, error) {
	s, e := (&platform.Server{}).AppSession(a.Ctx, a.Tx, r, name)
	if e != nil || s.Check() != nil || s.ID != a.ID {
		return platform.AppRequest{}, platform.Bad("Open and unlock Daily first")
	}
	return platform.AppRequest{Ctx: a.Ctx, Tx: a.Tx, AppSession: s}, nil
}

func GetFocusForProjects(m platform.AppRequest) (dailymodel.FocusState, error) {
	// Read only. Advance a copy to identify completed sessions without changing
	// Daily's timer, notification ownership or alert history.
	s := dailymodel.DefaultFocus()
	key, e := platform.AppProof(m.App, m.ID, "personal/timer", "focus")
	if e != nil {
		return s, e
	}
	x, e := m.Get(platform.Digest(key), false)
	if errors.Is(e, sql.ErrNoRows) {
		return s, nil
	}
	if e == nil && x.Version > 0 {
		e = json.Unmarshal(x.Data, &s)
	}
	if e == nil {
		s.Advance(time.Now().UnixMilli(), false)
	}
	return s, e
}

var ProjectRepoPath = regexp.MustCompile(`^/[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+$`)

// Repository activity is an explicit owner refresh. The endpoint is built from
// the validated public origin. Never follow URLs supplied inside JSON.
var projectCommit = regexp.MustCompile("^[a-fA-F0-9]{6,64}$")

type ProjectDelivery struct{ Kind, Title, State, Date, URL string }

type DeliveryItem struct {
	Name, Title, State, Status, Conclusion, Environment, Ref string
	Date                                                     string `json:"created_at"`
	Version                                                  string `json:"tag_name"`
	URL                                                      string `json:"html_url"`
}

func DeliveryCard(kind string, v DeliveryItem) ProjectDelivery {
	title := v.Title
	if title == "" {
		title = v.Name
	}
	if title == "" {
		title = v.Version
	}
	if v.Environment != "" {
		title = v.Environment + " · " + v.Ref
	}
	if title == "" {
		title = kind
	}
	state := v.State
	if state == "" {
		state = v.Status
	}
	if v.Conclusion != "" {
		state = v.Conclusion
	}
	link := v.URL
	if !dailymodel.PlanLink(link) {
		link = ""
	}
	return ProjectDelivery{kind, dailymodel.PlanBrief(title, 140), dailymodel.PlanBrief(state, 60), dailymodel.PlanBrief(v.Date, 36), link}
}
