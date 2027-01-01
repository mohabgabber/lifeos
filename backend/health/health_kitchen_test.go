package health

import (
	"context"
	healthmodel "lifeos/backend/health/model"
	healthservice "lifeos/backend/health/service"
	"strings"
	"testing"
	"time"
)

func TestKitchenProductsAreExact(t *testing.T) {
	if !healthmodel.ValidKitchenCode("4006381333931") || !healthmodel.ValidKitchenCode("036000291452") || healthmodel.ValidKitchenCode("4006381333932") || healthmodel.ValidKitchenCode("036001") {
		t.Fatal("invalid GTIN handling")
	}
	original := healthmodel.LiveCatalog.Load()
	t.Cleanup(func() { healthmodel.LiveCatalog.Store(original) })
	var products []healthmodel.FoodPart
	for _, tc := range []struct{ code, brand, variant, size string }{
		{"4006381333931", "Monster", "Original", "500 ml"},
		{"036000291452", "Monster", "Ultra", "500 ml"},
		{"96385074", "Doritos", "Tangy Cheese", "180 g"},
	} {
		p, ok := (healthmodel.ProductRow{Code: tc.code, Brands: tc.brand, Name: tc.variant, Quantity: tc.size, Nutrition: map[string]any{"energy-kcal_100g": 12.0, "proteins_100g": 0.0, "carbohydrates_100g": 3.0, "fat_100g": 0.0, "fiber_100g": 0.0}}).Label("fixture")
		if !ok {
			t.Fatal(tc)
		}
		products = append(products, p)
	}
	healthmodel.LiveCatalog.Store(healthmodel.MergeLabels(products))
	for _, product := range products {
		response, err := healthservice.KitchenBarcode(context.Background(), strings.TrimPrefix(product.ID, "off-"), false)
		if err != nil {
			t.Fatal(err)
		}
		got := response["product"].(healthmodel.FoodPart)
		if got.Variant != product.Variant || got.Brand != product.Brand || (got.Brand == "Monster" && (got.ML != 500 || got.Grams != 0)) || (got.Brand == "Doritos" && (got.Grams != 180 || got.ML != 0)) {
			t.Fatal(got)
		}
		if _, reported := got.Minerals["caffeine"]; reported {
			t.Fatal("missing caffeine reported as zero")
		}
		if fiber, reported := got.Minerals["fiber"]; !reported || fiber != 0 {
			t.Fatal("lost zero value")
		}
	}
	if res, err := healthservice.KitchenBarcode(context.Background(), "0000000000000", false); err != nil || res["missing"] != true {
		t.Fatal(res, err)
	}
}

func TestKitchenRecipeMetadata(t *testing.T) {
	text := `<html><script type="application/ld+json">{"@graph":[{"@type":"NewsArticle","name":"Wrong"},{"@type":["Thing","Recipe"],"name":"Bowl","recipeYield":"2 servings","recipeIngredient":["100 g cooked rice","100 g tomato"],"recipeInstructions":[{"@type":"HowToSection","itemListElement":[{"text":"Chop."},{"text":"Stir."}]}]}]}</script></html>`
	got := healthmodel.ReadRecipe(strings.NewReader(text))
	if got["name"] != "Bowl" || got["method"] != "Chop.\nStir." || len(got["ingredients"].([]string)) != 2 {
		t.Fatal(got)
	}
	if healthmodel.ReadRecipe(strings.NewReader("<script>alert('hello')</script>")) != nil {
		t.Fatal("accepted plain script")
	}
	for _, link := range []string{"file:///recipe", "http://example.com/recipe", "https://user:pw@a.b/"} {
		if _, err := healthservice.ImportRecipe(context.Background(), link); err == nil {
			t.Fatal("accepted malformed link")
		}
	}
}

func TestKitchenNutritionUsesFraction(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	entry := healthmodel.HealthEntry{Type: "meal", At: at, Zone: "UTC", Servings: .25, Kitchen: &healthmodel.KitchenInfo{Kind: "portion", Ref: "batch"}, Meal: []healthmodel.FoodPart{{Name: "Rice", Source: "Label", Kcal: 100, Grams: 800, Minerals: map[string]float64{"fiber": 3}}}}
	if err := entry.Validate(); err != nil {
		t.Fatal(err)
	}
	totals := healthmodel.HealthDays([]healthmodel.HealthRow{{ID: "meal", Entry: entry}}, at, 1)[0].Values
	if totals["kcal"] != 200 || totals["fiber g"] != 6 {
		t.Fatal(totals)
	}
	entry.Type = "pantry"
	if entry.Validate() == nil {
		t.Fatal("intake stored as pantry action")
	}
	entry.Kitchen.Kind = "batch"
	if err := entry.Validate(); err != nil {
		t.Fatal(err)
	}
	entry.Kitchen.Kind = "share"
	entry.Meal = nil
	if err := entry.Validate(); err != nil {
		t.Fatal(err)
	}
}
