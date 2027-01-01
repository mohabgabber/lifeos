package backend

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"lifeos/backend/extension"
	"lifeos/backend/internal/platform"
	"net/http"
	"strconv"
)

// Only public distribution metadata is available without a login.
func companionVersion(w http.ResponseWriter, r *http.Request) {
	var manifest struct {
		Version string `json:"version"`
	}
	raw, err := extension.Companion.ReadFile("daily/manifest.json")
	if err != nil || json.Unmarshal(raw, &manifest) != nil || manifest.Version == "" {
		platform.Fail(w, platform.Missing)
		return
	}
	data, err := dailyExtensionZip()
	if err != nil {
		platform.Fail(w, platform.Missing)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	platform.SendJSON(w, http.StatusOK, platform.Fields{"version": manifest.Version, "protocol": 2, "minimumProtocol": 1, "operations": platform.Fields{"upload": []int{1, 2}, "capture": []int{1, 2}, "dashboard": []int{2, 2}, "clock": []int{2, 2}, "limits": []int{2, 2}, "reminder": []int{2, 2}, "profile": []int{2, 2}}, "sha256": platform.Digest(string(data)), "size": len(data), "notes": "A redesigned popup with your account name, synced category settings and on-device page classification."})
}

func dailyExtensionZip() ([]byte, error) {
	var data bytes.Buffer
	w := zip.NewWriter(&data)
	for _, name := range []string{"manifest.json", "daily.js", "picker.html", "picker.js", "lifeos.png"} {
		b, err := extension.Companion.ReadFile("daily/" + name)
		if err != nil {
			return nil, err
		}
		if name == "picker.html" {
			b = withSourceNotice(b)
		}
		f, err := w.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err = f.Write(b); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return data.Bytes(), nil
}

func dailyExtension(s *platform.Server, w http.ResponseWriter, r *http.Request) {
	if !s.HasSession(r) {
		platform.Fail(w, platform.Unauthenticated)
		return
	}
	data, err := dailyExtensionZip()
	if err != nil {
		platform.Fail(w, platform.Missing)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="LifeOS-Browser.zip"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}
