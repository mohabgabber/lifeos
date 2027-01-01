package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

func TestMorseDelivery(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := &server{db: db, zone: time.UTC, origin: "https://life.example"}
	web := httptest.NewServer(s.handler())
	defer web.Close()
	dial := func(auth, query, origin string, allowed bool) *websocket.Conn {
		t.Helper()
		cfg, e := websocket.NewConfig("ws"+strings.TrimPrefix(web.URL, "http")+"/api/v1/hobbies/wire"+query, origin)
		if e != nil {
			t.Fatal(e)
		}
		cfg.Header.Set("Authorization", auth)
		cfg.Header.Set("User-Agent", "LifeOS application test")
		ws, e := websocket.DialConfig(cfg)
		if allowed != (e == nil) {
			t.Fatalf("connection wanted %t, %v", allowed, e)
		}
		if ws != nil {
			t.Cleanup(func() { ws.Close() })
		}
		return ws
	}
	receive := func(ws *websocket.Conn, kind string) fields {
		t.Helper()
		_ = ws.SetReadDeadline(time.Now().Add(4 * time.Second))
		var x fields
		if e := websocket.JSON.Receive(ws, &x); e != nil || x["event"] != kind {
			t.Fatalf("wanted %s got %+v %v", kind, x, e)
		}
		return x
	}
	send := func(ws *websocket.Conn, v fields) {
		t.Helper()
		if e := websocket.JSON.Send(ws, v); e != nil {
			t.Fatal(e)
		}
	}
	dial("Bearer one", "", "https://other.example", false)
	dial("Bearer invalid", "", s.origin, false)
	a := dial("Bearer one", "", s.origin, true)
	b := dial("Bearer two", "", s.origin, true)
	receive(a, "ready")
	receive(b, "ready")
	send(a, fields{"op": "list"})
	if len(receive(a, "list")["people"].([]any)) != 1 {
		t.Fatal("roster")
	}
	r := httptest.NewRequest("POST", "/api/v1/hobbies/alert-key", strings.NewReader("{}"))
	r.Header.Set("Authorization", "Bearer two")
	r.Header.Set("X-Ledger", "1")
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	var data fields
	if json.Unmarshal(w.Body.Bytes(), &data) != nil || data["key"] == nil {
		t.Fatal(w.Code)
	}
	auth := "Morse " + data["key"].(string)
	dial(auth, "", s.origin, false)
	bell := dial(auth, "?bell=1", s.origin, true)
	receive(bell, "ready")
	receive(bell, "summary")
	dm := fields{"op": "send", "peer": "two", "signal": "text", "nonce": randomID()}
	send(a, dm)
	receive(a, "error")
	dm["signal"] = "--- -.-"
	send(a, dm)
	id := receive(a, "message")["id"]
	if receive(b, "message")["signal"] != "--- -.-" {
		t.Fatal("lost marks")
	}
	alert := receive(bell, "unread")
	if alert["peer"] != nil || alert["signal"] != nil || alert["count"] != float64(1) {
		t.Fatal("alert leaked details")
	}
	send(a, dm)
	if receive(a, "message")["id"] != id {
		t.Fatal("retry duplicated a message")
	}
	dm["nonce"] = randomID()
	send(a, dm)
	receive(a, "message")
	id = receive(b, "message")["id"]
	if receive(bell, "unread")["count"] != float64(2) {
		t.Fatal("unread count")
	}
	var count int
	if e := db.QueryRow("SELECT count(*) FROM lifeos_notice WHERE member='two' AND event='morse-message'").Scan(&count); e != nil || count != 1 {
		t.Fatal("uncoalesced feed", e)
	}
	send(b, fields{"op": "history", "peer": "one"})
	if len(receive(b, "history")["items"].([]any)) != 2 {
		t.Fatal("lost history")
	}
	send(b, fields{"op": "read", "peer": "one", "before": id})
	receive(b, "read")
	receive(bell, "read")
	receive(a, "seen")
	send(a, fields{"op": "ring", "peer": "two"})
	key := receive(a, "calling")["call"]
	receive(b, "ring")
	if receive(bell, "ring")["peer"] != nil {
		t.Fatal("private identity disclosed")
	}
	send(a, fields{"op": "down", "call": key})
	receive(a, "error")
	send(bell, fields{"op": "decline", "call": key})
	receive(bell, "clear")
	receive(a, "ended")
	receive(b, "ended")
	send(b, fields{"op": "ring", "peer": "one"})
	key = receive(b, "calling")["call"]
	receive(a, "ring")
	send(a, fields{"op": "accept", "call": key})
	receive(a, "clear")
	receive(a, "live")
	receive(b, "live")
	for _, pair := range [][2]*websocket.Conn{{a, b}, {b, a}} {
		var turn any
		for _, mark := range []string{".", "-"} {
			send(pair[0], fields{"op": "down", "call": key})
			receive(pair[1], "down")
			send(pair[0], fields{"op": "up", "call": key, "signal": mark})
			receive(pair[1], "up")
			other := receive(pair[1], "message")
			mine := receive(pair[0], "message")
			if other["mine"] != false || other["id"] != mine["id"] || other["live"] != true {
				t.Fatal("wrong live turn")
			}
			if turn != nil && (other["id"] != turn || other["signal"] != ".-") {
				t.Fatal("live update did not extend message")
			}
			turn = other["id"]
		}
	}
	send(a, fields{"op": "end", "call": key})
	receive(b, "ended")
	receive(a, "ended")
	send(b, fields{"op": "up", "call": key, "signal": "."})
	receive(b, "error")
	if _, e := db.Exec("INSERT INTO lifeos_app_policy(app,member,enabled) VALUES('hobbies','two',false)"); e != nil {
		t.Fatal(e)
	}
	send(a, dm)
	receive(a, "error")
	send(b, fields{"op": "list"})
	_ = b.SetReadDeadline(time.Now().Add(2 * time.Second))
	var obj fields
	if websocket.JSON.Receive(b, &obj) == nil {
		t.Fatal("disabled member was still connected")
	}
	dial(auth, "?bell=1", s.origin, false)
}
