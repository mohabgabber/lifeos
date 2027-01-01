package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"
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

func (s *server) releaseFiles(w http.ResponseWriter, r *http.Request) (*server, string) {
	values := r.URL.Query()["channel"]
	channel := "stable"
	if len(values) == 1 && values[0] == "beta" {
		channel = "beta"
	} else if len(values) > 1 || (len(values) == 1 && values[0] != "stable") {
		http.Error(w, "Invalid release channel", http.StatusBadRequest)
		return nil, ""
	}
	folder, err := releaseDirectory(s.releases, channel, revision)
	if err != nil {
		http.Error(w, "Release not available", http.StatusServiceUnavailable)
		return nil, ""
	}
	w.Header().Set("Cache-Control", "private, no-store")
	return &server{releases: folder, origin: s.origin, secure: s.secure}, channel
}

var windowsVersion = regexp.MustCompile(`^[0-9]{1,5}\.[0-9]{1,3}\.[0-9]{1,3}$`)

// Follow the activated Windows manifest. Old installations predate signed
// manifests. Never substitute an older binary for a newly advertised hash.
func (s *server) windowsInstaller(w http.ResponseWriter, r *http.Request) {
	name := "LifeOS-1.63.0-Setup-x64.exe"
	manifest, err := os.Open(filepath.Join(s.releases, "windows.json"))
	if err == nil {
		defer manifest.Close()
		var data struct {
			VersionName string
			SizeBytes   int64
		}
		if json.NewDecoder(io.LimitReader(manifest, 64<<10)).Decode(&data) != nil || !windowsVersion.MatchString(data.VersionName) || data.SizeBytes <= 0 {
			fail(w, missing)
			return
		}
		name = "LifeOS-" + data.VersionName + "-Setup-x64.exe"
		file, e := os.Stat(filepath.Join(s.releases, name))
		if e != nil || !file.Mode().IsRegular() || file.Size() != data.SizeBytes {
			fail(w, missing)
			return
		}
	} else if !os.IsNotExist(err) {
		fail(w, missing)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeFile(&releaseWriter{ResponseWriter: w}, r, filepath.Join(s.releases, name))
}

// Large installers can exceed the normal HTTP request deadline. Keep the idle
// timeout for a stalled client and renew it as the transfer progresses.
type releaseWriter struct {
	http.ResponseWriter
	renew time.Time
}

func (w *releaseWriter) Write(p []byte) (int, error) {
	now := time.Now()
	if !now.Before(w.renew) {
		_ = http.NewResponseController(w.ResponseWriter).SetWriteDeadline(now.Add(90 * time.Second))
		w.renew = now.Add(10 * time.Second)
	}
	return w.ResponseWriter.Write(p)
}

// Read the activated manifest, never the staged candidate. Keep its exact
// APK digest and version while a compatible server is being promoted.
func (s *server) releaseInfo(w http.ResponseWriter, channel string) {
	f, err := os.Open(filepath.Join(s.releases, "release.json"))
	if err != nil {
		fail(w, missing)
		return
	}
	defer f.Close()
	var m map[string]any
	d := json.NewDecoder(io.LimitReader(f, 64<<10))
	d.UseNumber()
	if err = d.Decode(&m); err != nil || m == nil {
		fail(w, problem{503, "Release metadata is unavailable"})
		return
	}
	if stat, err := os.Stat(filepath.Join(s.releases, "app.apk")); err == nil {
		m["sizeBytes"] = stat.Size()
	}
	if actual, ok := m["channel"]; (ok && actual != channel) || (!ok && channel != "stable") {
		fail(w, missing)
		return
	}
	m["channel"] = channel
	m["revision"] = revision
	m["minimumApi"] = 1
	m["maximumApi"] = 1
	m["minSdk"] = 30
	if s.officialAndroidSite() {
		// The official Android site serves releases signed by the original publisher.
		m["signingCertSha256"] = "fc8971ab2921e89ca2b78d02f38391c68218a9512ff23d9688182787783b7b2c"
	}
	if m["versionName"] == "1.2.0" {
		m["releaseNotes"] = "LifeOS Finance adds shared accounts, journal reversals, receipt review, investments, historical market charts and security controls."
	}
	if m["versionName"] == "1.3.0" || m["versionName"] == "1.3.1" {
		m["releaseNotes"] = "LifeOS adds Cinema, authenticator QR codes and updated profile photos. Android 1.3.1 adds the new LifeOS launcher icon."
	}
	includeReleaseNotes(m)
	sendJSON(w, http.StatusOK, m)
}
