package main

import (
	"lifeos/internal/finance"
	"testing"
)

func TestStatementFlagsAndMerchantHistory(t *testing.T) {
	ledger := []finance.Record{
		{ID: "a", Name: "Bank", Kind: "account", Owner: "m", Visibility: "private", Currency: "EGP", Date: "2025-01-01", Amount: "1000"},
		{ID: "r", Owner: "m", Name: "Receipt", Kind: "expense", DocumentID: "doc", Shop: "Store", Category: "Food", AccountID: "a", Date: "2026-01-01", Currency: "EGP", Amount: "100"},
	}
	body := "Amount,Date,Description,Shop\n100,2026-01-01,Bank name,Shop\n2,2026-01-02,Transfer,Store\n6,2026-01-03,Dividend,Store\n20,2026-01-03,Lunch,Store\n"
	form := map[string]string{"mapping": `{"amount":"Amount","date":"Date","description":"Description","shop":"Shop"}`}
	_, p, err := importCSV(csvUpload(t, body, "a", "0", form), ledger, "m", "EGP", nil)
	if err != nil {
		t.Fatal(err)
	}
	preview := p.(csvPreview)
	for i, row := range preview.Rows {
		if i < 3 && row.Status != "review" {
			t.Fatal(row)
		}
	}
	form["sha256"], form["previewHash"] = preview.SHA256, preview.PreviewHash
	out, _, err := importCSV(csvUpload(t, body, "a", "1", form), ledger, "m", "EGP", nil)
	if err != nil || len(out) != 3 || out[2].Category != "Food" || out[2].Name != "Lunch" {
		t.Fatal(out, err)
	}
}

func TestStatementSelectionAndCreditGuard(t *testing.T) {
	ledger := []finance.Record{
		{ID: "a", Name: "Account", Kind: "account", Owner: "m", Visibility: "private", Currency: "EGP", Date: "2025-01-01", Amount: "1000"},
		{ID: "purchase", Owner: "m", Name: "Grocery", Kind: "expense", DocumentID: "receipt", Shop: "Corner", Category: "Food", AccountID: "a", Date: "2026-02-01", Currency: "EGP", Amount: "100"},
	}
	body := "Amount,Date,Description,Merchant\n-100,2026-02-03,Card charge,Shop\n40,2026-02-04,Reversed sale,Shop\n-7,2026-02-05,Morning,Corner\n-5,2026-02-06,Bread,Corner\n"
	opts := map[string]string{"mapping": `{"amount":"Amount","date":"Date","description":"Description","shop":"Merchant"}`, "debitSign": "negative"}
	before, value, e := importCSV(csvUpload(t, body, "a", "0", opts), ledger, "m", "EGP", nil)
	if e != nil || len(before) != len(ledger) {
		t.Fatal(before, e)
	}
	p := value.(csvPreview)
	if len(p.Rows) != 4 || p.Rows[0].Status != "review" || p.Rows[1].Status != "review" || !p.Rows[2].Suggested || p.Rows[2].Currency != "EGP" || p.Rows[2].Merchant != "Corner" {
		t.Fatal(p.Rows)
	}
	opts["previewHash"], opts["sha256"] = p.PreviewHash, p.SHA256
	for _, bad := range []string{`{"0":""}`, `{"1":""}`, `{"5":""}`, `{"3":"Dinner","4":""}`, `{}`} {
		opts["selected"] = bad
		out, _, e := importCSV(csvUpload(t, body, "a", "1", opts), ledger, "m", "EGP", nil)
		if e == nil || len(out) != len(ledger) {
			t.Fatal("noneligible selection", bad)
		}
	}
	opts["selected"] = `{"2":"Breakfast"}`
	out, _, e := importCSV(csvUpload(t, body, "a", "1", opts), ledger, "m", "EGP", nil)
	if e != nil || len(out) != 3 || out[2].Category != "Breakfast" || out[2].Shop != "Corner" {
		t.Fatal(out, e)
	}
}
func TestStatementAndSplitReceiptTotal(t *testing.T) {
	ledger := []finance.Record{{ID: "a", Name: "Bank", Kind: "account", Owner: "m", Visibility: "private", Currency: "EGP", Date: "2025-01-01", Amount: "1000"}}
	for i, v := range []string{"20.50", "3.50"} {
		ledger = append(ledger, finance.Record{ID: journalPartID("a51", i), Kind: "expense", JournalKind: "expense", Owner: "m", AccountID: "a", Name: "Food", Amount: v, Date: "2026-01-03", Currency: "EGP", DocumentID: "receipt"})
	}
	_, result, err := importCSV(csvUpload(t, "Amounts,Date,Description,Shop\n24,2026-01-01,Debit,Shop\n24,2026-01-06,Debit,Shop\n", "a", "0"), ledger, "m", "EGP", nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := result.(csvPreview).Rows
	if len(rows) != 2 || rows[0].Status != "review" || rows[1].Status != "valid" {
		t.Fatal(rows)
	}
}

func TestReceiptLabelsAndDateReview(t *testing.T) {
	d := extract("Merchant: Station 5\nCategory: Fuel\n02/04/2026\nDiesel 12.00\nTotal EGP 12.00")
	if d.Merchant != "Station 5" || d.Category != "Fuel" || len(d.Items) != 1 || len(d.Warnings) == 0 {
		t.Fatal(d)
	}
	d = extract("اسم المتجر: المحطة\nالتصنيف: وقود\n2026-02-01\nوقود 10.00\nالمجموع ج.م 10.00")
	if d.Category != "وقود" || d.Merchant != "المحطة" || d.Total != "10.00" {
		t.Fatal(d)
	}
}
