package daily

import (
	"bytes"
	"encoding/json"
	"lifeos/backend"
	dailymodel "lifeos/backend/daily/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTrialAPIKeepsCheckInsPrivate(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)}
	api := backend.Handler(&s)
	post := func(user, app string, in dailymodel.LifeInput) platform.Fields {
		t.Helper()
		in.Zone = "UTC"
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/api/v1/"+app+"/life-progress", bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+user)
		r.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s %s %d %s", user, app, w.Code, w.Body.String())
		}
		var v platform.Fields
		if err = json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, app := range []string{"daily", "health"} {
		id := "a-unique-client-experiment-" + app
		def := dailymodel.TrialDefinition{Title: "Try a different morning", Kind: "custom", Days: 7, Metric: "work"}
		run := func(c dailymodel.TrialCommand) platform.Fields {
			return post("one", app, dailymodel.LifeInput{Trial: &c})
		}
		run(dailymodel.TrialCommand{Op: "view"})
		run(dailymodel.TrialCommand{Op: "preview", Definition: def})
		start := dailymodel.TrialCommand{Op: "start", ID: id, Definition: def}
		run(start)
		v := run(start)
		if len(v["runs"].([]any)) != 1 {
			t.Fatal("duplicate experiment")
		}
		day := v["today"].(string)
		check := dailymodel.TrialCommand{Op: "check", ID: id, Date: day, Check: dailymodel.TrialCheck{Met: "yes", Note: "private"}}
		run(check)
		v = run(dailymodel.TrialCommand{Op: "view", ID: id})
		rows := v["rows"].([]any)
		if rows[len(rows)-1].(map[string]any)["Status"] != "yes" {
			t.Fatal("lost check-in")
		}
		if other := post("two", app, dailymodel.LifeInput{Trial: &dailymodel.TrialCommand{Op: "view"}}); other["trial"] != nil {
			t.Fatal("another member saw the question")
		}
		if post("one", app, dailymodel.LifeInput{})["run"] == nil {
			t.Fatal("experiment missing on overview")
		}
	}
}
