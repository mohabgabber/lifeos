package games

import (
	"encoding/json"
	"golang.org/x/net/websocket"
	"lifeos/backend"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMorseDelivery(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := &platform.Server{Db: db, Zone: time.UTC, Origin: "https://life.example"}
	web := httptest.NewServer(backend.Handler(s))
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
	receive := func(ws *websocket.Conn, kind string) platform.Fields {
		t.Helper()
		_ = ws.SetReadDeadline(time.Now().Add(4 * time.Second))
		var x platform.Fields
		if e := websocket.JSON.Receive(ws, &x); e != nil || x["event"] != kind {
			t.Fatalf("wanted %s got %+v %v", kind, x, e)
		}
		return x
	}
	send := func(ws *websocket.Conn, v platform.Fields) {
		t.Helper()
		if e := websocket.JSON.Send(ws, v); e != nil {
			t.Fatal(e)
		}
	}
	dial("Bearer one", "", "https://other.example", false)
	dial("Bearer invalid", "", s.Origin, false)
	a := dial("Bearer one", "", s.Origin, true)
	b := dial("Bearer two", "", s.Origin, true)
	receive(a, "ready")
	receive(b, "ready")
	send(a, platform.Fields{"op": "list"})
	if len(receive(a, "list")["people"].([]any)) != 1 {
		t.Fatal("roster")
	}
	r := httptest.NewRequest("POST", "/api/v1/hobbies/alert-key", strings.NewReader("{}"))
	r.Header.Set("Authorization", "Bearer two")
	r.Header.Set("X-Ledger", "1")
	w := httptest.NewRecorder()
	backend.Handler(s).ServeHTTP(w, r)
	var data platform.Fields
	if json.Unmarshal(w.Body.Bytes(), &data) != nil || data["key"] == nil {
		t.Fatal(w.Code)
	}
	auth := "Morse " + data["key"].(string)
	dial(auth, "", s.Origin, false)
	bell := dial(auth, "?bell=1", s.Origin, true)
	receive(bell, "ready")
	receive(bell, "summary")
	dm := platform.Fields{"op": "send", "peer": "two", "signal": "text", "nonce": platform.RandomID()}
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
	dm["nonce"] = platform.RandomID()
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
	send(b, platform.Fields{"op": "history", "peer": "one"})
	if len(receive(b, "history")["items"].([]any)) != 2 {
		t.Fatal("lost history")
	}
	send(b, platform.Fields{"op": "read", "peer": "one", "before": id})
	receive(b, "read")
	receive(bell, "read")
	receive(a, "seen")
	send(a, platform.Fields{"op": "ring", "peer": "two"})
	key := receive(a, "calling")["call"]
	receive(b, "ring")
	if receive(bell, "ring")["peer"] != nil {
		t.Fatal("private identity disclosed")
	}
	send(a, platform.Fields{"op": "down", "call": key})
	receive(a, "error")
	send(bell, platform.Fields{"op": "decline", "call": key})
	receive(bell, "clear")
	receive(a, "ended")
	receive(b, "ended")
	send(b, platform.Fields{"op": "ring", "peer": "one"})
	key = receive(b, "calling")["call"]
	receive(a, "ring")
	send(a, platform.Fields{"op": "accept", "call": key})
	receive(a, "clear")
	receive(a, "live")
	receive(b, "live")
	for _, pair := range [][2]*websocket.Conn{{a, b}, {b, a}} {
		var turn any
		for _, mark := range []string{".", "-"} {
			send(pair[0], platform.Fields{"op": "down", "call": key})
			receive(pair[1], "down")
			send(pair[0], platform.Fields{"op": "up", "call": key, "signal": mark})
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
	send(a, platform.Fields{"op": "end", "call": key})
	receive(b, "ended")
	receive(a, "ended")
	send(b, platform.Fields{"op": "up", "call": key, "signal": "."})
	receive(b, "error")
	if _, e := db.Exec("INSERT INTO lifeos_app_policy(app,member,enabled) VALUES('hobbies','two',false)"); e != nil {
		t.Fatal(e)
	}
	send(a, dm)
	receive(a, "error")
	send(b, platform.Fields{"op": "list"})
	_ = b.SetReadDeadline(time.Now().Add(2 * time.Second))
	var obj platform.Fields
	if websocket.JSON.Receive(b, &obj) == nil {
		t.Fatal("disabled member was still connected")
	}
	dial(auth, "?bell=1", s.Origin, false)
}
