package finance

import (
	"bytes"
	"encoding/csv"
	financemodel "lifeos/backend/finance/model"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func csvUpload(t *testing.T, csvBody, accountID, confirm string, options ...map[string]string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.WriteField("accountId", accountID); err != nil {
		t.Fatal(err)
	}
	if err := form.WriteField("confirm", confirm); err != nil {
		t.Fatal(err)
	}
	for _, fields := range options {
		for key, value := range fields {
			if err := form.WriteField(key, value); err != nil {
				t.Fatal(err)
			}
		}
	}
	file, err := form.CreateFormFile("file", "ledger.csv")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = file.Write([]byte(csvBody)); err != nil {
		t.Fatal(err)
	}
	if err = form.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/import", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	return req
}

func TestCSVMappedPreviewAndChecksums(t *testing.T) {
	const header = "\ufeffValue,Day,Item,Store,Type,Detail,Currency,Kind,Tags\r\n"
	const line = "3.00,2026/3/1,Tea,Cafe,Food,Breakfast,EGP,expense,\"[\"\"morning\"\",\"\"سفر\"\"]\"\r\n"
	const body = header + line + line +
		"1,2026-03-01,Fee,Cafe,Bank,Fees,EGP,fee,\r\n" +
		"2,2026-03-01,Gift,Cafe,Bank,Gift,USD,expense,\r\n" +
		"3,2026-03-01,Odd,Cafe,Bank,Gift,EGP,expense,bad-tags\r\n"
	const mapping = `{"amount":"Value","date":"Day","description":"Item","shop":"Store","category":"Type","subcategory":"Detail"}`
	records := csvLedger()
	inspect := func(opts map[string]string) financemodel.CsvPreview {
		t.Helper()
		out, result, err := financemodel.ImportCSV(csvUpload(t, body, "local", "0", opts), records, "me", "EGP", nil)
		if err != nil || len(out) != len(records) {
			t.Fatal("preview changed records", out, err)
		}
		return result.(financemodel.CsvPreview)
	}
	scan := inspect(map[string]string{"inspect": "1"})
	if len(scan.Headers) != 9 || scan.Headers[0] != "Value" || scan.SHA256 != platform.Digest(body) || len(scan.Rows) != 0 {
		t.Fatal(scan)
	}
	preview := inspect(map[string]string{"mapping": mapping, "sha256": scan.SHA256})
	if len(preview.Rows) != 5 || len(preview.PreviewHash) != 64 || preview.Rows[0].Status != "valid" ||
		preview.Rows[0].Date != "2026-03-01" || preview.Rows[1].Status != "duplicate" {
		t.Fatal(preview)
	}
	for i, row := range preview.Rows[1:] {
		if row.Error == "" || (i > 0 && row.Status != "invalid") {
			t.Fatal(row)
		}
	}
	options := map[string]string{"mapping": mapping, "sha256": preview.SHA256, "previewHash": preview.PreviewHash}
	for _, req := range []*http.Request{
		csvUpload(t, body+"\n", "local", "1", options),
		csvUpload(t, body, "bank", "1", options),
		csvUpload(t, body, "local", "1", map[string]string{"mapping": mapping}),
		csvUpload(t, body, "local", "1", map[string]string{"mapping": mapping, "sha256": scan.SHA256, "previewHash": "stale"}),
		csvUpload(t, body, "local", "1", map[string]string{"mapping": strings.Replace(mapping, `,"shop":"Store"`, "", 1), "sha256": scan.SHA256, "previewHash": preview.PreviewHash}),
		csvUpload(t, body, "local", "1", map[string]string{"inspect": "1"}),
		csvUpload(t, body, "local", "0", map[string]string{"mapping": mapping}, map[string]string{"mapping": mapping}),
	} {
		out, _, err := financemodel.ImportCSV(req, records, "me", "EGP", nil)
		if err == nil || len(out) != len(records) {
			t.Fatal("accepted an unreviewed import", out, err)
		}
	}
	for _, invalid := range []string{
		"{}", "[", `{"amount":"Value","date":"Day"}`, strings.Replace(mapping, "Value", "Store", 1),
		strings.Replace(mapping, "Item", "Missing", 1), strings.Replace(mapping, "Item", "Currency", 1),
		strings.Replace(mapping, "description", "unknown", 1),
	} {
		if _, _, err := financemodel.ImportCSV(csvUpload(t, body, "local", "0", map[string]string{"mapping": invalid}), records, "me", "EGP", nil); err == nil {
			t.Fatalf("accepted invalid mapping %s", invalid)
		}
	}
	out, result, err := financemodel.ImportCSV(csvUpload(t, body, "local", "1", options), records, "me", "EGP", nil)
	if err != nil || len(out) != 4 || result.(financemodel.CsvPreview).Imported != 1 || out[3].Name != "Tea" ||
		out[3].Shop != "Cafe" || out[3].Category != "Food" || out[3].Subcategory != "Breakfast" ||
		len(out[3].Tags) != 2 || out[3].Tags[1] != "سفر" || out[3].Visibility != "private" {
		t.Fatal(out, result, err)
	}
	if again, _, err := financemodel.ImportCSV(csvUpload(t, body, "local", "1", options), out, "me", "EGP", nil); err == nil || len(again) != 4 {
		t.Fatal("stale duplicate decision accepted")
	}
	records[0].Archived = true
	if _, _, err := financemodel.ImportCSV(csvUpload(t, body, "local", "0", options), records, "me", "EGP", nil); err == nil {
		t.Fatal("accepted archived account")
	}
}

func TestCSVJournalKindsAndTags(t *testing.T) {
	records := append(csvLedger(),
		finance.Record{ID: "journal_abc.part2", Name: "Split", Kind: "expense", JournalKind: "expense", AccountID: "local", Owner: "me", Currency: "EGP", Amount: "2.50", Date: "2026-01-10", Category: "Food", Subcategory: "=1+1", Tags: []string{"one,two", "Arabic عربي"}},
		finance.Record{ID: "journal_move.fee", Name: "Fee", Kind: "expense", JournalKind: "fee", AccountID: "local", ToID: "bank", Owner: "me", Currency: "EGP", Amount: "1", Date: "2026-01-09"},
		finance.Record{ID: "journal_rebate", Name: "Rebate", Kind: "income", JournalKind: "refund", AccountID: "local", Owner: "me", Currency: "EGP", Amount: "2", Date: "2026-01-08"},
		finance.Record{ID: "journal_adjust", Name: "Correction", Kind: "expense", JournalKind: "adjustment", AccountID: "local", Owner: "me", Currency: "EGP", Amount: "3", Date: "2026-01-07"},
		finance.Record{ID: "journal_other", Name: "Transfer", Kind: "transfer", JournalKind: "transfer", AccountID: "local", ToID: "bank", Owner: "me", Currency: "EGP", Amount: "4", ToAmount: "0.08", Date: "2026-01-06"},
	)
	view := finance.Snapshot(records, "me", "mine", "EGP", nil)
	export := func(filter string) [][]string {
		t.Helper()
		w := httptest.NewRecorder()
		if err := financemodel.WriteCSV(w, httptest.NewRequest("GET", "/api/export?"+filter, nil), view); err != nil {
			t.Fatal(err)
		}
		fields, err := csv.NewReader(w.Body).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		return fields
	}
	rows := export("accountId=local")
	if len(rows) != 6 || rows[1][15] != "'=1+1" || rows[1][16] != `["one,two","Arabic عربي"]` || rows[1][18] != "abc" ||
		rows[2][5] != "fee" || rows[3][5] != "refund" || rows[4][5] != "adjustment" || rows[4][17] != "decrease" {
		t.Fatal(rows)
	}
	if rows = export("accountId=bank"); len(rows) != 2 || rows[1][5] != "transfer" {
		t.Fatal("destination must not incur a source fee", rows)
	}
	if rows = export("kind=refund"); len(rows) != 2 || rows[1][5] != "refund" {
		t.Fatal("filter on journal classification", rows)
	}
	if rows = export("q=%20ARABIC%20"); len(rows) != 2 || rows[1][18] != "abc" {
		t.Fatal("search missed an accessible tag", rows)
	}
	if rows = export("q=bank"); len(rows) != 2 || rows[1][5] != "transfer" {
		t.Fatal("search exposed a fee-only link", rows)
	}
	if rows = export("q=bank&kind=expense"); len(rows) != 1 {
		t.Fatal("search widened the selected scope", rows)
	}
}

func csvLedger() []finance.Record {
	return []finance.Record{
		{Kind: "account", ID: "local", Name: "@Cash", Subtype: "cash", Currency: "EGP", Owner: "me", Amount: "100", Visibility: "household"},
		{Kind: "account", ID: "bank", Name: "Bank", Subtype: "bank", Currency: "USD", Owner: "me", Amount: "500", Visibility: "private"},
		{Kind: "account", ID: "other", Name: "Their cash", Subtype: "cash", Currency: "EGP", Owner: "other", Amount: "300", Visibility: "household"},
	}
}

func TestCSVLegacyAndReconfirmation(t *testing.T) {
	raw, err := os.ReadFile("../../expenses.example.csv")
	if err != nil {
		t.Fatal(err)
	}
	records := csvLedger()
	submit := func(confirm string) financemodel.CsvPreview {
		t.Helper()
		out, result, err := financemodel.ImportCSV(csvUpload(t, string(raw), "local", confirm), records, "me", "EGP", nil)
		if err != nil {
			t.Fatal(err)
		}
		records = out
		return result.(financemodel.CsvPreview)
	}
	preview := submit("0")
	if preview.Imported != 0 || len(records) != 3 || len(preview.Rows) != 2 || preview.Rows[0].Date != "2026-01-10" || preview.Rows[0].Status != "valid" {
		t.Fatalf("bad preview %+v", preview)
	}
	committed := submit("1")
	if committed.Imported != 2 || len(records) != 5 || records[3].Shop != "Example Stationery" || records[3].Visibility != "private" || records[3].AccountID != "local" {
		t.Fatalf("bad commit %+v", committed)
	}
	records[3].Category = "Work"
	again := submit("1")
	if again.Imported != 0 || len(records) != 5 || again.Rows[0].Status != "duplicate" || again.Rows[1].Status != "duplicate" {
		t.Fatal("confirmation must recheck current ledger")
	}
	if got := finance.Snapshot(records, "me", "mine", "EGP", nil).Balances["local"]; got != "34.50" {
		t.Fatalf("account debited incorrectly: %s", got)
	}
	if visible := finance.Snapshot(records, "other", "mine", "EGP", nil); len(visible.Records) != 2 || visible.Values[records[3].ID] != "" {
		t.Fatal("imported private entry exposed")
	}
}

func TestCSVRowValidationAndDuplicates(t *testing.T) {
	body := "\ufeffAmounts,DATE,Description,Shop,Category,Kind,Currency\n" +
		"10.00,2026/1/02,\"Tea, sugar\",Café,Food,expense,EGP\n" +
		"10,2026-01-02,\" TEA, SUGAR \",CAFÉ,Reclassified,expense,EGP\n" +
		"10.005,2026-01-02,Invalid precision,,Food,expense,EGP\n" +
		"10,2026-01-02,Foreign,,Food,expense,USD\n" +
		"10,2026-01-02,Paycheck,,Salary,income,EGP\n" +
		"8,2026-02-29,Invalid date,,Food,expense,EGP\n" +
		"1.2e50,2026-01-02,Overflow,,Food,expense,EGP\n" +
		"1,2026-01-02,Short row\n"
	output, result, err := financemodel.ImportCSV(csvUpload(t, body, "local", "1"), csvLedger(), "me", "EGP", nil)
	if err != nil {
		t.Fatal(err)
	}
	preview := result.(financemodel.CsvPreview)
	if len(output) != 4 || preview.Imported != 1 || len(preview.Rows) != 8 || preview.Rows[1].Status != "duplicate" {
		t.Fatalf("unexpected rows: %+v", preview)
	}
	for _, row := range preview.Rows[2:] {
		if row.Status != "invalid" {
			t.Errorf("accepted row %+v", row)
		}
	}
}

func TestCSVRejectsMalformedOrUnauthorizedUploads(t *testing.T) {
	const header = "Amounts,Date,Description,Shop\n"
	const entry = "1,2026-01-02,Tea,Corner shop\n"
	for _, test := range []struct{ data, account, confirm string }{
		{header + entry, "other", "1"},
		{header + entry, "missing", "1"},
		{header + entry, "local", "yes"},
		{header, "local", "1"},
		{header + entry + "\"broken", "local", "1"},
		{header + entry + "\x00", "local", "1"},
		{header + entry + "\xff", "local", "1"},
		{"Date,date,Shop,Description,Amounts\n" + entry, "local", "1"},
		{"Date,Description,Shop\n" + entry, "local", "1"},
		{header + strings.Repeat(entry, 1001), "local", "1"},
		{header + strings.Repeat("a", 512*1024), "local", "1"},
	} {
		output, _, err := financemodel.ImportCSV(csvUpload(t, test.data, test.account, test.confirm), csvLedger(), "me", "EGP", nil)
		if err == nil || len(output) != 3 {
			t.Errorf("invalid import changed state, account %q length %d", test.account, len(test.data))
		}
	}
}

func TestCSVExportScopeFiltersAndSpreadsheetSafety(t *testing.T) {
	records := append(csvLedger(),
		finance.Record{ID: "pay", Name: "Salary", Kind: "income", AccountID: "local", Owner: "me", Currency: "EGP", Amount: "900", Date: "2026-01-01", Category: "Salary"},
		finance.Record{ID: "buy", Name: "=2+2", Shop: "+Cafe", Kind: "expense", AccountID: "local", Owner: "me", Currency: "EGP", Amount: "23.50", Date: "2026-01-10", Category: "Food", Note: "\t-123", Rail: "'Card"},
		finance.Record{ID: "fx", Name: "Sell USD", Kind: "transfer", AccountID: "bank", ToID: "local", Owner: "me", Currency: "USD", Amount: "5", ToAmount: "250", Date: "2026-01-11", Category: "Transfer"},
		finance.Record{ID: "unrelated", Name: "Secret", Kind: "expense", AccountID: "other", Owner: "other", Currency: "EGP", Amount: "1", Date: "2026-01-10", Category: "Food", Visibility: "private"},
	)
	view := finance.Snapshot(records, "me", "mine", "EGP", map[string]string{"USD": "50"})
	export := func(query string) (string, [][]string) {
		t.Helper()
		w := httptest.NewRecorder()
		if err := financemodel.WriteCSV(w, httptest.NewRequest(http.MethodGet, "/api/export?"+query, nil), view); err != nil {
			t.Fatal(err)
		}
		raw := w.Body.String()
		rows, err := csv.NewReader(strings.NewReader(raw)).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		return raw, rows
	}
	all, rows := export("")
	if len(rows) != 4 || strings.Contains(all, "Secret") || rows[1][9] != "250.00" || rows[1][10] != "EGP" || rows[1][11] != "250.00" || rows[1][12] != "EGP" {
		t.Fatalf("invalid transfer or scope: %v", rows)
	}
	filtered, rows := export("from=2026-01-10&to=2026-01-10&category=food")
	if len(rows) != 2 {
		t.Fatalf("expected one expense: %v", rows)
	}
	row := rows[1]
	if row[0] != "23.50" || row[2] != "'=2+2" || row[3] != "'+Cafe" || row[7] != "'@Cash" || row[13] != "''Card" || row[14] != "'\t-123" {
		t.Fatalf("unsafe spreadsheet field: %v", row)
	}
	_, result, err := financemodel.ImportCSV(csvUpload(t, filtered, "local", "1"), records, "me", "EGP", nil)
	if err != nil || result.(financemodel.CsvPreview).Rows[0].Status != "duplicate" {
		t.Fatalf("round-trip duplicated purchase: %v %v", result, err)
	}
	for _, filter := range []string{"from=2026-02-30", "from=2026-04-01&to=2026-03-01"} {
		if err := financemodel.WriteCSV(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/export?"+filter, nil), view); err == nil {
			t.Fatal("invalid date range accepted")
		}
	}
}
