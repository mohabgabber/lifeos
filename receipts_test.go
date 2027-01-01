package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestReceiptFields(t *testing.T) {
	for _, raw := range []string{
		"Corner Market\n2026/12/12\nTea 10.20\nBread 3.80\nSub total 14.00\nDiscount -2.00\nVAT 14% 1.68\nTip 1.32\nAmount due\nEGP 15.00",
		"سوق اليوم\n١٢-١٢-٢٠٢٦\nشاي ١٠٫٢٠\n٣٫٨٠ خبز\nالمجموع الفرعي ١٤٫٠٠\nالخصم ٢٫٠٠\nضريبة ١٫٦٨\nإكرامية ١٫٣٢\nالإجمالي ١٥٫٠٠ ج.م",
	} {
		out := extract(raw)
		if out.Confidence != "high" || out.Amount != "15.00" || out.Total != out.Amount || out.ComputedTotal != out.Total || out.ItemSum != "14.00" || out.Date != "2026-12-12" || out.Currency != "EGP" || len(out.Items) != 2 || out.Mismatch || len(out.Missing) != 0 || out.Text != raw {
			t.Fatalf("unexpected receipt %+v", out)
		}
	}
	badTotal := extract("Market\nTea KWD 1.239\nSubtotal 1.230\nTotal 1.231")
	if !badTotal.Mismatch || len(badTotal.Warnings) != 2 || badTotal.Confidence != "low" || badTotal.ComputedTotal != "1.230" || badTotal.ItemSum != "1.239" {
		t.Fatal(badTotal)
	}
	for _, line := range []string{"EGP -2", "EGP 1.23456", "JPY 1.25", "EGP 0", "EGP 2.309"} {
		if got := extract("Total " + line); got.Amount != "" {
			t.Fatal(line, got)
		}
	}
	if partial := extract("Market\nSubtotal USD 11.00"); partial.Total != "" || partial.ComputedTotal != "11.00" || partial.Confidence != "low" || len(partial.Missing) != 2 {
		t.Fatal(partial)
	}
	if multi := extract("USD 12.00\nTotal EGP 600"); multi.Currency != "" || len(multi.Warnings) == 0 {
		t.Fatal(multi)
	}
}

func TestReceiptReviewPrecision(t *testing.T) {
	in := receiptInput{receiptFields: receiptFields{Currency: "KWD", Total: "1.125", Items: []receiptItem{{"Juice", "1.120"}, {"Paper", "0.005"}}}}
	if review, err := validateReview(in); err != nil || review.ItemSum != "1.125" || review.Mismatch {
		t.Fatal(review, err)
	}
	for _, test := range []receiptFields{
		{Currency: "KWD", Total: "1.0001"}, {Currency: "JPY", Total: "1.5"}, {Currency: "EGP", Total: "0"},
		{Currency: "EGP", Total: "2.00", Date: "2026-02-29"}, {Currency: "EGP", Total: "2.00", Discount: "-1"},
		{Currency: "USD", Total: "2", Items: []receiptItem{{"", "1"}}}, {Currency: "USD", Total: "1", Items: []receiptItem{{"X", "1e1"}}},
		{Currency: "USD", Total: "2", Items: make([]receiptItem, 201)}, {Currency: "USD", Total: "1", Tax: "NaN"},
	} {
		if _, err := validateReview(receiptInput{receiptFields: test, ConfirmMismatch: true}); err == nil {
			t.Fatal(test)
		}
	}
}

