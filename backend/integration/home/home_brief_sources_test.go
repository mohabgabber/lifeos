package home

import (
	"encoding/json"
	dailymodel "lifeos/backend/daily/model"
	healthmodel "lifeos/backend/health/model"
	homemodel "lifeos/backend/home/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"strings"
	"testing"
	"time"
)

func TestHomeBriefOptionalSourceFailure(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC}
	call := integrationfixtures.SettingsClient(t, &s)
	// An older, incompatible project must not break a valid Daily or Health summary.
	insert := func(app, kind, id string, value any) {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		sealed, err := platform.AppSeal(app, "one", "item/"+id+"/"+kind, raw, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec("INSERT INTO lifeos_item(app,id,owner,kind,payload) VALUES($1,$2,'one',$3,$4)", app, id, kind, sealed); err != nil {
			t.Fatal(err)
		}
	}
	insert("projects", "project", "broken", "old format")
	insert("health", "entry", "valid", healthmodel.HealthEntry{At: time.Now().UTC(), Type: "steps", Mode: "override", Value: 1234})
	load := func() platform.Fields {
		return call("one", "v1/handoff", platform.Fields{"op": "brief", "state": platform.Fields{}}, 200)
	}
	x := load()
	if x["partial"] != true || !strings.Contains(x["audio"].(string), "1234 steps") {
		t.Fatalf("missing usable briefing: %#v", x)
	}
	if _, err := db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES ('one','health','fixture'),('one','projects','fixture')"); err != nil {
		t.Fatal(err)
	}
	x = load()
	if x["partial"] != false || strings.Contains(x["audio"].(string), "1234 steps") {
		t.Fatalf("protected inputs should be excluded: %#v", x)
	}
}

func TestHomeBriefSourceRollback(t *testing.T) {
	db := integrationfixtures.FinanceTestDatabase(t)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	a := platform.AppRequest{Ctx: t.Context(), Tx: tx}
	if homemodel.BriefSource(a, "test", func() error { _, e := tx.Exec("SELECT 1/0"); return e }) {
		t.Fatal("failed optional query succeeded")
	}
	if _, err = tx.Exec("SELECT 1"); err != nil {
		t.Fatal(err)
	}
}

func TestHomeBriefReadsDoNotWaitForPersonalWrites(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	writer, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Rollback()
	reader, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Rollback()
	if _, err = reader.Exec("SET LOCAL lock_timeout='400ms'"); err != nil {
		t.Fatal(err)
	}
	a := platform.AppRequest{Ctx: t.Context(), Tx: writer}
	a.ID = "one"
	for _, item := range [][3]string{{"mind", "timer", "focus"}, {"health", "goals", "health"}, {"health", "coach-profile", "settings"}} {
		a.App = item[0]
		if _, err = a.Personal(item[1], item[2]); err != nil {
			t.Fatal(err)
		}
	}
	// Previously Home took timer → goals, whereas Health took goals →
	// profile → timer. A reader should now be able to use committed data
	// while another transaction holds all three mutation locks.
	a.Tx = reader
	a.App = "mind"
	if _, err = dailymodel.WellbeingFocus(a); err != nil {
		t.Fatal(err)
	}
	a.App = "health"
	if _, err = healthmodel.HealthSnapshot(a, healthmodel.HealthInput{Day: "2026-01-01", Zone: "UTC", Days: 1}); err != nil {
		t.Fatal(err)
	}
	if _, _, err = dailymodel.DecodeCoach(a.PersonalSnapshot("coach-profile", "settings")); err != nil {
		t.Fatal(err)
	}
	var locked int
	if err = reader.QueryRow("SELECT count(*) FROM pg_locks WHERE pid=pg_backend_pid() AND locktype='advisory'").Scan(&locked); err != nil {
		t.Fatal(err)
	}
	if locked != 0 {
		t.Fatalf("readers acquired %d advisory locks", locked)
	}
}
