package workspace

import (
	healthmodel "lifeos/backend/health/model"
	"testing"
)

func TestHealthTargetsRequireExplicitRemoval(t *testing.T) {
	before := map[string]float64{"steps": 7000, "sleep": 8}
	merged, err := healthmodel.MergedHealthGoals(before, map[string]float64{"steps": 8000}, nil)
	if err != nil || merged["sleep"] != 8 || before["steps"] != 7000 {
		t.Fatalf("merge %v error %v", merged, err)
	}
	next, err := healthmodel.MergedHealthGoals(merged, nil, []string{"sleep"})
	if err != nil || len(next) != 1 || next["steps"] != 8000 || len(merged) != 2 {
		t.Fatal("explicit removal should retain previous revision")
	}
	if _, err := healthmodel.MergedHealthGoals(before, before, []string{"sleep"}); err == nil {
		t.Fatal("ambiguous deletion")
	}
}
