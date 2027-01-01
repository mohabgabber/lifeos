package model

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const tbLimit = 96 << 20

const TbAAXLimit = 160 << 20

func tbUploadLimit(name string) int64 {
	if TbSuffix(name) == "aax" {
		return TbAAXLimit
	}
	return tbLimit
}

const tbTTL = 7 * 24 * time.Hour

type TbSource struct {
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

type TbJob struct {
	Checkpointed bool      `json:"checkpointed,omitempty"`
	Academy      bool      `json:"academy,omitempty"`
	Recipe       TbRecipe  `json:"recipe"`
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
	Recipe      TbRecipe `json:"recipe"`
	Files       []string `json:"files"`
}

var tbExtension = regexp.MustCompile("^[a-z0-9]{1,10}$")

func TbSuffix(name string) string {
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
	stem := TbSafe(strings.NewReplacer("{name}", base, "{n}", fmt.Sprintf("%03d", n), "{date}", time.Now().UTC().Format("2006-01-02")).Replace(pattern))
	target := stem + "." + ext
	for j := 2; used[strings.ToLower(target)]; j++ {
		target = fmt.Sprintf("%s-%d.%s", stem, j, ext)
	}
	used[strings.ToLower(target)] = true
	return target
}

func TbPlan(recipe TbRecipe, ids []string, files map[string]TbSource) (TbJob, error) {
	var j TbJob
	if err := TbCheckRecipe(&recipe); err != nil {
		return j, err
	}
	if len(ids) < 1 || len(ids) > 300 {
		return j, platform.Bad("Select 1 to 300 originals")
	}
	j = TbJob{Checkpointed: true, Recipe: recipe, Status: "queued", Expires: time.Now().UTC().Add(tbTTL)}
	first := TbFind(recipe.Steps[0].Op)
	if first.Key == "mux" && (len(ids) != 2 || tbType(TbSuffix(files[ids[0]].Name)) != "video" || !slices.Contains([]string{"srt", "vtt", "ass"}, TbSuffix(files[ids[1]].Name))) {
		return j, platform.Bad("Choose a video first, then one SRT, VTT or ASS file")
	}
	if (first.Key == "compare" || first.Key == "doc_diff") && len(ids) != 2 {
		return j, platform.Bad("Choose two files to compare")
	}
	used := map[string]bool{"manifest.json": true}
	seen := map[string]bool{}
	var bytes int64
	for i, id := range ids {
		f, ok := files[id]
		if !ok || seen[id] || f.Size < 1 || f.Size > tbLimit && (first.Key != "aax" || len(recipe.Steps) > 1 || f.Size > tbUploadLimit(f.Name)) {
			return j, platform.Bad("Choose distinct, complete originals up to 96 MiB each, or 160 MiB for AAX to MP3 alone")
		}
		seen[id] = true
		bytes += f.Size
		ext := TbSuffix(f.Name)
		for _, s := range recipe.Steps {
			next, e := TbNext(ext, s)
			if e != nil {
				return j, platform.Bad(f.Name + " · " + e.Error())
			}
			ext = next
		}
		if tbCombineAt(recipe) >= 0 {
			if bytes > tbLimit {
				return j, platform.Bad("Combined input is limited to 96 MiB")
			}
			if i > 0 {
				t := &j.Tasks[0]
				if first.Key == "join" && TbSuffix(t.Names[0]) != TbSuffix(f.Name) {
					return j, platform.Bad("Choose clips with matching formats")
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

func ToolboxAPI(a platform.AppRequest, op string, r *http.Request) (any, error) {
	if op == "chunk" {
		return a.Chunk(r)
	}
	var in tbInput
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	switch op {
	case "catalog":
		items, next, e := a.Items([]string{"source", "upload", "job", "recipe"}, in.Cursor)
		if e != nil {
			return nil, e
		}
		used, e := a.Usage()
		return platform.Fields{"items": items, "tools": TbTools, "next": next, "used": used, "quotaMB": a.Quota, "ready": tbReady()}, e
	case "begin":
		if in.Size < 1 || in.Size > tbUploadLimit(in.Name) || strings.TrimSpace(in.Name) == "" || len(in.Name) > 512 {
			return nil, platform.Bad("Select a named file up to 96 MiB, or 160 MiB for AAX")
		}
		src := TbSource{TbSafe(in.Name), in.Size}
		if ext := TbSuffix(in.Name); ext != "bin" && TbSuffix(src.Name) != ext {
			src.Name += "." + ext
		}
		x, e := a.Save(platform.AppItem{Kind: "upload", Audience: "private"}, src)
		if e != nil {
			return nil, e
		}
		f, e := a.BeginFile(x.ID, "original", in.Fingerprint, in.Size)
		if e != nil {
			return nil, e
		}
		if f.Item != x.ID {
			if e = a.Erase(x.ID, x.Version); e != nil {
				return nil, e
			}
		}
		// The fingerprint identifies a candidate partial upload, not its content.
		// Return only this member's saved chunk hashes so clients can reject a
		// changed original before appending anything.
		verified := []string{}
		for offset := int64(0); offset < f.Received; offset += platform.AppChunk {
			data, err := a.ReadFilePart(f, offset/platform.AppChunk)
			if err != nil {
				return nil, err
			}
			verified = append(verified, fmt.Sprintf("%x", sha256.Sum256(data)))
		}
		return platform.Fields{"id": f.ID, "received": f.Received, "chunkBytes": platform.AppChunk, "savedParts": verified}, nil
	case "finish":
		f, e := a.File(in.ID)
		if e != nil {
			return nil, e
		}
		x, e := a.Get(f.Item, true)
		if e != nil {
			return nil, e
		}
		if !x.Owned || x.Kind != "upload" || f.Slot != "original" {
			return nil, platform.Missing
		}
		probe, sum, e := a.InspectFile(f, 1024)
		if e != nil {
			return nil, e
		}
		var source TbSource
		if err := json.Unmarshal(x.Data, &source); err != nil {
			return nil, err
		}
		if !TbHeaderMatches(TbSuffix(source.Name), probe) {
			return nil, platform.Bad("File content does not match its extension. Check the original and try again.")
		}
		if TbSuffix(source.Name) == "pdf" {
			tail, err := a.ReadFilePart(f, (f.Size-1)/platform.AppChunk)
			if err != nil {
				return nil, err
			}
			if regexp.MustCompile("/Encrypt\\b").Match(tail) {
				return nil, platform.Bad("This PDF appears encrypted. Choose an unlocked copy.")
			}
		}
		if in.Checksum != "" && in.Checksum != sum {
			return nil, platform.Bad("Incomplete upload. Remove the partial upload and reselect the file")
		}
		if e = a.PublishFile(f, tbPreviewMIME(probe), sum); e != nil {
			return nil, e
		}
		if _, e = a.Tx.ExecContext(a.Ctx, "UPDATE lifeos_item SET kind='source' WHERE app='toolbox' AND owner=$1 AND id=$2", a.ID, x.ID); e != nil {
			return nil, e
		}
		x.Kind = "source"
		return a.Save(x, x.Data)
	case "stream":
		if in.Slot != "original" && !strings.HasPrefix(in.Slot, "out-") {
			return nil, platform.Missing
		}
		return a.Ticket(in.ID, in.Slot, false)
	case "preset":
		if err := TbCheckRecipe(&in.Recipe); err != nil {
			return nil, err
		}
		x := platform.AppItem{Kind: "recipe", Audience: "private"}
		if in.ID != "" {
			var err error
			x, err = a.Get(in.ID, true)
			if err != nil {
				return nil, err
			}
			if !x.Owned || x.Kind != "recipe" || x.Version != in.Version {
				return nil, platform.Bad("Reload this preset before editing")
			}
		}
		return a.Save(x, in.Recipe)
	case "plan", "run":
		sources, e := tbOriginals(a, in.Files)
		if e != nil {
			return nil, e
		}
		j, e := TbPlan(in.Recipe, in.Files, sources)
		if op == "plan" || e != nil {
			return j, e
		}
		if !tbReady() {
			return nil, platform.Problem{Code: 503, Text: "The private processing service is offline"}
		}
		if _, e = a.Tx.ExecContext(a.Ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,347))", a.ID); e != nil {
			return nil, e
		}
		var count int
		if e = a.Tx.QueryRowContext(a.Ctx, "SELECT count(*) FROM lifeos_item WHERE owner=$1 AND app='toolbox' AND kind='job' AND parent IN ('queued','running','paused')", a.ID).Scan(&count); e != nil {
			return nil, e
		}
		if count >= 8 {
			return nil, platform.Bad("Finish or cancel an existing job before starting another")
		}
		if in.Academy {
			return nil, platform.Bad("Automatic audiobook import has retired. Save the converted file instead.")
		}
		job, e := a.Save(platform.AppItem{Kind: "job", Audience: "private", Parent: j.Status}, j)
		return job, e
	}
	x, err := a.Get(in.ID, true)
	if err != nil {
		return nil, err
	}
	if !x.Owned {
		return nil, platform.Missing
	}
	if op == "delete" {
		if x.Kind == "job" && (x.Parent == "queued" || x.Parent == "running" || x.Parent == "paused") {
			return nil, platform.Bad("Cancel this job first")
		}
		if x.Kind == "source" {
			rows, e := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.kind='job' AND i.parent IN ('queued','running','paused')", a.App, a.ID)
			if e != nil {
				return nil, e
			}
			defer rows.Close()
			for rows.Next() {
				item, e := a.ReadItem(rows)
				if e != nil {
					return nil, e
				}
				var job TbJob
				if e = json.Unmarshal(item.Data, &job); e != nil {
					return nil, e
				}
				for _, t := range job.Tasks {
					if slices.Contains(t.Sources, x.ID) {
						return nil, platform.Bad("An active job still needs this original")
					}
				}
			}
			rows.Close()
			if e = rows.Err(); e != nil {
				return nil, e
			}
		}
		return platform.Fields{"deleted": true}, a.Erase(x.ID, in.Version)
	}
	if x.Kind != "job" {
		return nil, platform.Missing
	}
	var j TbJob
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
		if _, err = a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_file WHERE app='toolbox' AND owner=$1 AND item=$2 AND slot LIKE 'working%'", a.ID, x.ID); err != nil {
			return nil, err
		}
	case op == "retry" && (j.Status == "partial" || j.Status == "failed"):
		if len(in.Files) > 0 {
			if x.Version != in.Version || len(in.Recipe.Steps) > 0 {
				return nil, platform.Problem{Code: 409, Text: "Review the current failed page before replacing it"}
			}
			sources, e := tbOriginals(a, in.Files)
			if e != nil {
				return nil, e
			}
			slot, e := TbReplaceScan(&j, in.Files, sources)
			if e != nil {
				return nil, e
			}
			if _, e = a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_file WHERE app='toolbox' AND owner=$1 AND item=$2 AND slot=$3", a.ID, x.ID, slot); e != nil {
				return nil, e
			}
		}
		if len(in.Recipe.Steps) > 0 {
			if x.Version != in.Version {
				return nil, platform.Problem{Code: 409, Text: "This job changed. Reload before retrying."}
			}
			if err = TbCorrect(&j, in.Recipe); err != nil {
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
			if _, err = a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_file WHERE app='toolbox' AND owner=$1 AND item=$2 AND slot='working'", a.ID, x.ID); err != nil {
				return nil, err
			}
		}
		j.Status = "queued"
	default:
		return nil, platform.Problem{Code: 409, Text: "Reload the job to see its latest status"}
	}
	return tbSaveJob(a, x, j)
}

func tbOriginals(a platform.AppRequest, ids []string) (map[string]TbSource, error) {
	if len(ids) == 0 || len(ids) > 300 {
		return nil, platform.Bad("Choose up to 300 originals")
	}
	rows, e := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.kind='source' AND i.owner=$2 AND i.id=ANY($3) FOR SHARE OF i", a.App, a.ID, ids)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	sources := map[string]TbSource{}
	for rows.Next() {
		x, e := a.ReadItem(rows)
		if e != nil {
			return nil, e
		}
		var src TbSource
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
func TbReplaceScan(j *TbJob, ids []string, sources map[string]TbSource) (string, error) {
	if !j.Checkpointed || len(j.Tasks) != 1 || tbCombineAt(j.Recipe) != 3 || j.Recipe.Steps[0].Op != "orient" || j.Recipe.Steps[1].Op != "clean" || j.Recipe.Steps[2].Op != "ocr" || j.Recipe.Steps[3].Op != "merge" {
		return "", platform.Bad("Choose a failed scan before combining its pages")
	}
	t := &j.Tasks[0]
	if t.Error == "" || t.Done >= 3 || len(ids) != len(t.Sources) || t.Cursor < 0 || t.Cursor >= len(ids) || ids[t.Cursor] == t.Sources[t.Cursor] {
		return "", platform.Bad("Replace the failed scan only")
	}
	for i, id := range ids {
		if i != t.Cursor && id != t.Sources[i] {
			return "", platform.Bad("Keep the other scans in their original positions")
		}
	}
	if _, err := TbPlan(j.Recipe, ids, sources); err != nil {
		return "", err
	}
	slot := t.WorkSlot(j.Recipe, 0, t.Cursor)
	t.Sources[t.Cursor] = ids[t.Cursor]
	t.Names[t.Cursor] = sources[ids[t.Cursor]].Name
	t.Done = 0
	return slot, nil
}

func TbCorrect(j *TbJob, recipe TbRecipe) error {
	if !j.Checkpointed || len(j.Tasks) != 1 || j.Tasks[0].Error == "" || len(recipe.Steps) != len(j.Recipe.Steps) || recipe.Title != j.Recipe.Title || recipe.Pattern != j.Recipe.Pattern {
		return platform.Bad("Choose a single failed job with its original steps")
	}
	if err := TbCheckRecipe(&recipe); err != nil {
		return err
	}
	t := j.Tasks[0]
	for i, s := range recipe.Steps {
		original := j.Recipe.Steps[i]
		if s.Op != original.Op || i != t.Done && !maps.Equal(s.Args, original.Args) {
			return platform.Bad("Only options for the failed step can change")
		}
	}
	for _, name := range t.Names {
		ext := TbSuffix(name)
		for i, step := range recipe.Steps {
			old, err := TbNext(ext, j.Recipe.Steps[i])
			next, changedErr := TbNext(ext, step)
			if err != nil || changedErr != nil || old != next {
				return platform.Bad("Keep the original output format when retrying")
			}
			ext = next
		}
	}
	j.Recipe = recipe
	return nil
}

func tbSaveJob(a platform.AppRequest, x platform.AppItem, j TbJob) (platform.AppItem, error) {
	if x.Parent != j.Status {
		_, e := a.Tx.ExecContext(a.Ctx, "UPDATE lifeos_item SET parent=$1 WHERE app='toolbox' AND owner=$2 AND id=$3", j.Status, a.ID, x.ID)
		if e != nil {
			return x, e
		}
		x.Parent = j.Status
	}
	return a.Save(x, j)
}

// Do not allow arbitrary uploads to advertise active document types.
func TbHeaderMatches(ext string, head []byte) bool {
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

func TbTransfers(a platform.AppRequest, details bool) ([]mediamodel.CenterRow, error) {
	rows, e := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.kind='job' ORDER BY i.parent IN ('running','queued','paused') DESC,i.changed DESC LIMIT 15", a.App, a.ID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var result []mediamodel.CenterRow
	for rows.Next() {
		item, e := a.ReadItem(rows)
		if e != nil {
			return nil, e
		}
		var job TbJob
		if e = json.Unmarshal(item.Data, &job); e != nil {
			return nil, e
		}
		if len(job.Tasks) == 0 || len(job.Recipe.Steps) == 0 {
			continue
		}
		x := mediamodel.CenterRow{ID: item.ID, App: a.App, Kind: "conversion", Label: "File conversion", State: job.Status, Count: len(job.Tasks)}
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
