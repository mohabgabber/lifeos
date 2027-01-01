package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const tbLimit = 96 << 20
const tbAAXLimit = 160 << 20

func tbUploadLimit(name string) int64 {
	if tbSuffix(name) == "aax" {
		return tbAAXLimit
	}
	return tbLimit
}

const tbTTL = 7 * 24 * time.Hour

type tbSource struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}
type tbTask struct {
	Legacy      bool     `json:"legacy,omitempty"`
	Cursor      int      `json:"cursor,omitempty"`
	Warning     string   `json:"warning,omitempty"`
	Imported    bool     `json:"imported,omitempty"`
	ImportError string   `json:"importError,omitempty"`
	Sources     []string `json:"sources"`
	Names       []string `json:"names"`
	Name        string   `json:"name"`
	Slot        string   `json:"slot"`
	Done        int      `json:"done"`
	Error       string   `json:"error,omitempty"`
	Bytes       int64    `json:"bytes,omitempty"`
	SHA         string   `json:"sha256,omitempty"`
}
type tbJob struct {
	Checkpointed bool      `json:"checkpointed,omitempty"`
	Academy      bool      `json:"academy,omitempty"`
	Recipe       tbRecipe  `json:"recipe"`
	Tasks        []tbTask  `json:"tasks"`
	Status       string    `json:"status"`
	Expires      time.Time `json:"expires"`
}
type tbInput struct {
	Academy     bool     `json:"academy,omitempty"`
	ID          string   `json:"id"`
	Cursor      string   `json:"cursor"`
	Name        string   `json:"name"`
	Fingerprint string   `json:"fingerprint"`
	Size        int64    `json:"size"`
	Slot        string   `json:"slot"`
	Checksum    string   `json:"checksum"`
	Version     int      `json:"version"`
	Recipe      tbRecipe `json:"recipe"`
	Files       []string `json:"files"`
}

var tbExtension = regexp.MustCompile("^[a-z0-9]{1,10}$")

func tbSuffix(name string) string {
	ext := tbExt(name)
	if !tbExtension.MatchString(ext) {
		return "bin"
	}
	return ext
}
func tbName(pattern, name, ext string, n int, used map[string]bool) string {
	base := strings.TrimSuffix(name, "."+tbExt(name))
	if i := strings.LastIndex(name, "."); i > 0 {
		base = name[:i]
	}
	stem := tbSafe(strings.NewReplacer("{name}", base, "{n}", fmt.Sprintf("%03d", n), "{date}", time.Now().UTC().Format("2006-01-02")).Replace(pattern))
	target := stem + "." + ext
	for j := 2; used[strings.ToLower(target)]; j++ {
		target = fmt.Sprintf("%s-%d.%s", stem, j, ext)
	}
	used[strings.ToLower(target)] = true
	return target
}
func tbPlan(recipe tbRecipe, ids []string, files map[string]tbSource) (tbJob, error) {
	var j tbJob
	if err := tbCheckRecipe(&recipe); err != nil {
		return j, err
	}
	if len(ids) < 1 || len(ids) > 300 {
		return j, bad("Select 1 to 300 originals")
	}
	j = tbJob{Checkpointed: true, Recipe: recipe, Status: "queued", Expires: time.Now().UTC().Add(tbTTL)}
	first := tbFind(recipe.Steps[0].Op)
	if first.Key == "mux" && (len(ids) != 2 || tbType(tbSuffix(files[ids[0]].Name)) != "video" || !slices.Contains([]string{"srt", "vtt", "ass"}, tbSuffix(files[ids[1]].Name))) {
		return j, bad("Choose a video first, then one SRT, VTT or ASS file")
	}
	if (first.Key == "compare" || first.Key == "doc_diff") && len(ids) != 2 {
		return j, bad("Choose two files to compare")
	}
	used := map[string]bool{"manifest.json": true}
	seen := map[string]bool{}
	var bytes int64
	for i, id := range ids {
		f, ok := files[id]
		if !ok || seen[id] || f.Size < 1 || f.Size > tbLimit && (first.Key != "aax" || len(recipe.Steps) > 1 || f.Size > tbUploadLimit(f.Name)) {
			return j, bad("Choose distinct, complete originals up to 96 MiB each, or 160 MiB for AAX to MP3 alone")
		}
		seen[id] = true
		bytes += f.Size
		ext := tbSuffix(f.Name)
		for _, s := range recipe.Steps {
			next, e := tbNext(ext, s)
			if e != nil {
				return j, bad(f.Name + " · " + e.Error())
			}
			ext = next
		}
		if tbCombineAt(recipe) >= 0 {
			if bytes > tbLimit {
				return j, bad("Combined input is limited to 96 MiB")
			}
			if i > 0 {
				t := &j.Tasks[0]
				if first.Key == "join" && tbSuffix(t.Names[0]) != tbSuffix(f.Name) {
					return j, bad("Choose clips with matching formats")
				}
				t.Names = append(t.Names, f.Name)
				t.Sources = append(t.Sources, id)
				continue
			}
		}
		j.Tasks = append(j.Tasks, tbTask{Sources: []string{id}, Names: []string{f.Name}, Name: tbName(recipe.Pattern, f.Name, ext, i+1, used), Slot: "out-" + strconv.Itoa(i+1)})
	}
	return j, nil
}
func (s *server) toolboxRoutes(register func(string, endpoint)) {
	s.registerApp(register, "toolbox", strings.Fields("catalog begin chunk finish stream preset plan run pause resume cancel retry delete"), toolboxAPI)
	register("GET /api/v1/toolbox/archive/{id}", s.tbArchive)
	register("POST /api/v1/toolbox/timeline", s.tbTimeline)
}

