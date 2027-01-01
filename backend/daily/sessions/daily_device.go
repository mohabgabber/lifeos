package sessions

import (
	"encoding/json"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	"slices"
)

func BrowserClock(s *platform.Server, a platform.AppRequest, proof string, in dailymodel.BrowserClockRequest) (any, error) {
	if len(in.Ticket) != 43 || !slices.Contains([]string{"", "pause", "resume", "finish", "disconnect"}, in.Command) || in.Command != "" && in.Command != "disconnect" && in.Version < 1 {
		return nil, platform.Forbidden
	}
	row, err := a.Personal("browser-clock", platform.DeviceID(a.Session))
	if err != nil {
		return nil, err
	}
	var credential string
	if row.Version == 0 || json.Unmarshal(row.Data, &credential) != nil || credential != platform.Digest("clock/"+proof+"/"+in.Ticket) {
		return nil, platform.Forbidden
	}
	if in.Command == "disconnect" {
		_, err = a.Save(row, "")
		return platform.Done, err
	}
	mind, err := s.AppPolicy(a.Ctx, a.Tx, platform.AppSession{Member: a.Member, Session: a.Session, App: "mind"})
	if err != nil {
		return nil, err
	}
	if mind.Check() != nil || mind.Protected {
		return platform.Fields{"locked": true}, nil
	}
	raw, err := MindTimer(platform.AppRequest{Ctx: a.Ctx, Tx: a.Tx, AppSession: mind}, dailymodel.MindInput{Command: in.Command, Version: in.Version})
	if err != nil {
		return nil, err
	}
	data := raw.(platform.Fields)
	f := data["timer"].(dailymodel.FocusState)
	out := platform.Fields{"now": data["now"], "version": data["version"], "stale": data["stale"]}
	if f.Active() && !f.AwaitingJoin {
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
