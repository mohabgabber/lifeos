package finance

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"lifeos/backend"
	financemodel "lifeos/backend/finance/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"mime/multipart"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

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
	cropped, err := financemodel.ScanImage(t.Context(), data, rotate)
	if err != nil {
		t.Fatal(err)
	}
	result, err := png.Decode(bytes.NewReader(cropped))
	if err != nil || result.Bounds().Dx() != 2 || result.Bounds().Dy() != 3 || color.GrayModel.Convert(result.At(0, 0)).(color.Gray).Y != 120 || color.GrayModel.Convert(result.At(1, 2)).(color.Gray).Y != 80 {
		t.Fatal(result, err)
	}
	straightened, err := financemodel.ScanImage(t.Context(), data, url.Values{"straighten": {"15"}})
	if err != nil || bytes.Equal(data, straightened) || !bytes.Equal(data, before) {
		t.Fatalf("invalid scan derivative: %v", err)
	}
	for _, invalid := range []url.Values{
		{"rotate": {"45"}}, {"straighten": {"NaN"}}, {"straighten": {"16"}},
		{"crop": {`{"x":45,"width":75,"height":1}`}}, {"crop": {`{"width":10,"height":-2}`}}, {"crop": {`{}`}},
	} {
		if _, err := financemodel.ScanImage(t.Context(), data, invalid); err == nil {
			t.Fatal(invalid)
		}
	}
	jpeg := []byte("\xff\xd8\xff\xe1\x00\x22Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")
	if financemodel.JpegOrientation(jpeg) != 6 {
		t.Fatal("missing EXIF rotation")
	}
	for i := range jpeg {
		if financemodel.JpegOrientation(jpeg[:i]) != 1 {
			t.Fatal("used truncated EXIF", i)
		}
	}
}

func TestReceiptDocumentLifecycle(t *testing.T) {
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC, ScanSlots: make(chan struct{}, 1)}
	api := backend.Handler(&s)
	request := func(method, path, actor, kind string, data []byte) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://example.test/api/"+path, bytes.NewReader(data))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer "+actor)
		r.Header.Set("Content-Type", kind)
		r.Header.Set("Idempotency-Key", platform.RandomID())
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
	hash := platform.Digest(string(raw))
	// Deterministically exercise the manual fallback on hosts with and
	// without an installed OCR engine.
	t.Setenv("PATH", t.TempDir())
	check(upload("documents", "", raw, nil), 401)
	check(upload("documents", "one", raw, map[string]string{"scan": "1", "rotate": "45"}), 400)
	options := map[string]string{"scan": "1", "rotate": "90", "straighten": "-3", "crop": `{"width":85,"height":90}`, "scanDevice": platform.DeviceID(platform.Digest("one")), "scanKey": platform.RandomID()}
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
		if code == 200 && (!bytes.Equal(w.Body.Bytes(), bytesWanted) || w.Header().Get("X-Content-SHA256") != platform.Digest(string(bytesWanted)) || w.Header().Get("Content-Digest") == "") {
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
	if err := backend.Migrate(db); err != nil {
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
	if replaced["revision"] != float64(4) || replaced["sha256"] != platform.Digest(string(data)) || replaced["review"] != nil {
		t.Fatal(replaced)
	}
	download("", "two", 200, data)
	download("?revision=3", "one", 200, raw)
	download("?revision=3", "two", 404, nil)
	submit("DELETE", path+"?revision=3", "one", "", 409)
	j := submit("POST", "v1/finance/transactions", "one", expense, 200)["id"].(string)
	fields["sha256"] = platform.Digest(string(data))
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
