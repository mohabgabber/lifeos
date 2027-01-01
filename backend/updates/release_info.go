package updates

import (
	"encoding/json"
	"io"
	"lifeos/backend/internal/platform"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

var windowsVersion = regexp.MustCompile(`^[0-9]{1,5}\.[0-9]{1,3}\.[0-9]{1,3}$`)

// Follow the activated Windows manifest. Old installations predate signed
// manifests. Never substitute an older binary for a newly advertised hash.
func WindowsInstaller(s *platform.Server, w http.ResponseWriter, r *http.Request) {
	name := "LifeOS-1.63.0-Setup-x64.exe"
	manifest, err := os.Open(filepath.Join(s.Releases, "windows.json"))
	if err == nil {
		defer manifest.Close()
		var data struct {
			VersionName string
			SizeBytes   int64
		}
		if json.NewDecoder(io.LimitReader(manifest, 64<<10)).Decode(&data) != nil || !windowsVersion.MatchString(data.VersionName) || data.SizeBytes <= 0 {
			platform.Fail(w, platform.Missing)
			return
		}
		name = "LifeOS-" + data.VersionName + "-Setup-x64.exe"
		file, e := os.Stat(filepath.Join(s.Releases, name))
		if e != nil || !file.Mode().IsRegular() || file.Size() != data.SizeBytes {
			platform.Fail(w, platform.Missing)
			return
		}
	} else if !os.IsNotExist(err) {
		platform.Fail(w, platform.Missing)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeFile(&ReleaseWriter{ResponseWriter: w}, r, filepath.Join(s.Releases, name))
}

// Large installers can exceed the normal HTTP request deadline. Keep the idle
// timeout for a stalled client and renew it as the transfer progresses.
type ReleaseWriter struct {
	http.ResponseWriter
	Renew time.Time `json:"-"`
}

func (w *ReleaseWriter) Write(p []byte) (int, error) {
	now := time.Now()
	if !now.Before(w.Renew) {
		_ = http.NewResponseController(w.ResponseWriter).SetWriteDeadline(now.Add(90 * time.Second))
		w.Renew = now.Add(10 * time.Second)
	}
	return w.ResponseWriter.Write(p)
}
