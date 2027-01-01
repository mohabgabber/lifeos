package finance

import (
	financemodel "lifeos/backend/finance/model"
	"testing"
)

func TestReceiptLabelsAndDateReview(t *testing.T) {
	d := financemodel.Extract("Merchant: Station 5\nCategory: Fuel\n02/04/2026\nDiesel 12.00\nTotal EGP 12.00")
	if d.Merchant != "Station 5" || d.Category != "Fuel" || len(d.Items) != 1 || len(d.Warnings) == 0 {
		t.Fatal(d)
	}
	d = financemodel.Extract("اسم المتجر: المحطة\nالتصنيف: وقود\n2026-02-01\nوقود 10.00\nالمجموع ج.م 10.00")
	if d.Category != "وقود" || d.Merchant != "المحطة" || d.Total != "10.00" {
		t.Fatal(d)
	}
}
