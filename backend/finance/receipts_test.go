package finance

import (
	financemodel "lifeos/backend/finance/model"
	"testing"
)

func TestReceiptFields(t *testing.T) {
	for _, raw := range []string{
		"Corner Market\n2026/12/12\nTea 10.20\nBread 3.80\nSub total 14.00\nDiscount -2.00\nVAT 14% 1.68\nTip 1.32\nAmount due\nEGP 15.00",
		"سوق اليوم\n١٢-١٢-٢٠٢٦\nشاي ١٠٫٢٠\n٣٫٨٠ خبز\nالمجموع الفرعي ١٤٫٠٠\nالخصم ٢٫٠٠\nضريبة ١٫٦٨\nإكرامية ١٫٣٢\nالإجمالي ١٥٫٠٠ ج.م",
	} {
		out := financemodel.Extract(raw)
		if out.Confidence != "high" || out.Amount != "15.00" || out.Total != out.Amount || out.ComputedTotal != out.Total || out.ItemSum != "14.00" || out.Date != "2026-12-12" || out.Currency != "EGP" || len(out.Items) != 2 || out.Mismatch || len(out.Missing) != 0 || out.Text != raw {
			t.Fatalf("unexpected receipt %+v", out)
		}
	}
	badTotal := financemodel.Extract("Market\nTea KWD 1.239\nSubtotal 1.230\nTotal 1.231")
	if !badTotal.Mismatch || len(badTotal.Warnings) != 2 || badTotal.Confidence != "low" || badTotal.ComputedTotal != "1.230" || badTotal.ItemSum != "1.239" {
		t.Fatal(badTotal)
	}
	for _, line := range []string{"EGP -2", "EGP 1.23456", "JPY 1.25", "EGP 0", "EGP 2.309"} {
		if got := financemodel.Extract("Total " + line); got.Amount != "" {
			t.Fatal(line, got)
		}
	}
	if partial := financemodel.Extract("Market\nSubtotal USD 11.00"); partial.Total != "" || partial.ComputedTotal != "11.00" || partial.Confidence != "low" || len(partial.Missing) != 2 {
		t.Fatal(partial)
	}
	if multi := financemodel.Extract("USD 12.00\nTotal EGP 600"); multi.Currency != "" || len(multi.Warnings) == 0 {
		t.Fatal(multi)
	}
}

func TestReceiptReviewPrecision(t *testing.T) {
	in := financemodel.ReceiptInput{ReceiptFields: financemodel.ReceiptFields{Currency: "KWD", Total: "1.125", Items: []financemodel.ReceiptItem{{Name: "Juice", Amount: "1.120"}, {Name: "Paper", Amount: "0.005"}}}}
	if review, err := financemodel.ValidateReview(in); err != nil || review.ItemSum != "1.125" || review.Mismatch {
		t.Fatal(review, err)
	}
	for _, test := range []financemodel.ReceiptFields{
		{Currency: "KWD", Total: "1.0001"}, {Currency: "JPY", Total: "1.5"}, {Currency: "EGP", Total: "0"},
		{Currency: "EGP", Total: "2.00", Date: "2026-02-29"}, {Currency: "EGP", Total: "2.00", Discount: "-1"},
		{Currency: "USD", Total: "2", Items: []financemodel.ReceiptItem{{Name: "", Amount: "1"}}}, {Currency: "USD", Total: "1", Items: []financemodel.ReceiptItem{{Name: "X", Amount: "1e1"}}},
		{Currency: "USD", Total: "2", Items: make([]financemodel.ReceiptItem, 201)}, {Currency: "USD", Total: "1", Tax: "NaN"},
	} {
		if _, err := financemodel.ValidateReview(financemodel.ReceiptInput{ReceiptFields: test, ConfirmMismatch: true}); err == nil {
			t.Fatal(test)
		}
	}
}
