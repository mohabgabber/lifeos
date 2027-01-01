package daily

import (
	"encoding/json"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	"testing"
	"time"
)

func TestMindClock(t *testing.T) {
	state := dailymodel.DefaultFocus()
	const start = int64(50000)
	const min = int64(60000)
	apply := func(cmd string, when int64) {
		t.Helper()
		if err := state.Change(dailymodel.MindInput{Command: cmd, Plan: state.Plan}, when, "tablet"); err != nil {
			t.Fatal(err)
		}
	}
	apply("alerts", start)
	apply("start", start)
	if state.End != start+20*min || state.Session == "" || state.Plan.Rest != 10 {
		t.Fatal(state)
	}
	apply("pause", start+min)
	if state.Advance(start+200*min, false) {
		t.Fatal("paused timer moved")
	}
	apply("resume", start+201*min)
	if state.End != start+220*min || state.Paused != 200*min {
		t.Fatal(state)
	}
	state.Advance(state.End, false)
	if state.Phase != "break" || len(state.History) != 1 || state.Claim("phone", state.Start) || !state.Claim("tablet", state.Start) || state.Claim("tablet", state.Start) {
		t.Fatal("alert not unique")
	}
	apply("skip", state.Start)
	if state.Phase != "focus" || state.Round != 2 {
		t.Fatal(state)
	}
	raw, _ := json.Marshal(state)
	var restored dailymodel.FocusState
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	restored.Advance(restored.Start+80*min, false)
	if restored.Phase != "long break" || restored.End-restored.Start != 20*min || len(restored.History) != 4 {
		t.Fatal(restored)
	}
	end := restored.End
	if !restored.Advance(end, false) || restored.Advance(end, false) || len(restored.History) != 4 || restored.Phase != "finished" || restored.Claim("tablet", end+100000) {
		t.Fatal("sleep or duplicate completion")
	}
	apply("skip", state.Start)
	if len(state.History) != 1 {
		t.Fatal("skip credited work")
	}
	apply("reset", state.Start)
	if state.Phase != "ready" || len(state.History) != 1 || state.Session != "" {
		t.Fatal(state)
	}
}

func TestJournalPromptsAndReflections(t *testing.T) {
	for _, kind := range []string{"Morning intention", "Evening reflection", "Achievement", "Prompt"} {
		entry := dailymodel.MindRecord{Kind: kind, At: time.Now().UnixMilli(), Text: "  Note  "}
		if kind != "Prompt" {
			entry.Prompt = "  Question?  "
		}
		if err := entry.Validate("mind"); err == nil {
			t.Fatal("leaked to Mind", kind)
		}
		if err := entry.Validate(platform.MindJournal); err != nil {
			t.Fatal(kind, err)
		}
		if entry.Text != "Note" || (kind != "Prompt" && entry.Prompt != "Question?") {
			t.Fatal("incorrect snapshot", entry)
		}
	}
	prompt := dailymodel.MindRecord{Kind: "Prompt", At: time.Now().UnixMilli(), Text: "Question?", VoiceSeconds: 1}
	if prompt.Validate(platform.MindJournal) == nil {
		t.Fatal("allowed a voice prompt")
	}
	prompt.VoiceSeconds = 0
	prompt.Text = string(make([]byte, 2001))
	if prompt.Validate(platform.MindJournal) == nil {
		t.Fatal("oversized prompt")
	}
}
