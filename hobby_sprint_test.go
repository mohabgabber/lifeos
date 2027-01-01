package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strconv"
	"testing"
	"time"
)

func TestSprintChallenges(t *testing.T) {
	for _, game := range []string{"Arithmetic", "Percentages", "Common factors", "Remainders", "Square sprint", "Parity", "Pattern lock"} {
		for turn := 0; turn < 100; turn++ {
			quiz, ok := sprintChallenge(game, "same seed", turn)
			same, _ := sprintChallenge(game, "same seed", turn)
			if !ok || quiz.prompt == "" || quiz.answer < 0 || quiz.answer >= len(quiz.choices) || !reflect.DeepEqual(quiz, same) {
				t.Fatalf("%s inconsistent challenge %+v", game, quiz)
			}
			seen := map[string]bool{}
			for _, s := range quiz.choices {
				if seen[s] || s == "" {
					t.Fatalf("%s invalid options %+v", game, quiz)
				}
				seen[s] = true
			}
			if game == "Parity" {
				x, _ := strconv.Atoi(quiz.prompt)
				if x%2 != quiz.answer {
					t.Fatalf("bad parity %+v", quiz)
				}
			}
		}
	}
	if _, ok := sprintChallenge("Gibberish", "seed", 0); ok {
		t.Fatal("unknown race accepted")
	}
}

func TestMathSprintHousehold(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)}
	api := s.handler()
	call := func(actor, game, id, move string, ply int, want string) fields {
		t.Helper()
		payload, _ := json.Marshal(hobbyRequest{Action: "race", Name: game, ID: id, Move: move, Ply: ply})
		r := httptest.NewRequest("POST", "/api/v1/hobbies/arena", bytes.NewReader(payload))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer "+actor)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		var data fields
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
