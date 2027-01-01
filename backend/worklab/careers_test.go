package worklab

import (
	"encoding/json"
	"lifeos/backend/careers_data"
	"lifeos/backend/narration"
	worklabmodel "lifeos/backend/worklab/model"
	"strings"
	"testing"
	"time"
)

func TestCareerProgression(t *testing.T) {
	p := NewCareerProfile()
	when := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	lessons := worklabmodel.CareerLessons()
	if len(lessons) != 36 {
		t.Fatal(len(lessons))
	}
	hire := worklabmodel.CareerInput{Track: "quant", Employer: "Aster Peak", Salary: 90000}
	if p.Configure(hire) == nil {
		t.Fatal("early placement")
	}
	if _, err := p.grade(worklabmodel.CareerInput{ID: "q18", Answers: []int{1, 2, 3}}, when); err == nil {
		t.Fatal("early promotion")
	}
	seen := map[string]bool{}
	for _, l := range lessons {
		if seen[l.ID] || len(l.Questions) < 3 || len(l.Lesson) < 300 || l.Skill == "" || l.Assignment == "" {
			t.Fatalf("incomplete assignment %s", l.ID)
		}
		seen[l.ID] = true
		in := worklabmodel.CareerInput{ID: l.ID, Note: "I checked all calculations."}
		for _, q := range l.Questions {
			if q.Answer < 0 || q.Answer >= len(q.Options) || q.Hint == "" || q.Explanation == "" {
				t.Fatalf("incomplete review %s", l.ID)
			}
			in.Answers = append(in.Answers, q.Answer)
		}
		in.Answers[0] = (in.Answers[0] + 1) % len(l.Questions[0].Options)
		r, err := p.grade(in, when)
		if err != nil || r["passed"] != false || p.Mistakes[l.ID] != 1 || p.Done[l.ID] != 0 || len(p.Wrong[l.ID]) != 1 {
			t.Fatalf("revision %s %v %v", l.ID, r, err)
		}
		in.Answers[0] = l.Questions[0].Answer
		in.Assisted = l.Stage == 0
		r, err = p.grade(in, when)
		if err != nil || r["passed"] != true || r["xp"] == 0 || len(p.Wrong[l.ID]) > 0 || in.Assisted && p.Done[l.ID] != 75 {
			t.Fatalf("pass %s %v %v", l.ID, r, err)
		}
		in.Note = "A second thought."
		r, err = p.grade(in, when.Add(2*time.Hour))
		if err != nil || r["xp"] != 0 || p.Notes[l.ID] == in.Note {
			t.Fatalf("replay %s", l.ID)
		}
	}
	if p.Configure(hire) != nil || p.Salary["quant"] != 90000 {
		t.Fatal("placement")
	}
	hire.Salary = 120000
	if p.Configure(hire) == nil {
		t.Fatal("out of band")
	}
	for _, note := range []string{"", strings.Repeat("x", 6001)} {
		if _, err := p.grade(worklabmodel.CareerInput{ID: "q01", Note: note, Answers: []int{0, 0, 0}}, when); err == nil {
			t.Fatal("bad work note")
		}
	}
}

func TestCareerDataset(t *testing.T) {
	var series []struct {
		Date                                string
		Value, GBP, CHF, JPY, AUD, CAD, SEK float64
	}
	if err := json.Unmarshal(careerdata.ECBRates, &series); err != nil {
		t.Fatal(err)
	}
	if len(series) != 6913 || series[0].Date != "1999-01-04" || series[len(series)-1].Date != "2025-12-31" {
		t.Fatal("archive changed")
	}
	last := ""
	for _, r := range series {
		if last >= r.Date || r.Value <= 0 || r.GBP <= 0 || r.CHF <= 0 || r.JPY <= 0 || r.AUD <= 0 || r.CAD <= 0 || r.SEK <= 0 {
			t.Fatal(r)
		}
		if r.Date == "2024-01-02" && r.Value != 1.0956 {
			t.Fatal(r)
		}
		last = r.Date
	}
}

func TestPiperPassage(t *testing.T) {
	in := narration.ListenInput{App: "learning", Voice: "ljspeech", Text: "A short passage."}
	if !in.Valid() {
		t.Fatal("Piper not accepted")
	}
	in.Voice = "instant"
	if in.Valid() {
		t.Fatal("device-only voice accepted by server")
	}
}
