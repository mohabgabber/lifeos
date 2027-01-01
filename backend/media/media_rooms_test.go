package media

import (
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	"testing"
)

func TestHouseholdRooms(t *testing.T) {
	visible := func(id string) bool { return id == "one" || id == "two" }
	call := func(user string, in mediamodel.RoomCommand, allow bool) platform.Fields {
		t.Helper()
		out, err := mediamodel.MediaRoom("music", user, user, user, in, visible)
		if (err == nil) != allow {
			t.Fatalf("unexpected %s result %v", in.Action, err)
		}
		reply, _ := out.(platform.Fields)
		return reply
	}
	call("a", mediamodel.RoomCommand{Action: "start", Item: "hidden"}, false)
	start := call("a", mediamodel.RoomCommand{Action: "start", Item: "one", Position: 7}, true)
	code := start["code"].(string)
	if _, err := mediamodel.MediaRoom("music", "b", "b", "b", mediamodel.RoomCommand{Action: "join", Code: code}, func(string) bool { return false }); err == nil {
		t.Fatal("join granted private access")
	}
	check := call("b", mediamodel.RoomCommand{Action: "join", Code: code}, true)
	if check["host"].(bool) || check["position"].(float64) != 7 {
		t.Fatal(check)
	}
	call("b", mediamodel.RoomCommand{Action: "publish", Code: code, Item: "two"}, false)
	for i := 0; i < 2; i++ {
		call("b", mediamodel.RoomCommand{Action: "vote", Code: code, Item: "two"}, true)
	}
	if call("a", mediamodel.RoomCommand{Action: "poll", Code: code}, true)["votes"].(map[string]int)["two"] != 1 {
		t.Fatal("duplicate vote")
	}
	call("b", mediamodel.RoomCommand{Action: "pause", Code: code}, false)
	call("a", mediamodel.RoomCommand{Action: "controls", Code: code}, true)
	call("b", mediamodel.RoomCommand{Action: "resume", Code: code}, true)
	if v := call("a", mediamodel.RoomCommand{Action: "publish", Code: code, Item: "one"}, true); v["apply"] != true || v["playing"] != true {
		t.Fatal("late heartbeat lost shared controls", v)
	}
	call("a", mediamodel.RoomCommand{Action: "leave", Code: code}, true)
	call("b", mediamodel.RoomCommand{Action: "poll", Code: code}, false)
}
