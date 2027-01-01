package worklab

import (
	"encoding/json"
	"fmt"
	worklabmodel "lifeos/backend/worklab/model"
	"testing"
	"time"
)

func TestPaperReplayAndRestart(t *testing.T) {
	var rows []worklabmodel.CareerFix
	for i, p := range []float64{1, 1.01, 1.02, 1.1, 1.2, 1.3, 1.1, 1.05, 1.1} {
		day := fmt.Sprintf("2026-01-%02d", i+1)
		rows = append(rows, worklabmodel.CareerFix{Day: day, Rates: map[string]float64{"USD": p}})
	}
	at := time.Date(2026, 1, 9, 18, 0, 0, 0, time.UTC)
	r := worklabmodel.PaperRun{Created: "2026-01-04T00:00:00Z", Strategy: worklabmodel.PaperConfig{Mode: "trend", Lookback: 2, Symbol: "USD", Cost: 2}}
	r.Advance(rows[:6], at)
	raw, _ := json.Marshal(r)
	var resumed worklabmodel.PaperRun
	if e := json.Unmarshal(raw, &resumed); e != nil {
		t.Fatal(e)
	}
	resumed.Advance(rows, at)
	resumed.Advance(rows, at)
	if len(resumed.Marks) != 5 || resumed.Marks[0].Date != "2026-01-05" || resumed.Marks[0].Net != 9998 || !resumed.Marks[0].Replay || resumed.Marks[4].Replay || resumed.Marks[3].Position != 0 || resumed.Marks[2].Position != 1 {
		t.Fatal(resumed.Marks)
	}
}
