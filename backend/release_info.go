package backend

import (
	"encoding/json"
	"io"
	identitymodel "lifeos/backend/identity/model"
	"lifeos/backend/internal/platform"
	updatespkg "lifeos/backend/updates"
	"net/http"
	"os"
	"path/filepath"
)

// Managed installations stage immutable Stable downloads beside the image.
// A rollback selects the previous image's clients. An explicit Beta pointer
// allows early client updates without switching the household's database.
func releaseDirectory(root, channel, commit string) (string, error) {
	if channel == "beta" {
		data, err := os.ReadFile(filepath.Join(root, "beta.current"))
		if os.IsNotExist(err) {
			return filepath.Join(root, "beta"), nil
		}
		if err != nil || !sourceCommitPattern.Match(data) {
			return "", os.ErrInvalid
		}
		return filepath.Join(root, "versions", string(data), "beta"), nil
	}
	if sourceCommitPattern.MatchString(commit) {
		path := filepath.Join(root, "versions", commit, "stable")
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			return path, nil
		} else if !os.IsNotExist(err) {
			return "", os.ErrInvalid
		}
	}
	// Keep operator-staged files usable on upgrades from earlier releases.
	return root, nil
}

func releaseFiles(s *platform.Server, w http.ResponseWriter, r *http.Request) (*platform.Server, string) {
	values := r.URL.Query()["channel"]
	channel := "stable"
	if len(values) == 1 && values[0] == "beta" {
		channel = "beta"
	} else if len(values) > 1 || (len(values) == 1 && values[0] != "stable") {
		http.Error(w, "Invalid release channel", http.StatusBadRequest)
		return nil, ""
	}
	folder, err := releaseDirectory(s.Releases, channel, revision)
	if err != nil {
		http.Error(w, "Release not available", http.StatusServiceUnavailable)
		return nil, ""
	}
	w.Header().Set("Cache-Control", "private, no-store")
	return &platform.Server{Releases: folder, Origin: s.Origin, Secure: s.Secure}, channel
}

// Read the activated manifest, never the staged candidate. Keep its exact
// APK digest and version while a compatible server is being promoted.
func releaseInfo(s *platform.Server, w http.ResponseWriter, channel string) {
	f, err := os.Open(filepath.Join(s.Releases, "release.json"))
	if err != nil {
		platform.Fail(w, platform.Missing)
		return
	}
	defer f.Close()
	var m map[string]any
	d := json.NewDecoder(io.LimitReader(f, 64<<10))
	d.UseNumber()
	if err = d.Decode(&m); err != nil || m == nil {
		platform.Fail(w, platform.Problem{Code: 503, Text: "Release metadata is unavailable"})
		return
	}
	if stat, err := os.Stat(filepath.Join(s.Releases, "app.apk")); err == nil {
		m["sizeBytes"] = stat.Size()
	}
	if actual, ok := m["channel"]; (ok && actual != channel) || (!ok && channel != "stable") {
		platform.Fail(w, platform.Missing)
		return
	}
	m["channel"] = channel
	m["revision"] = revision
	m["minimumApi"] = 1
	m["maximumApi"] = 1
	m["minSdk"] = 30
	if identitymodel.OfficialAndroidSite(s) {
		// The official Android site serves releases signed by the original publisher.
		m["signingCertSha256"] = "fc8971ab2921e89ca2b78d02f38391c68218a9512ff23d9688182787783b7b2c"
	}
	if m["versionName"] == "1.2.0" {
		m["releaseNotes"] = "LifeOS Finance adds shared accounts, journal reversals, receipt review, investments, historical market charts and security controls."
	}
	if m["versionName"] == "1.3.0" || m["versionName"] == "1.3.1" {
		m["releaseNotes"] = "LifeOS adds Cinema, authenticator QR codes and updated profile photos. Android 1.3.1 adds the new LifeOS launcher icon."
	}
	updatespkg.IncludeReleaseNotes(m)
	platform.SendJSON(w, http.StatusOK, m)
}