func toolboxAPI(a appRequest, op string, r *http.Request) (any, error) {
	if op == "chunk" {
		return a.chunk(r)
	}
	var in tbInput
	if e := decode(r, &in); e != nil {
		return nil, e
	}
	switch op {
	case "catalog":
		items, next, e := a.items([]string{"source", "upload", "job", "recipe"}, in.Cursor)
		if e != nil {
			return nil, e
		}
		used, e := a.usage()
		return fields{"items": items, "tools": tbTools, "next": next, "used": used, "quotaMB": a.Quota, "ready": tbReady()}, e
	case "begin":
		if in.Size < 1 || in.Size > tbUploadLimit(in.Name) || strings.TrimSpace(in.Name) == "" || len(in.Name) > 512 {
			return nil, bad("Select a named file up to 96 MiB, or 160 MiB for AAX")
		}
		src := tbSource{tbSafe(in.Name), in.Size}
		if ext := tbSuffix(in.Name); ext != "bin" && tbSuffix(src.Name) != ext {
			src.Name += "." + ext
		}
		x, e := a.save(appItem{Kind: "upload", Audience: "private"}, src)
		if e != nil {
			return nil, e
		}
		f, e := a.beginFile(x.ID, "original", in.Fingerprint, in.Size)
		if e != nil {
			return nil, e
		}
		if f.item != x.ID {
			if e = a.erase(x.ID, x.Version); e != nil {
				return nil, e
			}
		}
		// The fingerprint identifies a candidate partial upload, not its content.
		// Return only this member's saved chunk hashes so clients can reject a
		// changed original before appending anything.
		verified := []string{}
		for offset := int64(0); offset < f.Received; offset += appChunk {
			data, err := a.readFilePart(f, offset/appChunk)
			if err != nil {
				return nil, err
			}
			verified = append(verified, fmt.Sprintf("%x", sha256.Sum256(data)))
		}
		return fields{"id": f.ID, "received": f.Received, "chunkBytes": appChunk, "savedParts": verified}, nil
	case "finish":
		f, e := a.file(in.ID)
		if e != nil {
			return nil, e
		}
		x, e := a.get(f.item, true)
		if e != nil {
			return nil, e
		}
		if !x.Owned || x.Kind != "upload" || f.Slot != "original" {
			return nil, missing
		}
		probe, sum, e := a.inspectFile(f, 1024)
		if e != nil {
			return nil, e
		}
		var source tbSource
		if err := json.Unmarshal(x.Data, &source); err != nil {
			return nil, err
		}
		if !tbHeaderMatches(tbSuffix(source.Name), probe) {
			return nil, bad("File content does not match its extension. Check the original and try again.")
		}
		if tbSuffix(source.Name) == "pdf" {
			tail, err := a.readFilePart(f, (f.Size-1)/appChunk)
			if err != nil {
				return nil, err
			}
			if regexp.MustCompile("/Encrypt\\b").Match(tail) {
				return nil, bad("This PDF appears encrypted. Choose an unlocked copy.")
			}
		}
		if in.Checksum != "" && in.Checksum != sum {
			return nil, bad("Incomplete upload. Remove the partial upload and reselect the file")
		}
		if e = a.publishFile(f, tbPreviewMIME(probe), sum); e != nil {
			return nil, e
		}
		if _, e = a.tx.ExecContext(a.ctx, "UPDATE lifeos_item SET kind='source' WHERE app='toolbox' AND owner=$1 AND id=$2", a.ID, x.ID); e != nil {
			return nil, e
		}
		x.Kind = "source"
		return a.save(x, x.Data)
	case "stream":
		if in.Slot != "original" && !strings.HasPrefix(in.Slot, "out-") {
			return nil, missing
		}
		return a.ticket(in.ID, in.Slot, false)
	case "preset":
		if err := tbCheckRecipe(&in.Recipe); err != nil {
			return nil, err
		}
		x := appItem{Kind: "recipe", Audience: "private"}
		if in.ID != "" {
			var err error
			x, err = a.get(in.ID, true)
			if err != nil {
				return nil, err
			}
			if !x.Owned || x.Kind != "recipe" || x.Version != in.Version {
				return nil, bad("Reload this preset before editing")
			}
		}
		return a.save(x, in.Recipe)
	case "plan", "run":
		sources, e := tbOriginals(a, in.Files)
		if e != nil {
			return nil, e
		}
		j, e := tbPlan(in.Recipe, in.Files, sources)
		if op == "plan" || e != nil {
			return j, e
		}
		if !tbReady() {
			return nil, problem{503, "The private processing service is offline"}
		}
		if _, e = a.tx.ExecContext(a.ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,347))", a.ID); e != nil {
			return nil, e
		}
		var count int
		if e = a.tx.QueryRowContext(a.ctx, "SELECT count(*) FROM lifeos_item WHERE owner=$1 AND app='toolbox' AND kind='job' AND parent IN ('queued','running','paused')", a.ID).Scan(&count); e != nil {
			return nil, e
		}
		if count >= 8 {
			return nil, bad("Finish or cancel an existing job before starting another")
		}
		if in.Academy {
			return nil, bad("Automatic audiobook import has retired. Save the converted file instead.")
		}
		job, e := a.save(appItem{Kind: "job", Audience: "private", Parent: j.Status}, j)
		return job, e
	}
	x, err := a.get(in.ID, true)
	if err != nil {
		return nil, err
	}
	if !x.Owned {
		return nil, missing
	}
	if op == "delete" {
		if x.Kind == "job" && (x.Parent == "queued" || x.Parent == "running" || x.Parent == "paused") {
			return nil, bad("Cancel this job first")
		}
		if x.Kind == "source" {
			rows, e := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.owner=$2 AND i.kind='job' AND i.parent IN ('queued','running','paused')", a.App, a.ID)
			if e != nil {
				return nil, e
			}
			defer rows.Close()
			for rows.Next() {
				item, e := a.readItem(rows)
				if e != nil {
					return nil, e
				}
				var job tbJob
				if e = json.Unmarshal(item.Data, &job); e != nil {
					return nil, e
				}
				for _, t := range job.Tasks {
					if slices.Contains(t.Sources, x.ID) {
						return nil, bad("An active job still needs this original")
					}
				}
			}
			rows.Close()
			if e = rows.Err(); e != nil {
				return nil, e
			}
		}
		return fields{"deleted": true}, a.erase(x.ID, in.Version)
	}
	if x.Kind != "job" {
		return nil, missing
	}
	var j tbJob
	if err = json.Unmarshal(x.Data, &j); err != nil {
		return nil, err
	}
	active := j.Status == "queued" || j.Status == "running"
	switch {
	case op == "pause" && active:
		j.Status = "paused"
	case op == "resume" && j.Status == "paused":
		j.Status = "queued"
	case op == "cancel" && (active || j.Status == "paused"):
		j.Status = "cancelled"
		if _, err = a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_file WHERE app='toolbox' AND owner=$1 AND item=$2 AND slot LIKE 'working%'", a.ID, x.ID); err != nil {
			return nil, err
		}
	case op == "retry" && (j.Status == "partial" || j.Status == "failed"):
		if len(in.Files) > 0 {
			if x.Version != in.Version || len(in.Recipe.Steps) > 0 {
				return nil, problem{409, "Review the current failed page before replacing it"}
			}
			sources, e := tbOriginals(a, in.Files)
			if e != nil {
				return nil, e
			}
			slot, e := tbReplaceScan(&j, in.Files, sources)
			if e != nil {
				return nil, e
			}
			if _, e = a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_file WHERE app='toolbox' AND owner=$1 AND item=$2 AND slot=$3", a.ID, x.ID, slot); e != nil {
				return nil, e
			}
		}
		if len(in.Recipe.Steps) > 0 {
			if x.Version != in.Version {
				return nil, problem{409, "This job changed. Reload before retrying."}
			}
			if err = tbCorrect(&j, in.Recipe); err != nil {
				return nil, err
			}
		}
		for i := range j.Tasks {
			if j.Tasks[i].Error != "" {
				j.Tasks[i].Error = ""
				if !j.Checkpointed {
					j.Tasks[i].Done = 0
				}
			}
		}
		if !j.Checkpointed {
			if _, err = a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_file WHERE app='toolbox' AND owner=$1 AND item=$2 AND slot='working'", a.ID, x.ID); err != nil {
				return nil, err
			}
		}
		j.Status = "queued"
	default:
		return nil, problem{409, "Reload the job to see its latest status"}
	}
	return tbSaveJob(a, x, j)
}
func tbOriginals(a appRequest, ids []string) (map[string]tbSource, error) {
	if len(ids) == 0 || len(ids) > 300 {
		return nil, bad("Choose up to 300 originals")
	}
	rows, e := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.kind='source' AND i.owner=$2 AND i.id=ANY($3) FOR SHARE OF i", a.App, a.ID, ids)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	sources := map[string]tbSource{}
	for rows.Next() {
		x, e := a.readItem(rows)
		if e != nil {
			return nil, e
		}
		var src tbSource
		if e = json.Unmarshal(x.Data, &src); e != nil {
			return nil, e
		}
		sources[x.ID] = src
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return nil, e
	}
	return sources, nil
}

