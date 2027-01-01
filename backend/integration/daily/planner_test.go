package daily

import (
	"bytes"
	"encoding/json"
	"lifeos/backend"
	dailymodel "lifeos/backend/daily/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPlanningWorkspacePrivacy(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC}
	api := backend.Handler(&s)
	request := func(member, app string, c dailymodel.PlanCommand, status int) dailymodel.PlanPage {
		t.Helper()
		data, _ := json.Marshal(c)
		req := httptest.NewRequest("POST", "/api/v1/"+app+"/workspace", bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+member)
		req.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s status %d: %s", app, c.Op, w.Code, w.Body.String())
		}
		var page dailymodel.PlanPage
		if status == 200 {
			if e := json.Unmarshal(w.Body.Bytes(), &page); e != nil {
				t.Fatal(e)
			}
			if member == "two" && strings.Contains(w.Body.String(), "private reasoning") {
				t.Fatal("unresolved predictions disclosed")
			}
		}
		return page
	}
	quick := dailymodel.PlanCommand{Op: "quickTask", Tab: "My tasks", Key: "dashboard", Values: dailymodel.PlanValues{"title": "First task"}}
	dash := request("one", "projects", quick, 200)
	if dash.ID != "" || len(dash.Targets) != 1 || len(dash.Groups) != 1 || len(dash.Groups[0].Rows) != 1 {
		t.Fatal("quick capture did not return My tasks")
	}
	first := dash.Groups[0].Rows[0]
	if first.NextStage != "Done" || first.Rename == nil || first.Rename.Label != "First task" {
		t.Fatal("missing inline controls")
	}
	rec := first.Rename
	rename := dailymodel.PlanCommand{Op: "rename", ID: rec.ID, Version: rec.Version, Item: rec.Item, Tab: "My tasks", Key: "dashboard", Values: dailymodel.PlanValues{"title": "New title"}}
	request("two", "projects", rename, 404)
	edited := request("one", "projects", rename, 200)
	request("one", "projects", rename, 409)
	row := edited.Groups[0].Rows[0]
	if row.Title != "New title" || row.Stage != "Ready" || row.Rename.Item != rec.Item {
		t.Fatal("rename changed a task")
	}
	closed := request("one", "projects", dailymodel.PlanCommand{Op: "stage", Tab: "My tasks", Key: "dashboard", ID: rec.ID, Version: row.Rename.Version, Item: rec.Item, Values: dailymodel.PlanValues{"stage": "Done"}}, 200)
	if closed.ID != "" || len(closed.Groups) != 0 {
		t.Fatal("completion lost dashboard context")
	}
	fast := request("one", "projects", dailymodel.PlanCommand{Op: "quickProject", Values: dailymodel.PlanValues{"title": "Fast"}}, 200)
	if !fast.Cacheable || fast.ID == "" || len(fast.Targets) != 1 {
		t.Fatal("missing new private project")
	}
	p := request("one", "projects", dailymodel.PlanCommand{Op: "new", Values: dailymodel.PlanValues{"title": "Private study", "template": "Learning", "status": "Active", "priority": "Normal", "color": "Teal"}}, 200)
	if !p.Cacheable || p.ID == "" || len(p.Groups) != 5 || len(p.Actions) == 0 {
		t.Fatal("missing project board")
	}
	request("two", "projects", dailymodel.PlanCommand{ID: p.ID}, 404)
	action := dailymodel.PlanCommand{ID: p.ID, Op: "share", Version: p.Actions[0].Version, Values: dailymodel.PlanValues{"member": "two", "role": "Viewer"}}
	request("one", "projects", action, 200)
	request("one", "projects", action, 409)
	q := request("two", "projects", dailymodel.PlanCommand{ID: p.ID}, 200)
	if q.Cacheable || len(q.Targets) != 0 || len(q.Groups) != 5 || q.Title != p.Title {
		t.Fatal("viewer cannot read project")
	}
	action.Version = q.Actions[0].Version
	action.Values["role"] = "Remove access"
	request("one", "projects", action, 200)
	request("two", "projects", dailymodel.PlanCommand{ID: p.ID}, 404)
	forecast := dailymodel.PlanValues{"question": "Will it rain?", "topic": "Other", "rule": "At least 1mm", "due": dailymodel.PlanDateStr(time.Now().Add(72 * time.Hour)), "reason": "private reasoning", "chance": "84"}
	request("one", "forecasts", dailymodel.PlanCommand{Op: "new", Values: forecast}, 200)
	if p = request("two", "forecasts", dailymodel.PlanCommand{}, 200); len(p.Groups) > 0 {
		t.Fatal("private forecast listed")
	}
	forecast["scope"] = "Household"
	request("one", "forecasts", dailymodel.PlanCommand{Op: "new", Values: forecast}, 200)
	p = request("two", "forecasts", dailymodel.PlanCommand{Tab: "Household"}, 200)
	if len(p.Groups) != 1 || len(p.Groups[0].Rows) != 1 || len(p.Groups[0].Rows[0].Actions) != 1 {
		t.Fatal("missing household invitation")
	}
	join := p.Groups[0].Rows[0].Actions[0]
	request("two", "forecasts", dailymodel.PlanCommand{Op: "revise", ID: join.ID, Version: join.Version, Values: dailymodel.PlanValues{"chance": "12"}}, 200)
}
