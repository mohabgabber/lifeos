package main

import "testing"

func TestHouseholdRooms(t *testing.T) {
	visible := func(id string) bool { return id == "one" || id == "two" }
	call := func(user string, in roomCommand, allow bool) fields {
		t.Helper()
		out, err := mediaRoom("music", user, user, user, in, visible)
		if (err == nil) != allow {
			t.Fatalf("unexpected %s result %v", in.Action, err)
		}
		reply, _ := out.(fields)
		return reply
	}
	call("a", roomCommand{Action: "start", Item: "hidden"}, false)
	start := call("a", roomCommand{Action: "start", Item: "one", Position: 7}, true)
	code := start["code"].(string)
	if _, err := mediaRoom("music", "b", "b", "b", roomCommand{Action: "join", Code: code}, func(string) bool { return false }); err == nil {
		t.Fatal("join granted private access")
	}
	check := call("b", roomCommand{Action: "join", Code: code}, true)
	if check["host"].(bool) || check["position"].(float64) != 7 {
		t.Fatal(check)
	}
	call("b", roomCommand{Action: "publish", Code: code, Item: "two"}, false)
	for i := 0; i < 2; i++ {
		call("b", roomCommand{Action: "vote", Code: code, Item: "two"}, true)
	}
	if call("a", roomCommand{Action: "poll", Code: code}, true)["votes"].(map[string]int)["two"] != 1 {
		t.Fatal("duplicate vote")
	}
	call("b", roomCommand{Action: "pause", Code: code}, false)
	call("a", roomCommand{Action: "controls", Code: code}, true)
	call("b", roomCommand{Action: "resume", Code: code}, true)
	if v := call("a", roomCommand{Action: "publish", Code: code, Item: "one"}, true); v["apply"] != true || v["playing"] != true {
		t.Fatal("late heartbeat lost shared controls", v)
	}
	call("a", roomCommand{Action: "leave", Code: code}, true)
	call("b", roomCommand{Action: "poll", Code: code}, false)
}