// A rescanned page invalidates only that page's partial work. All earlier
// pages stay at their existing ordered checkpoints. Once merge has begun the
// whole input sequence is fixed.
func tbReplaceScan(j *tbJob, ids []string, sources map[string]tbSource) (string, error) {
	if !j.Checkpointed || len(j.Tasks) != 1 || tbCombineAt(j.Recipe) != 3 || j.Recipe.Steps[0].Op != "orient" || j.Recipe.Steps[1].Op != "clean" || j.Recipe.Steps[2].Op != "ocr" || j.Recipe.Steps[3].Op != "merge" {
		return "", bad("Choose a failed scan before combining its pages")
	}
	t := &j.Tasks[0]
	if t.Error == "" || t.Done >= 3 || len(ids) != len(t.Sources) || t.Cursor < 0 || t.Cursor >= len(ids) || ids[t.Cursor] == t.Sources[t.Cursor] {
		return "", bad("Replace the failed scan only")
	}
	for i, id := range ids {
		if i != t.Cursor && id != t.Sources[i] {
			return "", bad("Keep the other scans in their original positions")
		}
	}
	if _, err := tbPlan(j.Recipe, ids, sources); err != nil {
		return "", err
	}
	slot := t.workSlot(j.Recipe, 0, t.Cursor)
	t.Sources[t.Cursor] = ids[t.Cursor]
	t.Names[t.Cursor] = sources[ids[t.Cursor]].Name
	t.Done = 0
	return slot, nil
}

