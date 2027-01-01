package workspace

import (
	healthmodel "lifeos/backend/health/model"
	"testing"
)

func TestPackagedDrinkLabels(t *testing.T) {
	for _, tc := range []struct {
		label, id string
		grams     float64
	}{
		{"PEPSI 320ml", "174852", 320}, {"Pepsi MAX 33 cl", "175099", 330}, {"بيبسي زيرو ٣٥٥ مل", "175099", 355}, {"Coca-Cola 250 ML", "174852", 250}, {"Pepsi 9000ml", "174852", 330},
	} {
		p := healthmodel.LabelFoods(tc.label)
		if len(p) != 2 || p[0].ID != tc.id || p[1].ID == tc.id || p[0].ML != tc.grams || p[1].ML != tc.grams || !p[0].Valid() || !p[1].Valid() {
			t.Fatalf("%s returned %#v", tc.label, p)
		}
		if (p[0].Kcal > p[1].Kcal) != (tc.id == "174852") {
			t.Fatal("variant mismatch")
		}
	}
	if len(healthmodel.LabelFoods("")) != 0 {
		t.Fatal("empty label suggested foods")
	}
	for _, q := range []string{"Pepsi", "بيبسي", "Pepsi zero"} {
		if len(healthmodel.FindFoods(q)) == 0 {
			t.Fatal(q)
		}
	}
}
