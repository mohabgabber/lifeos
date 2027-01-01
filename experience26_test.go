package main

import (
	"strings"
	"testing"
	"time"
)

func TestHomePeriodAndTaskRelevance(t *testing.T) {
	for hour, expected := range map[int]string{0: "night", 4: "night", 5: "morning", 11: "morning", 12: "afternoon", 18: "evening", 22: "night"} {
		if briefingPeriod(hour) != expected {
			t.Errorf("At %d expected %s", hour, expected)
		}
	}
	const today = "2026-12-30"
	task := projectTask{Stage: "Ready", Due: "2027-04-21"}
	if briefRelevant(task, today, "morning") {
		t.Fatal("remote deadline in briefing")
	}
	task.Due = today
	if !briefRelevant(task, today, "morning") || briefRelevant(task, today, "evening") {
		t.Fatal("wrong phase")
	}
	task.Priority = "High"
	if !briefRelevant(task, today, "evening") || briefRelevant(task, today, "night") {
		t.Fatal("wrong quiet time")
	}
}
func TestProductLabelsAndMeasures(t *testing.T) {
	if len(packagedFoods()) < 300 {
		t.Fatal("Packaged products missing")
	}
	for _, q := range []string{"Monster Energy Ultra", "مونستر", "دوريتوس", "Doritos"} {
		if len(findFoods(q)) == 0 {
			t.Errorf("no match: %s", q)
		}
	}
	for _, p := range packagedFoods() {
		if !p.valid() {
			t.Fatalf("invalid product %v", p)
		}
	}
	v := labelFoods("Monster Energy Ultra 500ml")
	if len(v) < 2 || v[0].ML != 500 || v[0].Grams != 0 || !strings.Contains(strings.ToLower(v[0].Name), "ultra") {
		t.Fatalf("wrong volume or variant %v", v)
	}
	now := time.Now()
	rows := []healthRow{{Entry: healthEntry{Type: "weight", Value: 80, At: now.Add(-time.Hour)}}, {Entry: healthEntry{Type: "weight", Value: 75, At: now.Add(time.Hour)}}}
	data := bodySummary(rows, map[string]string{"weight": "84 kg", "height": "180,5 cm"}, time.Time{}, now)
	if data["height"] != 180.5 || data["weight"] != 80.0 {
		t.Fatalf("body summary %v", data)
	}
}
