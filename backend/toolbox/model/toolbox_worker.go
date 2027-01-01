package model

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"lifeos/backend/activity"
	"lifeos/backend/internal/platform"
	syncdatamodel "lifeos/backend/syncdata/model"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"sync"
	"time"
)

func tbReady() bool {
	return os.Getenv("LIFEOS_TOOLBOX_WORKER") != "" && len(os.Getenv("LIFEOS_TOOLBOX_KEY")) == 64
}

func ToolboxWorker(s *platform.Server, ctx context.Context) {
	// Independent task steps may parse concurrently in distinct isolated workers.
	// Result publication is serialized against the current job revision.
	until := time.Time{}
	for ctx.Err() == nil {
		if time.Now().After(until) {
			_, _ = s.Db.ExecContext(ctx, `DELETE FROM lifeos_item WHERE app='toolbox' AND
    ((kind IN ('job','academy-authorization') AND created<now()-interval '7 days') OR (kind='upload' AND created<now()-interval '24 hours'))`)
			until = time.Now().Add(10 * time.Minute)
		}
		if tbReady() && TbProcess(s, ctx) {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

const tbAllowed = ` FROM members m LEFT JOIN lifeos_access l ON m.id=l.member
 LEFT JOIN lifeos_app_policy p ON p.member=m.id AND p.app='toolbox'
 WHERE m.active AND (m.role='owner' OR coalesce(p.enabled,NOT coalesce(l.restricted,false)))`

func tbMember(ctx context.Context, tx *sql.Tx, owner string) (platform.AppRequest, error) {
	a := platform.AppRequest{Ctx: ctx, Tx: tx}
	a.ID = owner
	a.App = "toolbox"
	err := tx.QueryRowContext(ctx, "SELECT coalesce(p.quota_mb,2048)"+tbAllowed+" AND m.id=$1", owner).Scan(&a.Quota)
	return a, err
}

func tbClaim(s *platform.Server, ctx context.Context) (platform.AppItem, TbJob, error) {
	var x platform.AppItem
	var j TbJob
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return x, j, e
	}
	defer tx.Rollback()
	var id, owner string
	e = tx.QueryRowContext(ctx, `SELECT id,owner FROM lifeos_item i WHERE app='toolbox' AND kind='job'
 AND (parent='queued' OR (parent='running' AND changed<now()-interval '5 minutes'))
 AND EXISTS(SELECT 1`+tbAllowed+` AND m.id=i.owner) ORDER BY changed LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&id, &owner)
	if e != nil {
		return x, j, e
	}
	a, e := tbMember(ctx, tx, owner)
	if e != nil {
		return x, j, e
	}
	x, e = a.Get(id, false)
	if e != nil {
		return x, j, e
	}
	if e = json.Unmarshal(x.Data, &j); e != nil {
		return x, j, e
	}
	if !j.Checkpointed {
		for i := range j.Tasks {
			j.Tasks[i].Legacy = true
		}
	}
	j.Status = "running"
	x, e = tbSaveJob(a, x, j)
	if e != nil {
		return x, j, e
	}
	return x, j, tx.Commit()
}

type tbPartReader struct {
	ctx       context.Context
	db        *sql.DB
	owner, id string
	part      int
	remaining int64
	data      []byte
}

func (f *tbPartReader) Read(b []byte) (int, error) {
	if f.remaining == 0 {
		return 0, io.EOF
	}
	if len(f.data) == 0 {
		var raw []byte
		if e := f.db.QueryRowContext(f.ctx, `SELECT sealed FROM lifeos_file_part WHERE app='toolbox' AND file_id=$1 AND part=$2`, f.id, f.part).Scan(&raw); e != nil {
			return 0, e
		}
		buf, e := platform.AppSeal("toolbox", f.owner, platform.FileAAD(f.id, int64(f.part)), raw, false)
		if e != nil || int64(len(buf)) != min(platform.AppChunk, f.remaining) {
			return 0, io.ErrUnexpectedEOF
		}
		f.data = buf
		f.part++
	}
	n := copy(b, f.data)
	f.data = f.data[n:]
	f.remaining -= int64(n)
	return n, nil
}

func (t tbTask) WorkSlot(recipe TbRecipe, step, cursor int) string {
	if step < tbCombineAt(recipe) {
		return "working-" + strconv.Itoa(cursor)
	}
	if t.Legacy {
		return "working"
	}
	return "working-" + t.Slot
}

func (t *tbTask) Advance(recipe TbRecipe) {
	if t.Done+1 == tbCombineAt(recipe) && t.Cursor+1 < len(t.Sources) {
		t.Cursor++
		t.Done = 0
		return
	}
	t.Done++
}

func tbStepRequest(s *platform.Server, ctx context.Context, x platform.AppItem, t tbTask, recipe TbRecipe) (*http.Response, string) {
	return tbRequestAt(s, ctx, x, t, recipe, os.Getenv("LIFEOS_TOOLBOX_WORKER"))
}

// Parallel parsing is limited to distinct private addresses of the deployed
// Compose service. Custom endpoints and single-replica installs stay serial.
func TbReplicaURLs(base string, ips []net.IP) []string {
	if base != "http://toolbox-worker:8093" {
		return []string{base}
	}
	out := []string{}
	for _, ip := range ips {
		if !ip.IsPrivate() || ip.To4() == nil {
			continue
		}
		u := url.URL{Scheme: "http", Host: net.JoinHostPort(ip.String(), "8093")}
		if len(out) == 0 || u.String() != out[0] {
			out = append(out, u.String())
		}
		if len(out) == 2 {
			return out
		}
	}
	return []string{base}
}

func tbWorkers(ctx context.Context) []string {
	base := os.Getenv("LIFEOS_TOOLBOX_WORKER")
	if base != "http://toolbox-worker:8093" {
		return []string{base}
	}
	lookup, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIP(lookup, "ip4", "toolbox-worker")
	if err != nil {
		return []string{base}
	}
	return TbReplicaURLs(base, ips)
}

func tbRequestAt(s *platform.Server, ctx context.Context, x platform.AppItem, t tbTask, recipe TbRecipe, endpoint string) (*http.Response, string) {

	combine := tbCombineAt(recipe)
	first, end := 0, len(t.Sources)
	if t.Done < combine {
		first, end = t.Cursor, t.Cursor+1
	} else if t.Done > 0 && t.Done > combine {
		end = 1
	}
	step := recipe.Steps[t.Done]
	ext := ""

	var limit int64 = tbLimit
	if step.Op == "aax" && len(recipe.Steps) == 1 {
		limit = TbAAXLimit
	}
	inputs := []platform.Fields{}
	readers := []io.Reader{}
	var size int64
	for n := first; n < end; n++ {
		id, slot, input := t.Sources[n], "original", TbSuffix(t.Names[n])
		if t.Done > 0 {
			id, slot = x.ID, t.WorkSlot(recipe, t.Done-1, n)
			for _, prev := range recipe.Steps[:t.Done] {
				input, _ = TbNext(input, prev)
			}
		}
		if step.Op == "timeline" {
			ext = "json"
		} else {
			ext, _ = TbNext(input, step)
		}
		f := &tbPartReader{ctx: ctx, db: s.Db, owner: x.Owner}
		if e := s.Db.QueryRowContext(ctx, `SELECT id,total FROM lifeos_file WHERE app='toolbox' AND owner=$1 AND item=$2 AND slot=$3 AND checksum<>''`, x.Owner, id, slot).Scan(&f.id, &f.remaining); e != nil {
			return nil, "Original or previous result unavailable"
		}
		size += f.remaining
		if size > limit {
			return nil, "Combined input exceeds 96 MiB"
		}
		inputs = append(inputs, platform.Fields{"size": f.remaining, "ext": input})
		readers = append(readers, f)
	}
	// Older processors must reject this operation instead of interpreting
	// visible-page coordinates against the full sheet of a cropped PDF.
	if step.Op == "redact" && step.Args["frame"] == "visible" {
		step.Op = "redactview"
	}
	header, e := json.Marshal(platform.Fields{"files": inputs, "step": step, "ext": ext})
	if e != nil || len(header) >= 65535 {
		return nil, "Too many parameters"
	}
	header = append(header, '\n')
	body := io.MultiReader(append([]io.Reader{bytes.NewReader(header)}, readers...)...)
	req, e := http.NewRequestWithContext(ctx, "POST", endpoint+"/step", body)
	if e != nil {
		return nil, "Processing service unavailable"
	}
	req.ContentLength = size + int64(len(header))
	req.Header.Set("Authorization", "Bearer "+os.Getenv("LIFEOS_TOOLBOX_KEY"))
	client := &http.Client{Transport: &http.Transport{DisableCompression: true, DisableKeepAlives: true}, Timeout: 208 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return nil, "Processing service unreachable or timed out"
	}
	if res.StatusCode != 200 || res.ContentLength < 1 || res.ContentLength > limit {
		res.Body.Close()
		if res.StatusCode == 408 {
			return nil, "Step timed out"
		}
		if res.StatusCode == 422 && step.Op == "aax" {
			return nil, "Only unprotected AAX is supported. Check the file format, duration and output size."
		}
		if res.StatusCode == 422 {
			return nil, "Check the file, options and output size. No verified result was produced"
		}
		return nil, "Processing service unavailable"
	}
	return res, ""
}

func tbWrite(a platform.AppRequest, id, slot string, res *http.Response) (string, error) {
	f, e := a.BeginFile(id, slot, platform.RandomID(), res.ContentLength)
	if e != nil {
		return "", e
	}
	sum := sha256.New()
	buf := make([]byte, platform.AppChunk)
	for f.Received < f.Size {
		part := buf[:min(platform.AppChunk, f.Size-f.Received)]
		if _, e = io.ReadFull(res.Body, part); e != nil {
			return "", e
		}
		if e = a.WriteFile(f, part); e != nil {
			return "", e
		}
		sum.Write(part)
		f.Received += int64(len(part))
	}
	head, err := a.ReadFilePart(f, 0)
	if err != nil {
		return "", err
	}
	hash := hex.EncodeToString(sum.Sum(nil))
	return hash, a.PublishFile(f, tbPreviewMIME(head), hash)
}

func TbQuality(header string, n int64) string {
	var mode, rate, edge int
	if _, e := fmt.Sscanf(header, "%d %d %d", &mode, &rate, &edge); e != nil {
		return ""
	}
	details := ""
	switch mode {
	case 0:
		details = "Original bytes preserved"
	case 1:
		details = "PDF lossless stream compression"
		if rate > 0 {
			details = fmt.Sprintf("Eligible PDF images at JPEG quality %d, text layer retained", rate)
		}
	case 2:
		details = fmt.Sprintf("JPEG quality %d, long edge %d px", rate, edge)
	case 3:
		details = fmt.Sprintf("Target audio %d kb/s, video %d kb/s", rate, edge)
	default:
		return ""
	}
	return fmt.Sprintf("%s · %d bytes", details, n)
}

func TbProcess(s *platform.Server, ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	x, j, e := tbClaim(s, ctx)
	if e != nil {
		return false
	}
	workers := []string{os.Getenv("LIFEOS_TOOLBOX_WORKER")}
	if j.Checkpointed && len(j.Tasks) > 1 && tbCombineAt(j.Recipe) < 0 {
		workers = tbWorkers(ctx)
	}
	type stepResult struct {
		index int
		res   *http.Response
		msg   string
	}
	replies := make(chan stepResult)
	pending := 0
	for i, t := range j.Tasks {
		if t.Error != "" || t.Done >= len(j.Recipe.Steps) {
			continue
		}
		address := workers[pending]
		pending++
		go func() {
			res, msg := tbRequestAt(s, ctx, x, t, j.Recipe, address)
			select {
			case replies <- stepResult{i, res, msg}:
			case <-ctx.Done():
				if res != nil {
					res.Body.Close()
				}
			}
		}()
		if pending == len(workers) {
			break
		}
	}
	if pending == 0 {
		return false
	}
	// A remote pause, cancellation or restart revokes the lease while parsing.
	go func() {
		timer := time.NewTicker(3 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				var current bool
				e := s.Db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM lifeos_item WHERE id=$1 AND owner=$2 AND app='toolbox' AND parent='running')", x.ID, x.Owner).Scan(&current)
				if e == nil && !current {
					cancel()
					return
				}
			}
		}
	}()
	lease := x
	for pending > 0 {
		select {
		case <-ctx.Done():
			return false
		case reply := <-replies:
			pending--
			if !tbCommitStep(s, ctx, &lease, &j, reply.index, reply.res, reply.msg, pending > 0) {
				return false
			}
		}
	}
	return true
}

func tbCommitStep(s *platform.Server, ctx context.Context, lease *platform.AppItem, j *TbJob, index int, res *http.Response, msg string, more bool) bool {
	x := *lease
	task := &j.Tasks[index]
	if res != nil {
		defer res.Body.Close()
	}
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return false
	}
	defer tx.Rollback()
	a, e := tbMember(ctx, tx, x.Owner)
	if e != nil {
		return false
	}
	cur, e := a.Get(x.ID, true)
	if e != nil || cur.Version != x.Version {
		return false
	}
	final := task.Done+1 == len(j.Recipe.Steps)
	if msg == "" {
		slot := task.WorkSlot(j.Recipe, task.Done, task.Cursor)
		if final {
			slot = task.Slot
		}
		if _, e = tx.ExecContext(ctx, "SAVEPOINT output"); e != nil {
			return false
		}

		// A rollback must also restore the previous checkpoint. Completed inputs
		// remain separately addressable until the ordered combine commits.
		if task.Done > 0 {
			if task.Done == tbCombineAt(j.Recipe) {
				_, e = tx.ExecContext(ctx, "DELETE FROM lifeos_file WHERE app='toolbox' AND item=$1 AND owner=$2 AND slot LIKE 'working-%'", x.ID, a.ID)
			} else {
				_, e = tx.ExecContext(ctx, "DELETE FROM lifeos_file WHERE app='toolbox' AND item=$1 AND owner=$2 AND slot=$3", x.ID, a.ID, task.WorkSlot(j.Recipe, task.Done-1, task.Cursor))
			}
			if e != nil {
				return false
			}
		}
		hash, err := tbWrite(a, x.ID, slot, res)
		if err == nil {
			step := j.Recipe.Steps[task.Done]
			if step.Op == "size_limit" {
				task.Warning = TbQuality(res.Header.Get("X-LifeOS-Quality"), res.ContentLength)
				if res.ContentLength >= TbTargetBytes(step) {
					task.Warning = "Above target at the selected quality. Relax the quality or size limit. " + task.Warning
				}
			}
			task.Advance(j.Recipe)
			if final {
				task.Bytes = res.ContentLength
				task.SHA = hash
			}
		} else {
			if _, e = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT output"); e != nil {
				return false
			}
			var p platform.Problem
			msg = "Result interrupted. Retry this file"
			if errors.As(err, &p) && p.Code == 413 {
				msg = p.Text
			}
		}
	}
	if msg != "" {
		task.Error = TbFind(j.Recipe.Steps[task.Done].Op).Label + " · " + msg
	}
	failed, pending := 0, 0
	for _, t := range j.Tasks {
		if t.Error != "" {
			failed++
		} else if t.Done < len(j.Recipe.Steps) {
			pending++
		}
	}
	j.Status = "queued"
	if more {
		j.Status = "running"
	}
	if pending == 0 {
		j.Status = "complete"
		if failed > 0 {
			j.Status = "partial"
		}
		if failed == len(j.Tasks) {
			j.Status = "failed"
		}
		if e = activity.Notice(a, "job-"+j.Status, x.ID+"-"+strconv.Itoa(x.Version)); e != nil {
			return false
		}
	}
	next, e := tbSaveJob(a, x, *j)
	if e != nil || tx.Commit() != nil {
		return false
	}
	*lease = next
	return true
}

// Stream a stored ZIP with an explicit manifest. No duplicate copy on disk,
// and every chunk retains the same session and policy checks as an individual download.
func TbArchive(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	session, e := s.AppSession(ctx, tx, r, "toolbox")
	if e != nil {
		return nil, e
	}
	if e = session.Check(); e != nil {
		return nil, e
	}
	a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: session}
	x, e := a.Get(r.PathValue("id"), false)
	if e != nil {
		return nil, e
	}
	if x.Kind != "job" || !x.Owned {
		return nil, platform.Missing
	}
	var job TbJob
	if e = json.Unmarshal(x.Data, &job); e != nil {
		return nil, e
	}
	streams := map[string]*platform.AppStream{}
	for _, t := range job.Tasks {
		if t.Bytes == 0 {
			continue
		}
		ticket, e := a.Ticket(x.ID, t.Slot, false)
		if e != nil {
			return nil, e
		}
		path := ticket["path"].(string)
		streams[t.Slot] = &platform.AppStream{Ctx: ctx, Db: s.Db, App: a.App, Owner: a.ID, Session: a.Session, Id: ticket["file"].(string), Size: t.Bytes, Token: platform.Digest(path[len("/api/v1/toolbox/file/"):]), Index: -1}
	}
	if len(streams) == 0 {
		return nil, platform.Bad("No verified outputs yet")
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename=\"toolbox-results.zip\"")
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	z := zip.NewWriter(w)
	for _, t := range job.Tasks {
		f := streams[t.Slot]
		if f == nil {
			continue
		}
		part, e := z.CreateHeader(&zip.FileHeader{Name: t.Name, Method: zip.Store})
		if e != nil {
			return nil, nil
		}
		h := sha256.New()
		if n, e := io.Copy(io.MultiWriter(part, h), f); e != nil || n != t.Bytes || hex.EncodeToString(h.Sum(nil)) != t.SHA {
			return nil, nil
		}
	}
	manifest, e := z.Create("manifest.json")
	// Omit recipe parameters, which can include original text or form values.
	if e == nil && json.NewEncoder(manifest).Encode(platform.Fields{"title": job.Recipe.Title, "status": job.Status, "files": job.Tasks}) == nil {
		_ = z.Close()
	}
	return nil, nil
}

// A preview never creates a job, persists PCM or adds a download to history.
// Recheck access after the worker finishes without holding the account lock.
var tbTimelineSlot = make(chan struct{}, 1)

var tbPreviews sync.Map

type tbPreviewKey struct {
	server           *platform.Server
	owner, id, nonce string
}

func TbTimeline(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	var req struct {
		ID     string `json:"id"`
		Nonce  string `json:"nonce"`
		Cancel bool   `json:"cancel"`
	}
	if e := platform.Decode(r, &req); e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(r.Context(), 28*time.Second)
	defer cancel()
	lookup := func() (platform.AppItem, error) {
		var item platform.AppItem
		tx, e := s.Db.BeginTx(ctx, nil)
		if e != nil {
			return item, e
		}
		defer tx.Rollback()
		session, e := s.AppSession(ctx, tx, r, "toolbox")
		if e != nil {
			return item, e
		}
		if e = session.Check(); e != nil {
			return item, e
		}
		a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: session}
		item, e = a.Get(req.ID, false)
		if e != nil {
			return item, e
		}
		if item.Kind != "source" || !item.Owned {
			return item, platform.Missing
		}
		return item, tx.Commit()
	}
	item, e := lookup()
	if e != nil {
		return nil, e
	}
	if req.Nonce != "" && !syncdatamodel.HeadKey.MatchString(req.Nonce) {
		return nil, platform.Bad("Check the preview request")
	}
	key := tbPreviewKey{s, item.Owner, item.ID, req.Nonce}
	if req.Cancel {
		if req.Nonce == "" {
			return nil, platform.Bad("Choose an active preview")
		}
		if fn, ok := tbPreviews.Load(key); ok {
			fn.(context.CancelFunc)()
		}
		return platform.Fields{"cancelled": true}, nil
	}
	var src TbSource
	if e = json.Unmarshal(item.Data, &src); e != nil {
		return nil, e
	}
	kind := tbType(TbSuffix(src.Name))
	if kind != "video" && kind != "audio" || src.Size > tbLimit {
		return nil, platform.Bad("Select an audio or video file up to 96 MiB")
	}
	if !tbReady() {
		return nil, platform.Problem{Code: 503, Text: "Timeline service is offline. Use the time fields."}
	}
	select {
	case tbTimelineSlot <- struct{}{}:
		defer func() { <-tbTimelineSlot }()
	default:
		return nil, platform.Problem{Code: 429, Text: "Another preview is running. Retry shortly."}
	}
	if req.Nonce != "" {
		tbPreviews.Store(key, cancel)
		defer tbPreviews.Delete(key)
	}
	res, msg := tbStepRequest(s, ctx, item, tbTask{Sources: []string{item.ID}, Names: []string{src.Name}}, TbRecipe{Steps: []TbStep{{Op: "timeline", Args: map[string]string{}}}})
	if res == nil {
		return nil, platform.Bad("Timeline unavailable. Use a clip up to two hours or edit the time fields. " + msg)
	}
	defer res.Body.Close()
	var preview struct {
		Seconds float64 `json:"seconds"`
		Peaks   []int   `json:"peaks"`
		Strip   string  `json:"strip"`
	}
	if res.ContentLength > 300000 || json.NewDecoder(io.LimitReader(res.Body, 300000)).Decode(&preview) != nil || preview.Seconds <= 0 || preview.Seconds > 7200 || len(preview.Peaks) != 0 && len(preview.Peaks) != 256 || len(preview.Strip) > 270000 {
		return nil, platform.Bad("Invalid timeline")
	}
	for _, peak := range preview.Peaks {
		if peak < 0 || peak > 32768 {
			return nil, platform.Bad("Invalid audio sample")
		}
	}
	latest, e := lookup()
	if e != nil {
		return nil, e
	}
	if item.Version != latest.Version || item.Owner != latest.Owner {
		return nil, platform.Missing
	}
	w.Header().Set("Cache-Control", "no-store")
	return preview, nil
}
