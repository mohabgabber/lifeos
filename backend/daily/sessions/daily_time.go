package sessions

import (
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	"net/http"
)

func DailyClockSummary(s *platform.Server, a platform.AppRequest, r *http.Request) (any, error) {
	g, e := s.AppSession(a.Ctx, a.Tx, r, "mind")
	if e != nil {
		return nil, e
	}
	if g.Check() != nil || g.ID != a.ID {
		return nil, platform.Forbidden
	}
	m := platform.AppRequest{Ctx: a.Ctx, Tx: a.Tx, AppSession: g}
	v, e := MindTimer(m, dailymodel.MindInput{})
	if e != nil {
		return nil, e
	}
	data := v.(platform.Fields)
	t := data["timer"].(dailymodel.FocusState)
	elapsed := t.Elapsed
	for _, segment := range t.Segments {
		if segment.Session == t.Session && segment.End == 0 && !segment.Break {
			elapsed += max(int64(0), data["now"].(int64)-segment.Start)
		}
	}
	return platform.Fields{"mode": t.Mode, "activity": t.Activity, "phase": t.Phase, "start": t.Start, "end": t.End, "pausedAt": t.PausedAt, "version": data["version"], "activeMinutes": elapsed / 60000}, nil
}