func tbCorrect(j *tbJob, recipe tbRecipe) error {
	if !j.Checkpointed || len(j.Tasks) != 1 || j.Tasks[0].Error == "" || len(recipe.Steps) != len(j.Recipe.Steps) || recipe.Title != j.Recipe.Title || recipe.Pattern != j.Recipe.Pattern {
		return bad("Choose a single failed job with its original steps")
	}
	if err := tbCheckRecipe(&recipe); err != nil {
		return err
	}
	t := j.Tasks[0]
	for i, s := range recipe.Steps {
		original := j.Recipe.Steps[i]
		if s.Op != original.Op || i != t.Done && !maps.Equal(s.Args, original.Args) {
			return bad("Only options for the failed step can change")
		}
	}
	for _, name := range t.Names {
		ext := tbSuffix(name)
		for i, step := range recipe.Steps {
			old, err := tbNext(ext, j.Recipe.Steps[i])
			next, changedErr := tbNext(ext, step)
			if err != nil || changedErr != nil || old != next {
				return bad("Keep the original output format when retrying")
			}
			ext = next
		}
	}
	j.Recipe = recipe
	return nil
}
func tbSaveJob(a appRequest, x appItem, j tbJob) (appItem, error) {
	if x.Parent != j.Status {
		_, e := a.tx.ExecContext(a.ctx, "UPDATE lifeos_item SET parent=$1 WHERE app='toolbox' AND owner=$2 AND id=$3", j.Status, a.ID, x.ID)
		if e != nil {
			return x, e
		}
		x.Parent = j.Status
	}
	return a.save(x, j)
}

