package fixtures

import (
	"archive/zip"
	"bytes"
	"hash/crc32"
	"testing"
)

func FinanceTestTemplate(t *testing.T) []byte {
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
