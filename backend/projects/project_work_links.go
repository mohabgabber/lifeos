package projects

import (
	"encoding/json"
	"fmt"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	"lifeos/backend/internal/platform"
	projectsmodel "lifeos/backend/projects/model"
	"net/http"
	"slices"
)

func DailyWorkLinks(a platform.AppRequest, r *http.Request) (any, error) {
	return linkedTasks(a, r, nil)
}

func linkedTasks(a platform.AppRequest, r *http.Request, guard map[string]int) (any, error) {
	s, e := (&platform.Server{}).AppSession(a.Ctx, a.Tx, r, "projects")
	if e != nil || s.ID != a.ID || s.Check() != nil {
		return nil, platform.Bad("Open and unlock Projects first")
	}
	list := []platform.Fields{}
	err := dailymodel.PlanItems(platform.AppRequest{Ctx: a.Ctx, Tx: a.Tx, AppSession: s}, "project", func(x platform.AppItem) error {
		// planItems traverses projects by stable ID, so acquire the selected
		// project locks in that same order until accepted blocks are saved.
		p := ProjectRecord{X: x}
		if e := json.Unmarshal(x.Data, &p.ProjectData); e != nil {
			return e
		}
		if len(guard) > 0 {
			for _, t := range p.Tasks {
				if _, ok := guard[platform.Digest(x.ID+"."+t.ID)]; !ok {
					continue
				}
				latest, err := (platform.AppRequest{Ctx: a.Ctx, Tx: a.Tx, AppSession: s}).Get(x.ID, true)
				if err != nil || latest.Version != x.Version {
					return dailymodel.PlanConflict
				}
				break
			}
		}
		if !p.Edit(a.ID) || p.Status != "Active" {
			return nil
		}
		list = append(list, platform.Fields{"direct": true, "id": platform.Digest(x.ID + "."), "version": x.Version, "title": p.Title, "project": p.Title, "minutes": 0, "due": p.Due, "priority": p.Priority})
		for _, t := range p.Tasks {
			if !t.Work() || p.Blocked(t) || t.Stage == "Done" {
				continue
			}
			deadline := int64(0)
			if instant, ok := t.Deadline(); ok {
				deadline = instant.UnixMilli()
			}
			list = append(list, platform.Fields{"id": platform.Digest(x.ID + "." + t.ID), "version": x.Version, "starts": t.Start, "deadline": deadline, "dueTime": t.DueTime, "zone": t.DueZone, "assigned": t.Assignee == "" || t.Assignee == a.ID, "title": t.Title, "project": p.Title, "minutes": max(0, t.Minutes-t.Logged), "due": t.Due, "priority": t.Priority})
		}
		return nil
	})
	return platform.Fields{"links": list, "expires": s.Until, "protected": s.Protected}, err
}

// Keep only opaque per-segment receipts. Replaying a Daily snapshot must never
// increment a task twice. Preserve old credits when timer history rolls over.
func (p *ProjectRecord) applyTimeCredits(a platform.AppRequest, f dailymodel.FocusState) bool {
	targets := map[string]string{platform.Digest(p.X.ID + "."): ""}
	for _, t := range p.Tasks {
		targets[platform.Digest(p.X.ID+"."+t.ID)] = t.ID
	}
	dirty := false
	for _, s := range f.Segments {
		if s.ID == "" || s.End == 0 {
			continue
		}
		task, applies := targets[s.Link]
		key := platform.Digest(a.ID + "." + s.ID)
		next := map[string]int{}
		if applies && !s.Break && s.End > s.Start {
			next[task] = int((s.End - s.Start + 30000) / 60000)
		}
		old := p.TimeCredits[key]
		for id, n := range old {
			if next[id] != n {
				if t := p.Task(id); t != nil {
					t.Logged = max(0, t.Logged-n)
				}
				p.log(a.Name, id, fmt.Sprintf("Timer correction · −%d min", n), -n)
				dirty = true
			}
		}
		for id, n := range next {
			if old[id] == n || n == 0 {
				continue
			}
			if t := p.Task(id); t != nil {
				t.Logged += n
			}
			p.log(a.Name, id, fmt.Sprintf("Daily timer · %d min", n), n)
			dirty = true
		}
		if len(next) == 0 || next[task] == 0 {
			delete(p.TimeCredits, key)
		} else {
			if p.TimeCredits == nil {
				p.TimeCredits = make(map[string]map[string]int)
			}
			p.TimeCredits[key] = next
		}
	}
	return dirty
}

type DailyPlanCheck struct {
	Revision string         `json:"revision"`
	Token    string         `json:"token"`
	Projects map[string]int `json:"projects"`
	Study    map[string]int `json:"study"`
	Courses  map[string]int `json:"courses"`
	Training map[string]int `json:"training"`
}

