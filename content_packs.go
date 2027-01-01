package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
)

// Only public-to-members, declarative assets are eligible. No executable
// rules, HTML, user records, or arbitrary files are served by this route.
//
//go:embed campaigns/field-notes-v1.json mobile/assets/hobbies/data.json mobile/assets/icons/*.png mobile/assets/updates/history.json mobile/assets/updates/notes.json
var contentFiles embed.FS

type contentAsset struct {
	data []byte
	sha  string
	mime string
}

var contentPacks = sync.OnceValue(func() map[string]contentAsset {
	packs := map[string]contentAsset{}
	catalog := fields{}
	add := func(id, name, mime string) {
		b, err := contentFiles.ReadFile(name)
		if err != nil {
			panic(err)
		}
		source := digest(string(b))
		if id == "games" {
			// Exclude SVG, UI, and other fields even if a later bundle adds them.
			var game struct {
				Words json.RawMessage `json:"words"`
				Atlas json.RawMessage `json:"atlasPractice"`
			}
			if err = json.Unmarshal(b, &game); err != nil {
				panic(err)
			}
			if b, err = json.Marshal(game); err != nil {
				panic(err)
			}
		}
		hash := digest(string(b))
		packs[id] = contentAsset{b, hash, mime}
		catalog[id] = fields{"sha256": hash, "bytes": len(b), "source": source}
	}
	add("games", "mobile/assets/hobbies/data.json", "application/json")
	add("field-notes-v1", "campaigns/field-notes-v1.json", "application/json")
	for _, name := range []string{"notes", "history"} {
		add(name, "mobile/assets/updates/"+name+".json", "application/json")
	}
	icons, err := contentFiles.ReadDir("mobile/assets/icons")
	if err != nil {
		panic(err)
	}
	for _, file := range icons {
		if path.Ext(file.Name()) == ".png" {
			add("icon-"+strings.TrimSuffix(file.Name(), ".png"), "mobile/assets/icons/"+file.Name(), "image/png")
		}
	}
	body, err := json.Marshal(fields{"schema": 1, "packs": catalog})
	if err != nil {
		panic(err)
	}
	packs["catalog"] = contentAsset{body, digest(string(body)), "application/json"}
	return packs
})

func (s *server) contentPack(w http.ResponseWriter, r *http.Request) {
	if !s.hasSession(r) {
		fail(w, unauthenticated)
		return
	}
	serveContentPack(w, r)
}

func serveContentPack(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("pack")
	item, ok := contentPacks()[id]
	if !ok {
		fail(w, missing)
		return
	}
	// Refuse a mixed generation if a rollout occurred between catalog and fetch.
	if rev := r.URL.Query().Get("v"); rev != "" && rev != item.sha {
		fail(w, problem{http.StatusConflict, "Content changed. Refresh the catalog."})
		return
	}
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", `"`+item.sha+`"`)
	w.Header().Set("Content-Type", item.mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Add("Vary", "Authorization")
	w.Header().Add("Vary", "Cookie")
	http.ServeContent(w, r, id, time.Time{}, bytes.NewReader(item.data))
}
