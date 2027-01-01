package finance

import (
	financemodel "lifeos/backend/finance/model"
	"testing"
)

func TestReceiptOCRReviewCues(t *testing.T) {
	// Real Tesseract output from synthetic Arabic examples. A dropped
	// decimal point must prompt review, never a silent price correction.
	result := financemodel.Extract("سوق النيل\n2026-12-1\nقهوة 50.00\nحليب 30.00\nالمجموع الفرعي 80.00\nالخصم 5.00\nالضريبة 1050\nإكرامية 4.50\nالإجمالي ج.م 90.00")
	if result.Total != "90.00" || !result.Mismatch || result.Confidence != "low" || len(result.Items) != 2 || result.Currency != "EGP" {
		t.Fatal(result)
	}
	for _, raw := range []string{"\u200fالإجمالي ج.م ثثرء4\u200e", "TOTAL USD 12bad", "TOTAL EGP - 20", "TOTAL EGP 12e7", "TOTAL EGP .20"} {
		r := financemodel.Extract(raw)
		if r.Total != "" || r.Amount != "" || r.Confidence != "low" || len(r.Warnings) == 0 {
			t.Fatal(raw, r)
		}
	}
}
