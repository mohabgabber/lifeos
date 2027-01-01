package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

func settingsClient(t *testing.T, s *server) func(string, string, fields, int) fields {
	t.Helper()
	return settingsRoutesClient(t, s.handler())
}
func settingsRoutesClient(t *testing.T, api http.Handler) func(string, string, fields, int) fields {
	t.Helper()
	call := func(member, path string, body fields, status int) fields {
		t.Helper()
		method := "GET"
		if body != nil {
			method = "POST"
		}
		data, _ := json.Marshal(body)
		r := httptest.NewRequest(method, "/api/"+path, bytes.NewReader(data))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer "+member)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s status %d want %d", path, w.Code, status)
		}
		var out fields
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	return call
}

func TestIndependentAccountSettings(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)}
	call := settingsClient(t, &s)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	pass := "test-only-password"
	exec("UPDATE members SET hash=$1 WHERE id='one'", s.hash(pass, randomID()))
	exec("INSERT INTO lifeos_access(member,finance_enabled) VALUES('two',false)")
	exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES ('one','finance','fixture'),('one','mind','fixture'),('one','mind-journal','fixture'),('one','music','fixture'),('one','cinema','fixture'),('two','learning','fixture'),('two','music','fixture')")
	exec("INSERT INTO lifeos_avatar(member,version,data) VALUES ('one',7,$1)", []byte{7})
	call("absent", "v1/settings", nil, 401)
	call("one", "state", nil, 423)
	call("two", "state", nil, 403)
	for _, who := range []string{"one", "two"} {
		call(who, "profile", fields{"name": "New name"}, 200)
		out := call(who, "v1/settings", nil, 200)
		if (who == "one") != (out["me"].(fields)["avatarVersion"] == float64(7)) {
			t.Fatal("wrong avatar revision")
		}
		targets := out["pinTargets"].([]any)
		if slices.Contains(targets, "settings") || slices.Contains(targets, "finance") != (who == "one") || !slices.Contains(targets, "hobbies") || slices.Contains(targets, mindJournal) != (who == "two") {
			t.Fatal("wrong optional PIN targets", targets)
		}
		want := []any{"cinema", "finance", "mind", "music"}
		if who == "two" {
			want = []any{"learning", "music"}
		}
		if out["me"].(fields)["name"] != "New name" || !slices.Equal(out["pins"].([]any), want) || out["records"] != nil {
			t.Fatal("wrong member settings", out["pins"])
		}
	}
	call("two", "profile", fields{"name": "Two", "household": "Not allowed"}, 403)

	call("absent", "v1/settings/household", nil, 401)
	call("two", "v1/settings/household", nil, 403)
	call("two", "v1/household", nil, 403)
	call("two", "members/one/reset", fields{}, 403)
	call("one", "members/two/reset", fields{"password": "temporary-password", "confirmation": "temporary-password", "currentPassword": "wrong-credential"}, 400)
	s.deliver = func(_, _, _ string) bool { return true }
	call("one", "invites", fields{"email": "guest@example.test", "role": "restricted", "financeEnabled": false}, 200)
	directory := call("one", "v1/settings/household", nil, 200)
	if len(directory) != 5 || len(directory["members"].([]any)) != 2 || directory["household"] != "Example" || len(directory["invites"].([]any)) != 1 {
		t.Fatal("unexpected household directory")
	}
	invitation := directory["invites"].([]any)[0].(fields)
	if invitation["role"] != "restricted" || invitation["financeEnabled"] != false || invitation["delivery"] != "sent" || invitation["link"] != nil {
		t.Fatal("wrong invitation permissions")
	}
	overview := call("one", "v1/household", nil, 200)
	serverStatus := overview["server"].(fields)
	if overview["storage"] != nil || serverStatus["pendingJobs"] != nil || serverStatus["failedJobs"] != nil || len(overview["audit"].([]any)) != 1 {
		t.Fatal("locked Finance information returned or missing audit")
	}
	call("one", "state", nil, 423)
	for _, pin := range []string{"529731", "62849512", ""} {
		call("one", "v1/hobbies/pin", fields{"currentPassword": pass, "pin": pin, "confirmation": pin}, 200)
		saved := call("one", "v1/settings", nil, 200)["pins"].([]any)
		if slices.Contains(saved, "hobbies") != (pin != "") || !slices.Contains(saved, "finance") {
			t.Fatal("lock scope changed", saved)
		}
	}
	call("one", "v1/music/pin", fields{"currentPassword": "not-the-password"}, 400)
	call("one", "v1/mind-journal/pin", fields{"currentPassword": pass}, 423)
	for _, app := range []string{"music", "cinema", "mind", "mind-journal", "security"} {
		call("one", "v1/"+app+"/pin", fields{"currentPassword": pass, "pin": "", "confirmation": ""}, 200)
		pins := call("one", "v1/settings", nil, 200)["pins"].([]any)
		if app == "music" && !slices.Equal(pins, []any{"cinema", "finance", "mind"}) {
			t.Fatal(pins)
		}
		if app == "mind" && !slices.Equal(pins, []any{"finance", "mind-journal"}) {
			t.Fatal(pins)
		}
		if app == "security" && len(pins) != 0 {
			t.Fatal(pins)
		}
	}
	if len(call("two", "v1/settings", nil, 200)["pins"].([]any)) != 2 {
		t.Fatal("another member's PIN was changed")
	}
	unlocked := call("one", "v1/household", nil, 200)
	if unlocked["storage"] == nil || unlocked["server"].(fields)["pendingJobs"] == nil {
		t.Fatal("missing unlocked storage or jobs")
	}
	p := s.defaults()
	p.DefaultApp = "help"
	p.AppOrder = []string{"books", "help", "settings"}
	p.Favorites = []string{"help", "music"}
	raw, _ := json.Marshal(p)
	exec("INSERT INTO lifeos_preferences(member,body) VALUES ('one',$1)", raw)
	got := call("one", "v1/preferences", nil, 200)
	if got["defaultApp"] != "home" || !slices.Equal(got["appOrder"].([]any), []any{"settings"}) || !slices.Equal(got["favorites"].([]any), []any{"music"}) {
		t.Fatal("retired launcher entry", got)
	}
}
func TestHouseholdAppPolicies(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	call := settingsClient(t, &server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)})
	if _, err := db.Exec(`INSERT INTO lifeos_access(member,restricted) VALUES('two',true);
 INSERT INTO lifeos_app_lock(member,app,verifier) VALUES('one','music','dummy'),('one','finance','dummy')`); err != nil {
		t.Fatal(err)
	}
	const path = "v1/settings/household/members/two/apps"
	call("absent", path, nil, 401)
	call("two", path, nil, 403)
	call("one", "v1/settings/household/members/one/apps", nil, 403)
	call("one", "v1/settings/household/members/missing/apps", nil, 404)
	read := func() map[string]fields {
		t.Helper()
		data := call("one", path, nil, 200)
		index := map[string]fields{}
		for _, v := range data["apps"].([]any) {
			p := v.(fields)
			index[p["app"].(string)] = p
			if p["member"] != nil || p["used"] != nil || p["pinEnabled"] != nil {
				t.Fatal("non-policy details returned")
			}
		}
		return index
	}
	initial := read()
	if len(initial) != len(launcherApps)-2 || initial["finance"] != nil || initial["settings"] != nil || initial[mindJournal] != nil || initial["music"]["locked"] != true || len(initial["music"]) != 2 {
		t.Fatal("wrong policy scopes", initial)
	}
	if initial["learning"]["enabled"] != false || initial["cinema"]["age"] != float64(12) || initial["cinema"]["enabled"] != true {
		t.Fatal("invalid restricted defaults")
	}
	write := fields{"member": "two", "enabled": true, "quotaMB": 64, "version": 0}
	call("one", "v1/music/policy", write, 403)
	call("two", "v1/learning/policy", write, 403)
	call("two", "v1/learning/access", fields{}, 403)
	call("one", "v1/learning/policy", write, 200)
	call("one", "v1/learning/policy", write, 409)
	call("one", "v1/cinema/policy", fields{"member": "two", "enabled": true, "quotaMB": 256, "age": 8, "version": 0}, 200)
	now := read()
	if !slices.Equal(call("two", "v1/settings", nil, 200)["pinTargets"].([]any), []any{"cinema", "finance", "learning"}) {
		t.Fatal("incorrect PIN targets for restricted member")
	}
	if now["cinema"]["age"] != float64(8) || now["learning"]["quotaMB"] != float64(0) || now["learning"]["version"] != float64(1) || now["learning"]["enabled"] != true || now["daily"]["enabled"] != false {
		t.Fatal("changes crossed app boundaries")
	}
	if call("two", "v1/learning/access", fields{}, 200)["quotaMB"] != float64(0) {
		t.Fatal("unexpected member allowance")
	}
	write["version"] = 1
	delete(write, "quotaMB")
	write["enabled"] = false
	call("one", "v1/learning/policy", write, 200)
	call("two", "v1/learning/access", fields{}, 403)
	call("one", "state", nil, 423)
	if _, err := db.Exec("UPDATE members SET active=false WHERE id='two'"); err != nil {
		t.Fatal(err)
	}
	call("one", path, nil, 404)
}