// Verify the calendar under the Daily mutation lock. One receipt covers the
// accepted batch so a lost HTTP reply can be retried after the calendar moves.
func (g DailyPlanCheck) Validate(a platform.AppRequest, r *http.Request) (bool, error) {
	if !dailymodel.DailyKey.MatchString(g.Token) || len(g.Projects)+len(g.Training)+len(g.Study) > 250 || len(g.Study) != len(g.Courses) {
		return false, platform.Bad("Refresh the plan")
	}
	k, e := platform.AppProof("daily", a.ID, "plan-replay", g.Token)
	if e != nil {
		return false, e
	}
	result, e := a.Tx.ExecContext(a.Ctx, "INSERT INTO lifeos_daily_mutation(member,proof) VALUES($1,$2) ON CONFLICT DO NOTHING", a.ID, platform.Digest(k))
	if e != nil {
		return false, e
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return true, err
	}
	list := []platform.AppItem{}
	cursor := ""
	for {
		page, next, err := a.Items(projectsmodel.CalendarKinds, cursor)
		if err != nil {
			return false, err
		}
		for _, x := range page {
			if x.Owned || x.Kind == "event" && x.Audience == "household" {
				list = append(list, x)
			}
		}
		if next == "" {
			break
		}
		cursor = next
	}
	entries := []dailyrecords.DailyRecord{}
	if err := dailyrecords.AppendSubscriptions(a, platform.Fields{}, &list, &entries); err != nil {
		return false, err
	}
	if g.Revision != projectsmodel.CalendarRevision(list) {
		return false, platform.Problem{Code: 409, Text: "Your calendar changed. Review the draft before accepting it again."}
	}
	if len(g.Training) > 0 {
		denied := platform.Problem{Code: 409, Text: "Your training plan or Health permissions changed. Review the draft."}
		h, err := (&platform.Server{}).AppSession(a.Ctx, a.Tx, r, "health")
		if err != nil || h.ID != a.ID || h.Check() != nil {
			return false, denied
		}
		_, prefs, err := dailymodel.GetCoach(a)
		if err != nil {
			return false, err
		}
		if prefs["share"] != "yes" {
			return false, denied
		}
		ids := make([]string, 0, len(g.Training))
		for id := range g.Training {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			var version int
			err = a.Tx.QueryRowContext(a.Ctx, `SELECT revision FROM lifeos_item WHERE app=$1 AND owner=$2 AND kind='training' AND id=$3 FOR SHARE`, a.App, a.ID, id).Scan(&version)
			if err != nil || version != g.Training[id] {
				return false, denied
			}
		}
	}
	if len(g.Study) > 0 {
		denied := platform.Problem{Code: 409, Text: "Your study plan or Academy permissions changed. Review the draft."}
		session, err := (&platform.Server{}).AppSession(a.Ctx, a.Tx, r, "learning")
		if err != nil || session.ID != a.ID || session.Check() != nil || session.Protected {
			return false, denied
		}
		// Lock only selected private course revisions. Daily stores opaque
		// source IDs and never needs to load any Academy snapshot or card.
		rows, err := a.Tx.QueryContext(a.Ctx, `SELECT id FROM lifeos_item WHERE app=$1 AND owner=$2 AND kind='course' AND audience='private' ORDER BY id`, session.App, a.ID)
		if err != nil {
			return false, err
		}
		ids := []string{}
		for rows.Next() {
			var id string
			if err = rows.Scan(&id); err != nil {
				rows.Close()
				return false, err
			}
			if _, ok := g.Study[platform.Digest("study/"+id)]; ok {
				ids = append(ids, id)
			}
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return false, err
		}
		if len(ids) != len(g.Study) {
			return false, denied
		}
		academy := platform.AppRequest{Ctx: a.Ctx, Tx: a.Tx, AppSession: session}
		for _, id := range ids {
			key := platform.Digest("study/" + id)
			var version int
			err = a.Tx.QueryRowContext(a.Ctx, `SELECT revision FROM lifeos_item WHERE app=$1 AND owner=$2 AND kind='course' AND audience='private' AND id=$3 FOR SHARE`, session.App, a.ID, id).Scan(&version)
			if err != nil || version != g.Courses[key] {
				return false, denied
			}
			goal, err := academy.Personal("study-goal", id)
			if err != nil || goal.Version != g.Study[key] {
				return false, denied
			}
		}
	}
	if len(g.Projects) > 0 {
		v, err := linkedTasks(a, r, g.Projects)
		if err != nil {
			return false, err
		}
		for _, row := range v.(platform.Fields)["links"].([]platform.Fields) {
			id := row["id"].(string)
			if row["assigned"] == true && row["version"] == g.Projects[id] {
				delete(g.Projects, id)
			}
		}
		if len(g.Projects) > 0 {
			return false, platform.Problem{Code: 409, Text: "An assigned project changed. Refresh tasks and review your draft."}
		}
	}
	return false, nil
}
