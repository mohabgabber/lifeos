package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"hash/crc32"
	"io"
	"os"
	"testing"
)

func TestPackageAmbiguousNames(t *testing.T) {
	for _, input := range []string{
		`{"revision":1,"revision":2}`,
		`{"destination":{"app":"academy","App":"games"}}`,
		`{"records":[{"id":"first","id":"second"}]}`,
		`{"records":[{"id":"first","i\u0064":"second"}]}`,
		`{"records":[]} {"unrelated":true}`,
	} {
		if unambiguousManifest([]byte(input)) {
			t.Fatalf("ambiguous routing accepted %s", input)
		}
	}
	if !unambiguousManifest([]byte(`{"records":[{"id":"first"},{"id":"second"}]}`)) {
		t.Fatal("repeated names in distinct objects are valid")
	}
}

func TestAcademyCourseImportEnvelope(t *testing.T) {
	blob, err := os.ReadFile("contracts/course/example.lifeos-course")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = unpackCourse(blob, false); err != nil {
		t.Fatal("legacy course should still open", err)
	}
	if _, err = unpackCourse(blob, true); err == nil {
		t.Fatal("legacy course without a destination accepted as .lifeos")
	}
	archive, err := zip.NewReader(bytes.NewReader(blob), int64(len(blob)))
	if err != nil {
		t.Fatal(err)
	}
	original, err := archive.Open("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	defer original.Close()
	payload, err := io.ReadAll(original)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err = json.Unmarshal(payload, &m); err != nil {
		t.Fatal(err)
	}
	m["format"] = "lifeos"
	m["format_version"] = "2.0"
	makeCourse := func(module string) []byte {
		m["destination"] = map[string]string{"app": "academy", "module": module}
		data, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		var dst bytes.Buffer
		w := zip.NewWriter(&dst)
		file, e := w.CreateRaw(&zip.FileHeader{Name: "manifest.json", Method: zip.Store, CompressedSize64: uint64(len(data)), UncompressedSize64: uint64(len(data)), CRC32: crc32.ChecksumIEEE(data)})
		if e != nil {
			t.Fatal(e)
		}
		if _, e = file.Write(data); e != nil {
			t.Fatal(e)
		}
		for _, f := range archive.File {
			if f.Name != "manifest.json" {
				if e = w.Copy(f); e != nil {
					t.Fatal(e)
				}
			}
		}
		if e = w.Close(); e != nil {
			t.Fatal(e)
		}
		return dst.Bytes()
	}
	valid := makeCourse("course")
	if _, err = unpackCourse(valid, true); err != nil {
		t.Fatal("routed course rejected", err)
	}
	if _, err = unpackCourse(makeCourse("research"), true); err == nil {
		t.Fatal("course accepted in the wrong module")
	}
	valid[18] ^= 1
	if _, err = unpackCourse(valid, true); err == nil {
		t.Fatal("local and central manifest lengths disagree")
	}
}

func TestImportTemplateNeverPostsMoney(t *testing.T) {
	for _, kind := range []string{"expense", "income", "transfer", "credit", ""} {
		for _, amount := range []string{"0", "0.00", "1.234", "-1", "1e9", "1,200", "1234567890123", "2.5", "1", "0.01"} {
			item := financeTemplate{Name: "Groceries", Kind: kind, Amount: amount}
			want := (kind == "expense" || kind == "income") && (amount == "2.5" || amount == "1" || amount == "0.01")
			if item.valid() != want {
				t.Errorf("template %s %s", kind, amount)
			}
		}
	}
}
func TestRecordPackageDestinations(t *testing.T) {
	for app, want := range recordModules {
		manifest, err := json.Marshal(map[string]any{"format": "lifeos", "format_version": "2.0", "destination": map[string]string{"app": want[0], "module": want[1]}, "schema": "lifeos.records/1", "package_id": "family-pack", "revision": 1, "records": []any{map[string]any{"id": "item-001", "data": map[string]any{}}}})
		if err != nil {
			t.Fatal(err)
		}
		var dest bytes.Buffer
		z := zip.NewWriter(&dest)
		w, err := z.CreateRaw(&zip.FileHeader{Name: "manifest.json", Method: zip.Store, CompressedSize64: uint64(len(manifest)), UncompressedSize64: uint64(len(manifest)), CRC32: crc32.ChecksumIEEE(manifest)})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(manifest); err != nil {
			t.Fatal(err)
		}
		if err = z.Close(); err != nil {
			t.Fatal(err)
		}
		for target := range recordModules {
			_, err := readPackage(dest.Bytes(), target)
			if (err == nil) != (app == target) {
				t.Errorf("route %s -> %s: %v", app, target, err)
			}
		}
		if _, err = readPackage(dest.Bytes(), "notes"); err == nil {
			t.Fatal("Notes must stay on the client")
		}
	}
}

func financeTestTemplate(t *testing.T) []byte {
	t.Helper()
	data := []byte(`{"format":"lifeos","format_version":"2.0","destination":{"app":"finance","module":"templates"},"schema":"lifeos.records/1","package_id":"weekends","revision":1,"records":[{"id":"breakfast","data":{"name":"Breakfast","kind":"expense","amount":"10","category":"Food"}}]}`)
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	f, e := archive.CreateRaw(&zip.FileHeader{Name: "manifest.json", Method: zip.Store, CompressedSize64: uint64(len(data)), UncompressedSize64: uint64(len(data)), CRC32: crc32.ChecksumIEEE(data)})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.Write(data); e != nil {
		t.Fatal(e)
	}
	if e = archive.Close(); e != nil {
		t.Fatal(e)
	}
	return buf.Bytes()
}
