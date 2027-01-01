package cinema

import (
	"encoding/json"
	cinemamodel "lifeos/backend/cinema/model"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestCinemaUnlimitedAndCompletion(t *testing.T) {
	id := strings.Repeat("b", 40)
	dir := "/stage/lifeos-check-title"
	state := cinemamodel.TransferJob{ID: id, Labels: []string{"lifeos-check"}, Dir: dir, Metadata: 1, Status: 4, Remaining: 42, Files: []cinemamodel.TransferFile{{Name: "film.mp4", Length: 42}}, Wanted: []int{1}}
	var commands []string
	var change cinemamodel.TransferArgs
	var mu sync.Mutex
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var body struct {
			Method    string
			Arguments cinemamodel.TransferArgs
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		var result any = cinemamodel.TransferArgs{}
		switch body.Method {
		case "torrent-get":
			foreign := state
			foreign.ID = strings.Repeat("a", 40)
			foreign.Labels = []string{"other"}
			result = cinemamodel.TransferArgs{"torrents": []cinemamodel.TransferJob{state, foreign}}
		case "torrent-set":
			change = body.Arguments
		case "torrent-start", "torrent-stop":
			if ids := body.Arguments["ids"].([]any); len(ids) != 1 || ids[0] != id {
				t.Error("wrong targets")
			}
			commands = append(commands, body.Method)
		default:
			t.Error(body.Method)
		}
		json.NewEncoder(w).Encode(cinemamodel.TransferArgs{"result": "success", "arguments": result})
	}))
	defer remote.Close()
	c := &TransferClient{Address: remote.URL, Label: "lifeos-check"}
	resume := cinemamodel.TransferAction{ID: id, Action: "resume", Wanted: []int{0}, Confirm: true}
	if _, e := c.Manage(t.Context(), resume); e != nil {
		t.Fatal(e)
	}
	mu.Lock()
	if change["downloadLimited"] != false || change["uploadLimited"] != false || change["seedRatioLimit"] != float64(0) || change["seedRatioMode"] != float64(1) {
		t.Fatal(change)
	}
	mu.Unlock()
	stop := func() error { e := c.stopCompleted(t.Context()); mu.Lock(); return e }
	if e := stop(); e != nil || strings.Join(commands, ",") != "torrent-start" {
		t.Fatal("stopped incomplete download", e)
	}
	state.Remaining = 0
	state.Percent = 1
	state.Files[0].Completed = 42
	for _, stage := range []int{4, 5, 6} {
		state.Status = stage
		commands = nil
		mu.Unlock()
		if e := stop(); e != nil || strings.Join(commands, ",") != "torrent-stop" {
			t.Fatalf("state %d: %v %v", stage, e, commands)
		}
	}
	mu.Unlock()
	if _, e := c.Manage(t.Context(), resume); e == nil {
		t.Fatal("completed job restarted")
	}
	mu.Lock()
	state.Status = 2
	commands = nil
	mu.Unlock()
	if e := stop(); e != nil || len(commands) != 0 {
		t.Fatal("stopped verification")
	}
	state.Status = 0
	state.Percent = 0
	state.Files[0].Completed = 0
	resume.Download = 500
	resume.Upload = 100
	mu.Unlock()
	_, err := c.Manage(t.Context(), resume)
	mu.Lock()
	defer mu.Unlock()
	if e := err; e != nil || change["downloadLimit"] != float64(500) || change["uploadLimit"] != float64(100) || change["downloadLimited"] != true {
		t.Fatal("manual speed limits", e)
	}
}
