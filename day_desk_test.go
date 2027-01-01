package main

import (
	"testing"
	"time"
)

func TestHomeActivityBoundaries(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	s := server{db: financeTestDatabase(t), zone: time.UTC}
	call := settingsClient(t, &s)
	const api = "v1/handoff"
	call("two", api, fields{"op": "save", "device": "Android", "app": "learning", "id": "first", "state": fields{"kind": "lesson"}}, 200)
	list := func(user string) int { return len(call(user, api, fields{"op": "activity"}, 200)["items"].([]any)) }
	if list("two") != 1 || list("one") != 0 {
		t.Fatal("private activity mixed between members")
	}
	if _, e := s.db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES('two','learning','test')"); e != nil {
		t.Fatal(e)
	}
	if list("two") != 0 {
		t.Fatal("protected previews exposed")
	}
	personal := call("one", api, fields{"op": "list"}, 200)
	if personal["widgets"].([]any)[0] != "moments" || personal["momentsAvailable"] != true {
		t.Fatal("missing Moments shortcut on Home")
	}
	call("one", api, fields{"op": "layout", "widgets": []string{"continue"}}, 200)
	v := call("one", api, fields{"op": "list", "widgets": []string{"context"}}, 200)
	if len(v["widgets"].([]any)) != 1 || v["context"] == nil {
		t.Fatal("missing environmental layout")
	}
	if call("one", api, fields{"op": "list"}, 200)["widgets"].([]any)[0] != "continue" {
		t.Fatal("preset overwrote default layout")
	}
	call("one", api, fields{"op": "list", "widgets": []string{"context", "context"}}, 400)
}
