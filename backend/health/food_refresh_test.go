package health

import (
	healthmodel "lifeos/backend/health/model"
	"testing"
)

func TestCatalogKeepsLabelBasis(t *testing.T) {
	r := healthmodel.ProductRow{Code: "1234567890123", Name: "Example", Quantity: "0,5 L", Nutrition: map[string]any{"energy-kcal_100g": 40.0, "proteins_100g": 0.0, "fat_100g": 0.0, "carbohydrates_100g": 10.0, "caffeine_100g": 0.032}}
	p, ok := r.Label("Egypt")
	if !ok || p.ML != 500 || p.Grams != 0 || p.Minerals["caffeine"] != 32 {
		t.Fatal(p)
	}
	p.ML = 250
	if healthmodel.MergeLabels([]healthmodel.FoodPart{p}).Codes[p.ID].ML != 250 {
		t.Fatal("catalog lookup lost volume")
	}
	r.Quantity = "4 x 250 ml"
	if _, ok = r.Label("Egypt"); ok {
		t.Fatal("ambiguous multipack")
	}
	r.Quantity = "500 ml"
	delete(r.Nutrition, "fat_100g")
	if _, ok = r.Label("Egypt"); ok {
		t.Fatal("unknown nutrients cannot be zeroed")
	}
}
