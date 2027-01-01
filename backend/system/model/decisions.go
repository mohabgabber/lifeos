package model

import (
	"encoding/json"
	"fmt"
	"lifeos/backend/internal/platform"
	"net/http"
	"sort"
	"strings"
	"time"
)

type MarketDecision struct {
	Approach     string   `json:"approach,omitempty"`
	Expected     string   `json:"expected,omitempty"`
	Assumptions  string   `json:"assumptions,omitempty"`
	Invalidation string   `json:"invalidation,omitempty"`
	Research     string   `json:"research,omitempty"`
	Benchmark    string   `json:"benchmark,omitempty"`
	Actual       *float64 `json:"actual,omitempty"`
	Comparison   *float64 `json:"comparison,omitempty"`
	ResolvedAt   string   `json:"resolvedAt,omitempty"`
	Thesis       string   `json:"thesis"`
	Risks        string   `json:"risks"`
	Horizon      string   `json:"horizon"`
	Direction    string   `json:"direction"`
	Confidence   int      `json:"confidence"`
	At           string   `json:"at"`
	Correct      *bool    `json:"correct,omitempty"`
	Review       string   `json:"review,omitempty"`
}

func DecisionLog(a platform.AppRequest, r *http.Request) (any, error) {
	var q struct {
		Instrument, Action string
		Version, Index     int
		Entry              MarketDecision
	}
	if err := platform.Decode(r, &q); err != nil {
		return nil, err
	}
	if len(q.Instrument) > 150 || strings.TrimSpace(q.Instrument) == "" {
		return nil, platform.Bad("Choose an instrument")
	}
	record, err := a.Personal("decisions", q.Instrument)
	if err != nil {
		return nil, err
	}
	rows := []MarketDecision{}
	if record.Version > 0 {
		if err = json.Unmarshal(record.Data, &rows); err != nil {
			return nil, err
		}
	}
	if q.Action != "" {
		if record.Version != q.Version {
			return nil, platform.Problem{Code: 409, Text: "The journal changed. Reopen it before saving."}
		}
		e := q.Entry
		switch q.Action {
		case "record":
			if len(rows) >= 200 || e.Confidence < 0 || e.Confidence > 100 || strings.TrimSpace(e.Thesis) == "" || len(e.Thesis)+len(e.Risks) > 3200 || len(e.Horizon) > 48 || (e.Direction != "Up" && e.Direction != "Down") {
				return nil, platform.Bad("Check the thesis, direction, horizon and confidence")
			}
			if strings.TrimSpace(e.Horizon) == "" || len(e.Approach) > 90 || len(e.Expected)+len(e.Assumptions)+len(e.Invalidation)+len(e.Research)+len(e.Benchmark) > 5000 {
				return nil, platform.Bad("Add a time horizon and shorten the notes")
			}
			e.Actual, e.Comparison, e.ResolvedAt = nil, nil, ""
			e.At = time.Now().UTC().Format(time.RFC3339)
			e.Correct = nil
			e.Review = ""
			rows = append([]MarketDecision{e}, rows...)
		case "resolve":
			if q.Index < 0 || q.Index >= len(rows) || rows[q.Index].Correct != nil || e.Correct == nil || len(e.Review) > 800 {
				return nil, platform.Bad("Choose an open decision")
			}
			if e.Actual != nil {
				if *e.Actual < -100 || *e.Actual > 1e8 || *e.Actual == 0 {
					return nil, platform.Bad("Enter a nonzero return or leave a flat result open.")
				}
				hit := (*e.Actual > 0) == (rows[q.Index].Direction == "Up")
				e.Correct = &hit
			}
			if e.Comparison != nil && (*e.Comparison < -100 || *e.Comparison > 1e8 || e.Actual == nil) {
				return nil, platform.Bad("Enter valid actual and benchmark returns")
			}
			rows[q.Index].Actual = e.Actual
			rows[q.Index].Comparison = e.Comparison
			rows[q.Index].ResolvedAt = time.Now().UTC().Format(time.RFC3339)
			rows[q.Index].Correct = e.Correct
			rows[q.Index].Review = e.Review
		default:
			return nil, platform.Bad("Choose a journal action")
		}
		record, err = a.Save(record, rows)
		if err != nil {
			return nil, err
		}
	}
	return platform.Fields{"items": rows, "version": record.Version, "summary": DecisionStats(rows)}, nil
}

func DecisionStats(rows []MarketDecision) []string {
	type group struct {
		total, correct, confidence, compared int
		excess                               float64
	}
	groups := map[string]*group{}
	for _, d := range rows {
		if d.Correct == nil {
			continue
		}
		model := strings.TrimSpace(d.Approach)
		if model == "" {
			model = "Unclassified"
		}
		lower := min(90, d.Confidence/10*10)
		upper := lower + 9
		if lower == 90 {
			upper = 100
		}
		for _, key := range []string{"Method · " + model, fmt.Sprintf("Confidence · %02d–%d%%", lower, upper)} {
			if groups[key] == nil {
				groups[key] = &group{}
			}
			x := groups[key]
			x.total++
			x.confidence += d.Confidence
			if *d.Correct {
				x.correct++
			}
			if d.Actual != nil && d.Comparison != nil {
				x.compared++
				x.excess += *d.Actual - *d.Comparison
			}
		}
	}
	lines := []string{}
	for label, x := range groups {
		text := fmt.Sprintf("%s · %d/%d correct (%.1f%%) · %.1f%% mean confidence", label, x.correct, x.total, 100*float64(x.correct)/float64(x.total), float64(x.confidence)/float64(x.total))
		if x.compared > 0 {
			text += fmt.Sprintf(" · %+.2f pp vs benchmark (%d)", x.excess/float64(x.compared), x.compared)
		}
		lines = append(lines, text)
	}
	sort.Strings(lines)
	return lines
}