func TestAcademyStorageDoesNotReserveAgainstLegacyQuotas(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	tx, e := db.BeginTx(t.Context(), nil)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	for _, app := range []string{"learning", "research", "music"} {
		if _, e = tx.Exec("INSERT INTO lifeos_storage_limit(app,limit_mb) VALUES($1,1) ON CONFLICT(app) DO UPDATE SET limit_mb=1", app); e != nil {
			t.Fatal(e)
		}
		a := appRequest{t.Context(), tx, appSession{member: member{ID: "one"}, App: app, Quota: 1}}
		x, e := a.save(appItem{Kind: "upload", Audience: "private"}, fields{"title": "Test reservation"})
		if e != nil {
			t.Fatal(e)
		}
		_, e = a.beginFile(x.ID, "original", randomID(), 2<<20)
		if (app == "music") != (e != nil) {
			t.Fatalf("%s: unexpected reservation result %v", app, e)
		}
		if _, e = a.beginFile(x.ID, "original", randomID(), 0); e == nil {
			t.Fatalf("%s: empty upload accepted", app)
		}
	}
}

func TestSettingsNotifications(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	call := settingsClient(t, &server{db: db, zone: time.UTC})
	if _, err := db.Exec("INSERT INTO lifeos_delivery(member,app,event,channels) VALUES ('one','music','room-invite','{}'),('two','music','room-invite','{}')"); err != nil {
		t.Fatal(err)
	}
	const path = "v1/settings/center"
	for _, on := range []bool{false, true} {
		rule := fields{"android": on, "windows": on, "web": on, "priority": "normal", "group": true}
		call("one", path, fields{"op": "app-notifications", "app": "music", "rule": rule}, 200)
		result := call("one", path, fields{"op": "notifications"}, 200)
		rules := result["rules"].(fields)
		if len(result) != 1 || len(rules) != 1 || rules["music/"].(fields)["windows"] != on || rules["music/"].(fields)["android"] != on {
			t.Fatal("switch did not replace per-event rules", result)
		}
	}
	if call("two", path, fields{"op": "notifications"}, 200)["rules"].(fields)["music/room-invite"] == nil {
		t.Fatal("changed another account's delivery rules")
	}
}