func mockReceiptImage(t *testing.T) []byte {
	t.Helper()
	m := image.NewGray(image.Rect(0, 0, 6, 4))
	for i := range m.Pix {
		m.Pix[i] = byte(10 * i)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, m); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestReceiptImageEdits(t *testing.T) {
	data := mockReceiptImage(t)
	before := bytes.Clone(data)
	rotate := url.Values{"rotate": {"90"}, "crop": {`{"x":25,"y":0,"width":50,"height":50}`}}
	cropped, err := scanImage(t.Context(), data, rotate)
	if err != nil {
		t.Fatal(err)
	}
	result, err := png.Decode(bytes.NewReader(cropped))
	if err != nil || result.Bounds().Dx() != 2 || result.Bounds().Dy() != 3 || color.GrayModel.Convert(result.At(0, 0)).(color.Gray).Y != 120 || color.GrayModel.Convert(result.At(1, 2)).(color.Gray).Y != 80 {
		t.Fatal(result, err)
	}
	straightened, err := scanImage(t.Context(), data, url.Values{"straighten": {"15"}})
	if err != nil || bytes.Equal(data, straightened) || !bytes.Equal(data, before) {
		t.Fatalf("invalid scan derivative: %v", err)
	}
	for _, invalid := range []url.Values{
		{"rotate": {"45"}}, {"straighten": {"NaN"}}, {"straighten": {"16"}},
		{"crop": {`{"x":45,"width":75,"height":1}`}}, {"crop": {`{"width":10,"height":-2}`}}, {"crop": {`{}`}},
	} {
		if _, err := scanImage(t.Context(), data, invalid); err == nil {
			t.Fatal(invalid)
		}
	}
	jpeg := []byte("\xff\xd8\xff\xe1\x00\x22Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")
	if jpegOrientation(jpeg) != 6 {
		t.Fatal("missing EXIF rotation")
	}
	for i := range jpeg {
		if jpegOrientation(jpeg[:i]) != 1 {
			t.Fatal("used truncated EXIF", i)
		}
	}
}

func TestReceiptDocumentLifecycle(t *testing.T) {
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC, scanSlots: make(chan struct{}, 1)}
	api := s.handler()
	request := func(method, path, actor, kind string, data []byte) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://example.test/api/"+path, bytes.NewReader(data))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer "+actor)
		r.Header.Set("Content-Type", kind)
		r.Header.Set("Idempotency-Key", randomID())
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w
	}
	check := func(w *httptest.ResponseRecorder, code int) map[string]any {
		t.Helper()
		if w.Code != code {
			t.Fatalf("HTTP %d wanted %d: %.150s", w.Code, code, w.Body.String())
		}
		var result map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	submit := func(method, path, actor, body string, code int) map[string]any {
		t.Helper()
		return check(request(method, path, actor, "application/json", []byte(body)), code)
	}
	upload := func(path, actor string, data []byte, fields map[string]string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		form := multipart.NewWriter(&buf)
		for k, v := range fields {
			form.WriteField(k, v)
		}
		file, err := form.CreateFormFile("file", "scan.png")
		if err != nil {
			panic(err)
		}
		file.Write(data)
		form.Close()
		return request("POST", path, actor, form.FormDataContentType(), buf.Bytes())
	}
	raw := mockReceiptImage(t)
	hash := digest(string(raw))
	// Deterministically exercise the manual fallback on hosts with and
	// without an installed OCR engine.
	t.Setenv("PATH", t.TempDir())
	check(upload("documents", "", raw, nil), 401)
	check(upload("documents", "one", raw, map[string]string{"scan": "1", "rotate": "45"}), 400)
	options := map[string]string{"scan": "1", "rotate": "90", "straighten": "-3", "crop": `{"width":85,"height":90}`, "scanDevice": deviceID(digest("one")), "scanKey": randomID()}
	check(upload("documents", "two", raw, options), 409)
	first := check(upload("documents", "one", raw, options), 200)
	retry := check(upload("documents", "one", raw, options), 200)
	if retry["document"].(map[string]any)["id"] != first["document"].(map[string]any)["id"] || retry["duplicate"] != false {
		t.Fatal("retry duplicated scan")
	}
	options["rotate"] = "0"
	check(upload("documents", "one", raw, options), 409)
	options["rotate"] = "90"
	d := first["document"].(map[string]any)
	if d["sha256"] != hash || d["revision"] != float64(1) || first["duplicate"] != false || first["receipt"].(map[string]any)["confidence"] != "unavailable" {
		t.Fatal(first)
	}
	id := d["id"].(string)
	path := "documents/" + id
	download := func(suffix, owner string, code int, bytesWanted []byte) {
		t.Helper()
		w := request("GET", path+suffix, owner, "", nil)
		if w.Code != code {
			t.Fatal(w.Code, w.Body.String())
		}
		if code == 200 && (!bytes.Equal(w.Body.Bytes(), bytesWanted) || w.Header().Get("X-Content-SHA256") != digest(string(bytesWanted)) || w.Header().Get("Content-Digest") == "") {
			t.Fatal("stored bytes changed")
		}
	}
	download("", "one", 200, raw)
	download("", "two", 404, nil)
	if check(upload("documents", "two", raw, nil), 200)["duplicate"] != false || check(upload("documents", "one", raw, nil), 200)["duplicate"] != true {
		t.Fatal("wrong duplicate scope")
	}
	review := `{"sha256":"` + hash + `","revision":1,"date":"2026-02-01","merchant":"Shop","currency":"EGP","total":"12.00","tax":"2.00","items":[{"name":"Lunch","amount":"10.00"}]}`
	submit("PUT", path+"/review", "two", review, 404)
	mismatch := strings.Replace(review, `"12.00"`, `"12.01"`, 1)
	submit("PUT", path+"/review", "one", mismatch, 400)
	for range 2 {
		if got := submit("PUT", path+"/review", "one", review, 200); got["revision"] != float64(2) {
			t.Fatal(got)
		}
	}
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	check(upload("documents", "one", raw, options), 409)
	state := submit("GET", "state", "one", "", 200)
	var saved bool
	for _, entry := range state["documents"].([]any) {
		doc := entry.(map[string]any)
		if doc["id"] == id && doc["review"].(map[string]any)["total"] == "12.00" {
			saved = true
		}
	}
	if !saved {
		t.Fatal("review missing after migration")
	}
	confirmed := strings.Replace(mismatch, `"revision":1`, `"revision":2,"confirmMismatch":true`, 1)
	if got := submit("PUT", path+"/review", "one", confirmed, 200); got["review"].(map[string]any)["mismatch"] != true {
		t.Fatal(got)
	}
	submit("PUT", path+"/review", "one", review, 409)
	a := submit("POST", "records", "one", `{"kind":"account","subtype":"wallet","amount":"100","name":"Cash","visibility":"household"}`, 200)["id"].(string)
	expense := `{"kind":"expense","amount":"12.00","date":"2026-02-01","name":"Shop","visibility":"household","documentId":"` + id + `","accountId":"` + a + `"}`
	submit("POST", "records", "one", expense, 200)
	download("", "two", 200, raw)
	data := []byte("%PDF-1.4\n" + strings.Repeat(" ", 70000) + "\n%%EOF")
	fields := map[string]string{"sha256": hash, "revision": "3"}
	check(upload(path+"/replace", "two", data, fields), 404)
	check(upload(path+"/replace", "one", data, fields), 409)
	fields["confirmShared"] = "1"
	races := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { races <- upload(path+"/replace", "one", data, fields) }()
	}
	l, r := <-races, <-races
	if l.Code != 200 {
		l, r = r, l
	}
	replaced := check(l, 200)["document"].(map[string]any)
	check(r, 409)
	if replaced["revision"] != float64(4) || replaced["sha256"] != digest(string(data)) || replaced["review"] != nil {
		t.Fatal(replaced)
	}
	download("", "two", 200, data)
	download("?revision=3", "one", 200, raw)
	download("?revision=3", "two", 404, nil)
	submit("DELETE", path+"?revision=3", "one", "", 409)
	j := submit("POST", "v1/finance/transactions", "one", expense, 200)["id"].(string)
	fields["sha256"] = digest(string(data))
	fields["revision"] = strconv.Itoa(int(replaced["revision"].(float64)))
	for i := 0; i < 2; i++ {
		check(upload(path+"/replace", "one", raw, fields), 409)
		submit("PUT", path+"/review", "one", strings.ReplaceAll(strings.Replace(review, hash, fields["sha256"], 1), `"revision":1`, `"revision":4`), 409)
		submit("DELETE", path, "one", "", 409)
		if i == 0 {
			submit("POST", "v1/finance/transactions/"+j+"/reverse", "one", "{}", 200)
		}
	}
	download("", "one", 200, data)
}