// Do not allow arbitrary uploads to advertise active document types.
func tbHeaderMatches(ext string, head []byte) bool {
	s := string(head)
	switch ext {
	case "pdf":
		return strings.Contains(s, "%PDF-")
	case "png":
		return strings.HasPrefix(s, "\x89PNG\r\n\x1a\n")
	case "jpeg", "jpg":
		return strings.HasPrefix(s, "\xff\xd8\xff")
	case "bmp":
		return strings.HasPrefix(s, "BM")
	case "tif", "tiff":
		return strings.HasPrefix(s, "II*\x00") || strings.HasPrefix(s, "MM\x00*")
	case "webp":
		return strings.HasPrefix(s, "RIFF") && len(s) >= 12 && s[8:12] == "WEBP"
	case "docx", "odt", "zip":
		return strings.HasPrefix(s, "PK")
	case "ogg", "opus":
		return strings.HasPrefix(s, "OggS")
	case "mp4", "m4v", "m4a", "mov":
		return len(s) >= 12 && slices.Contains([]string{"ftyp", "moov", "wide", "mdat"}, s[4:8])
	case "mkv", "webm":
		return strings.HasPrefix(s, "\x1a\x45\xdf\xa3")
	}
	return true
}

func tbPreviewMIME(sample []byte) string {
	if http.DetectContentType(sample) == "video/mp4" {
		return "video/mp4"
	}
	if len(sample) >= 4 && string(sample[:4]) == "\x1a\x45\xdf\xa3" && strings.Contains(string(sample[:min(len(sample), 512)]), "webm") {
		return "video/webm"
	}
	return "application/octet-stream"
}

func tbTransfers(a appRequest, details bool) ([]centerRow, error) {
	rows, e := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.owner=$2 AND i.kind='job' ORDER BY i.parent IN ('running','queued','paused') DESC,i.changed DESC LIMIT 15", a.App, a.ID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var result []centerRow
	for rows.Next() {
		item, e := a.readItem(rows)
		if e != nil {
			return nil, e
		}
		var job tbJob
		if e = json.Unmarshal(item.Data, &job); e != nil {
			return nil, e
		}
		if len(job.Tasks) == 0 || len(job.Recipe.Steps) == 0 {
			continue
		}
		x := centerRow{ID: item.ID, App: a.App, Kind: "conversion", Label: "File conversion", State: job.Status, Count: len(job.Tasks)}
		for _, t := range job.Tasks {
			value := float64(t.Done) / float64(len(job.Recipe.Steps))
			if value >= 1 {
				x.Completed++
			}
			x.Progress += value / float64(x.Count)
			if details && x.Count > 1 {
				x.Parts = append(x.Parts, value)
			}
		}
		if x.State == "partial" {
			x.State = "failed"
		}
		result = append(result, x)
	}
	return result, rows.Err()
}
