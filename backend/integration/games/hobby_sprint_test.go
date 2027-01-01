package games

import (
	"bytes"
	"encoding/json"
	"lifeos/backend"
	"lifeos/backend/games"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestMathSprintHousehold(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)}
	api := backend.Handler(&s)
	call := func(actor, game, id, move string, ply int, want string) platform.Fields {
		t.Helper()
		payload, _ := json.Marshal(games.HobbyRequest{Action: "race", Name: game, ID: id, Move: move, Ply: ply})
		r := httptest.NewRequest("POST", "/api/v1/hobbies/arena", bytes.NewReader(payload))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer "+actor)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		var data platform.Fields
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &data) != nil || data["state"] != want || data["seed"] != nil {
			t.Fatalf("want %s got HTTP %d %s", want, w.Code, w.Body.String())
		}
		return data
	}
	const game = "Parity"
	wait := call("one", game, "", "", 0, "waiting")
	id := wait["id"].(string)
	call("one", "Arithmetic", "", "", 0, "busy")
	call("two", game, id, "leave", 0, "ended") // Not yet a participant.
	if live := call("two", game, "", "", 0, "countdown"); live["id"] != id || live["prompt"] != nil {
		t.Fatal(live)
	}
	if _, err := db.Exec("UPDATE hobby_sprint SET started=now()-interval '1 second' WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	a := call("one", game, id, "", 0, "playing")
	b := call("two", game, id, "", 0, "playing")
	if a["prompt"] != b["prompt"] || a["answer"] != nil {
		t.Fatal("unequal questions or leaked key")
	}
	n, err := strconv.Atoi(a["prompt"].(string))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		hit := call("one", game, id, strconv.Itoa(n%2), 0, "playing")
		if hit["score"] != float64(1) || hit["ply"] != float64(1) {
			t.Fatal("turn counted twice or lost", hit)
		}
	}
	miss := call("two", game, id, strconv.Itoa(1-n%2), 0, "playing")
	if miss["score"] != float64(-1) || miss["rival"] != float64(1) {
		t.Fatal(miss)
	}
	if _, err = db.Exec("UPDATE hobby_sprint SET expires=now()-interval '1 second' WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	result := call("one", game, id, "0", 1, "finished")
	if result["ply"] != float64(1) || result["score"] != float64(1) {
		t.Fatal("late answer accepted")
	}
	next := call("two", game, "", "", 0, "waiting")["id"].(string)
	call("one", game, id, "leave", 0, "ended")
	call("one", game, "", "", 0, "countdown")
	call("two", game, next, "leave", 0, "ended")
	call("one", game, next, "", 0, "ended")
	stale := call("one", game, "", "", 0, "waiting")["id"].(string)
	if _, err = db.Exec("UPDATE hobby_sprint SET host_seen=now()-interval '30 seconds' WHERE id=$1", stale); err != nil {
		t.Fatal(err)
	}
	call("one", game, stale, "", 0, "ended")
}
