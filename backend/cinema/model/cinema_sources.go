package model

import (
	"encoding/json"
	"io/fs"
	"lifeos/backend/internal/platform"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// Only an explicit operator mapping can introduce a mounted root or origin.
// Paths and URLs stay inside the authenticated request body, never job logs.
type CinemaSource struct {
	Selected map[string]int64 `json:"-"`
	Name     string           `json:"name"`
	Member   string           `json:"member"`
	Mount    string           `json:"mount"`
	Host     string           `json:"host"`
}

type CinemaCandidate struct {
	Path        string `json:"path"`
	Title       string `json:"title"`
	Size        int64  `json:"size"`
	Fingerprint string `json:"fingerprint"`
	Existing    bool   `json:"existing"`
}

var CinemaImportSlots = make(chan struct{}, 2)

func PermittedSources(a CinemaActor) []CinemaSource {
	var cfg []CinemaSource
	if a.Restricted || json.Unmarshal([]byte(os.Getenv("LIFEOS_CINEMA_SOURCES")), &cfg) != nil {
		return nil
	}
	var result []CinemaSource
	for _, src := range cfg {
		if src.Member != a.ID && !(a.Role == "owner" && src.Member == "owner") {
			continue
		}
		if (src.Mount == "") == (src.Host == "") || src.Name == "" || len(src.Name) > 80 || strings.HasPrefix(src.Name, StagedPrefix) {
			continue
		}
		if src.Mount != "" {
			if !filepath.IsAbs(src.Mount) || filepath.Clean(src.Mount) != src.Mount || filepath.Dir(src.Mount) == src.Mount {
				continue
			}
		} else if strings.ContainsAny(src.Host, "/:@?#*\\") || !strings.Contains(src.Host, ".") {
			continue
		}
		result = append(result, src)
	}
	return result
}

func CinemaFile(src CinemaSource, name string, info fs.FileInfo) CinemaCandidate {
	title := strings.TrimSuffix(path.Base(name), path.Ext(name))
	return CinemaCandidate{Path: name, Title: title, Size: info.Size(), Fingerprint: platform.Digest(src.Name + "\x00" + name + "\x00" + strconv.FormatInt(info.ModTime().UnixNano(), 10))}
}
