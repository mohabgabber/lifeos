package updates

import (
	"bytes"
	"embed"
	"encoding/json"
	"lifeos/app/assets"
	"lifeos/backend/campaigns"
	"lifeos/backend/internal/platform"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
)

type contentAsset struct {
	data []byte
	sha  string
	mime string
}

// Serve only declarative member assets. Never include code or user records.
var contentPacks = sync.OnceValue(func() map[string]contentAsset {
	packs := map[string]contentAsset{}
	catalog := platform.Fields{}
	add := func(files embed.FS, id, name, mime string) {
		b, err := files.ReadFile(name)
		if err != nil {
			panic(err)
		}
		source := platform.Digest(string(b))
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
		hash := platform.Digest(string(b))
		packs[id] = contentAsset{b, hash, mime}
		catalog[id] = platform.Fields{"sha256": hash, "bytes": len(b), "source": source}
	}
	add(assets.Content, "games", "hobbies/data.json", "application/json")
	add(campaigns.Files, "field-notes-v1", "field-notes-v1.json", "application/json")
	for _, name := range []string{"notes", "history"} {
		add(assets.Content, name, "updates/"+name+".json", "application/json")
	}
	icons, err := assets.Content.ReadDir("icons")
	if err != nil {
		panic(err)
	}
	for _, file := range icons {
		if path.Ext(file.Name()) == ".png" {
			add(assets.Content, "icon-"+strings.TrimSuffix(file.Name(), ".png"), "icons/"+file.Name(), "image/png")
		}
	}
	body, err := json.Marshal(platform.Fields{"schema": 1, "packs": catalog})
	if err != nil {
		panic(err)
	}
	packs["catalog"] = contentAsset{body, platform.Digest(string(body)), "application/json"}
	return packs
})

func ContentPack(s *platform.Server, w http.ResponseWriter, r *http.Request) {
	if !s.HasSession(r) {
		platform.Fail(w, platform.Unauthenticated)
		return
	}
	serveContentPack(w, r)
}

func serveContentPack(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("pack")
	item, ok := contentPacks()[id]
	if !ok {
		platform.Fail(w, platform.Missing)
		return
	}
	// Refuse a mixed generation if a rollout occurred between catalog and fetch.
	if rev := r.URL.Query().Get("v"); rev != "" && rev != item.sha {
		platform.Fail(w, platform.Problem{Code: http.StatusConflict, Text: "Content changed. Refresh the catalog."})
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
