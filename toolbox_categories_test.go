package main

import "testing"

func TestToolboxCategories(t *testing.T) {
	seen := map[string]bool{}
	for _, item := range tbTools {
		if item.Group == "" || seen[item.Key] {
			t.Fatalf("invalid category or duplicate %q", item.Key)
		}
		seen[item.Key] = true
	}
	for key, category := range map[string]string{
		"document": "Documents", "doc_text": "Documents", "image_pdf": "PDFs", "merge": "PDFs", "preview": "PDFs",
		"ocr": "Scans & OCR", "movie": "Audio & video", "scan": "QR codes", "qr": "QR codes",
	} {
		if got := tbFind(key).Group; got != category {
			t.Fatalf("%s: %q instead of %q", key, got, category)
		}
	}
}
