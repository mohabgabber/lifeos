package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

var researchSlots = make(chan struct{}, 1)

const researchOps = "library resume begin chunk finish approve rollback rebuild remove backup search paper changes citations original entry restore"

func (s *server) researchRoutes(register func(string, endpoint)) {
	s.registerApp(register, "research", strings.Fields(researchOps), researchAPI)
}
func researchBatchOf(x appItem) (researchBatch, error) {
	var b researchBatch
	if !x.Owned || x.Kind != "archive" {
		return b, missing
	}
	e := json.Unmarshal(x.Data, &b)
	return b, e
}
func researchArchive(a appRequest, id string) (appItem, researchBatch, error) {
	x, e := a.get(id, false)
	if e != nil {
		return x, researchBatch{}, e
	}
	b, e := researchBatchOf(x)
	return x, b, e
}
func researchArchives(a appRequest) ([]appItem, error) {
	rows, e := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.owner=$2 AND i.kind='archive' ORDER BY i.created DESC LIMIT 101", a.App, a.ID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	list := []appItem{}
	for rows.Next() {
		v, e := a.readItem(rows)
		if e != nil {
			return nil, e
		}
		list = append(list, v)
	}
	return list, rows.Err()
}
func researchAPI(a appRequest, op string, r *http.Request) (any, error) {
	if op == "chunk" {
		return a.chunk(r)
	}
	var in researchInput
	if e := decode(r, &in); e != nil {
		return nil, e
	}
	if op == "approve" || op == "finish" || op == "rebuild" || op == "original" {
		select {
		case researchSlots <- struct{}{}:
			defer func() { <-researchSlots }()
		default:
			return nil, problem{429, "An archive is in use. Try again shortly."}
		}
	}
	state, s, e := researchLoad(a)
	if e != nil {
		return nil, e
	}
	switch op {
	case "search":
		return researchSearch(a, s, in)
	case "entry", "restore":
		return researchWrite(a, state, s, in, op)
	case "resume", "paper", "changes", "citations", "original":
		live := false
		for _, id := range s.Active {
			if id == in.ID {
				live = true
				break
			}
		}
		if !live {
			return nil, missing
		}
		p, e := researchPaperFor(a, in.ID, in.Source)
		if e != nil {
			return nil, e
		}
		if op == "resume" {
			x, e := a.personal("paper-position", in.ID)
			if e != nil {
				return nil, e
			}
			_, e = a.save(x, fields{"source": p.Doc.ID})
			return done, e
		}
		_, b, e := researchArchive(a, in.ID)
		if e != nil {
			return nil, e
		}
		if op == "citations" {
			return researchCitations(p, b, in)
		}
		if op == "paper" || op == "changes" {
			var older *researchDocument
			if b.Previous != "" {
				// Only compare the stored predecessor of this active paper. The client
				// cannot supply an arbitrary historical archive or another member's ID.
				if _, prior, err := researchArchive(a, b.Previous); err == nil && prior.Package == b.Package && prior.Status == "published" && prior.Revision < b.Revision {
					if before, err := researchPaperFor(a, b.Previous, in.Source); err == nil && before.Doc.ID == p.Doc.ID {
						older = &before.Doc
						if op == "changes" {
							if in.Offset < 0 || in.Offset > 1_000_000 {
								return nil, bad("Choose a page of changes")
							}
							return comparePapers(before, p, prior.Revision, in.Offset), nil
						}
					}
				}
			}
			if op == "changes" {
				return nil, missing
			}
			return fields{"batch": in.ID, "package_id": b.Package, "revision": b.Revision, "paper": p, "previous": older}, nil
		}
		f, e := a.file(b.File)
		if e != nil {
			return nil, e
		}
		if f.item != in.ID || f.Checksum != b.SHA {
			return nil, missing
		}
		z, e := zip.NewReader(&researchReader{a: a, f: f}, f.Size)
		if e != nil {
			return nil, e
		}
		for _, zf := range z.File {
			if zf.Name != p.Doc.Path {
				continue
			}
			data, e := researchReadFile(zf)
			if e != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != p.SHA {
				return nil, bad("Could not verify this original")
			}
			return fields{"name": zf.Name, "bytes": data, "sha256": p.SHA}, nil
		}
		return nil, missing
	case "library":
		list, e := researchArchives(a)
		if e != nil {
			return nil, e
		}
		used, e := a.usage()
		return fields{"items": list, "active": s.Active, "entries": s.Entries, "version": state.Version, "used": used, "quotaMB": a.Quota}, e
	case "begin":
		if !learnText(in.Name, 380) || strings.ContainsAny(in.Name, "/\\") || (!strings.HasSuffix(strings.ToLower(in.Name), ".lifeos-research") && !strings.HasSuffix(strings.ToLower(in.Name), ".lifeos")) || in.Size < 1 || in.Size > 256<<20 {
			return nil, bad("Select a .lifeos archive up to 256 MiB")
		}
		list, e := researchArchives(a)
		if e != nil {
			return nil, e
		}
		b := researchBatch{Name: in.Name, Bytes: in.Size, Status: "quarantined"}
		x, e := a.save(appItem{Kind: "archive", Audience: "private"}, b)
		if e != nil {
			return nil, e
		}
		f, e := a.beginFile(x.ID, "archive", in.Fingerprint, in.Size)
		if e != nil {
			return nil, e
		}
		if f.item != x.ID {
			e = a.erase(x.ID, x.Version)
		} else {
			if len(list) >= 100 {
				return nil, bad("Remove an inactive archive before adding more")
			}
			b.File = f.ID
			_, e = a.save(x, b)
		}
		return packageBegin(a, f, e)
	case "finish":
		return researchFinish(a, s, in)
	}
	x, b, e := researchArchive(a, in.ID)
	if e != nil {
		return nil, e
	}
	if op == "backup" {
		if b.Status != "published" {
			return nil, missing
		}
		return a.ticket(x.ID, "archive", false)
	}
	if x.Version != in.Version {
		return nil, problem{409, "Refresh the review before making changes"}
	}
	switch op {
	case "remove":
		if s.Active[b.Package] == x.ID {
			return nil, bad("Switch revisions before removing this active batch")
		}
		return done, a.erase(x.ID, x.Version)
	case "approve":
		if b.Status != "preview" || s.Active[b.Package] != b.Previous {
			return nil, problem{409, "The active collection changed. Review a fresh upload."}
		}
		if b.Previous != "" {
			_, old, e := researchArchive(a, b.Previous)
			if e != nil {
				return nil, e
			}
			if old.Revision >= b.Revision {
				return nil, bad("Choose a higher package revision")
			}
		}
		// Only one immutable generation can claim a package revision.
		list, e := researchArchives(a)
		if e != nil {
			return nil, e
		}
		for _, other := range list {
			v, e := researchBatchOf(other)
			if e != nil {
				return nil, e
			}
			if v.Status == "published" && v.Package == b.Package && v.Revision == b.Revision {
				return nil, problem{409, "This revision has already been published"}
			}
		}
		fallthrough
	case "rebuild":
		if op == "rebuild" && b.Status != "published" {
			return nil, missing
		}
		f, e := a.file(b.File)
		if e != nil {
			return nil, e
		}
		if f.item != x.ID || f.Checksum != b.SHA {
			return nil, missing
		}
		bundle, e := researchUnpack(&researchReader{a: a, f: f}, f.Size)
		if e != nil {
			return nil, e
		}
		if e = researchIndex(a, x.ID, bundle); e != nil {
			return nil, e
		}
		if op == "rebuild" {
			return done, nil
		}
		b.Status = "published"
		if _, e = a.save(x, b); e != nil {
			return nil, e
		}
	case "rollback":
		if b.Status != "published" || in.Checksum != s.Active[b.Package] {
			return nil, problem{409, "Refresh before changing the active revision"}
		}
		var available bool
		if e = a.tx.QueryRowContext(a.ctx, "SELECT EXISTS(SELECT FROM research_index WHERE owner=$1 AND batch=$2 AND item='aliases')", a.ID, x.ID).Scan(&available); e != nil {
			return nil, e
		}
		if !available {
			return nil, bad("Rebuild this revision before switching")
		}
	default:
		return nil, missing
	}
	// The index, archive and active pointer commit together or roll back together.
	s.Active[b.Package] = x.ID
	_, e = a.save(state, s)
	return done, e
}

func researchFinish(a appRequest, s researchState, in researchInput) (any, error) {
	f, e := a.file(in.ID)
	if e != nil {
		return nil, e
	}
	x, b, e := researchArchive(a, f.item)
	if e != nil {
		return nil, e
	}
	if f.ID != b.File || f.Slot != "archive" || b.Status != "quarantined" {
		return nil, missing
	}
	_, sum, e := a.inspectFile(f, 0)
	if e != nil {
		return nil, e
	}
	fail := func(message string) (any, error) {
		b.Status = "failed"
		b.Message = message
		return a.save(x, b)
	}
	if in.Checksum != "" && sum != in.Checksum {
		return fail("The uploaded file does not match the selected archive. Remove it and retry.")
	}
	b.SHA = sum
	bundle, e := researchUnpack(&researchReader{a: a, f: f}, f.Size)
	if e != nil {
		var p problem
		if errors.As(e, &p) {
			return fail(p.text)
		}
		return nil, e
	}
	m := bundle.m
	if strings.HasSuffix(strings.ToLower(b.Name), ".lifeos") && m.Destination == nil {
		return fail("Missing LifeOS destination")
	}
	b.Package = m.Package
	b.Title = m.Title
	b.Revision = m.Revision
	b.Counts = m.Counts
	b.Rows = bundle.rows
	b.Previous = s.Active[m.Package]
	b.Report = researchClip(strings.Join(append([]string{m.Preparation.Report}, m.Preparation.Failures...), "\n"), 16000)
	list, e := researchArchives(a)
	if e != nil {
		return nil, e
	}
	b.Status = "preview"
	old := map[string]string{}
	for _, other := range list {
		if other.ID == x.ID {
			continue
		}
		v, e := researchBatchOf(other)
		if e != nil {
			return nil, e
		}
		if v.Package != b.Package || v.Status != "published" && v.Status != "preview" {
			continue
		}
		if v.Revision == m.Revision {
			if v.SHA == sum {
				if e = a.erase(x.ID, x.Version); e != nil {
					return nil, e
				}
				return fields{"duplicate": true, "id": other.ID}, nil
			}
			return fail("A different archive already uses this revision. Increase the revision before importing.")
		}
		if other.ID == b.Previous {
			if v.Revision >= b.Revision {
				return fail("A newer revision is active. Use the revision history to switch.")
			}
			for _, r := range v.Rows {
				if r.Exclude == "" {
					old[r.ID] = r.Hash
				}
			}
		}
	}
	count := 0
	for i, r := range b.Rows {
		if r.Exclude != "" {
			b.Rows[i].Change = "excluded"
			continue
		}
		count++
		update := "new"
		if prev, ok := old[r.ID]; ok {
			if prev == r.Hash {
				update = "unchanged"
			} else {
				update = "updated"
			}
		}
		b.Rows[i].Change = update
		delete(old, r.ID)
	}
	for k := range old {
		b.Removed = append(b.Removed, k)
	}
	slices.Sort(b.Removed)
	if count == 0 {
		return fail("No valid sources were found. Check the review report.")
	}
	if e = a.publishFile(f, "application/zip", sum); e != nil {
		return nil, e
	}
	return a.save(x, b)
}

func researchWrite(a appRequest, x appItem, s researchState, in researchInput, op string) (any, error) {
	if in.Version != x.Version {
		return nil, problem{409, "Notebook changed. Refresh before saving."}
	}
	adding := []researchEntry{in.Entry}
	if op == "restore" {
		adding = in.Entries
		if len(adding) > 500 {
			return nil, bad("Choose a smaller notebook")
		}
	}
	for _, v := range adding {
		index := slices.IndexFunc(s.Entries, func(q researchEntry) bool { return q.ID == v.ID })
		if op == "restore" && index >= 0 {
			continue
		}
		if v.Kind == "remove" && op == "entry" {
			if index < 0 {
				return nil, missing
			}
			s.Entries = slices.Delete(s.Entries, index, index+1)
			continue
		}
		if !slices.Contains([]string{"note", "highlight", "review", "collection", "query", "correction"}, v.Kind) || !learnText(v.Title, 320) || len(v.Text) > 60000 || v.ID != "" && !learnID.MatchString(v.ID) || v.Kind == "query" && v.Query == nil {
			return nil, bad("Check the entry type, title and content")
		}
		if v.Query != nil {
			if raw, _ := json.Marshal(v.Query); len(raw) > 3000 {
				return nil, bad("Choose a shorter saved search")
			}
		}
		if v.Source != "" {
			if !learnID.MatchString(v.Package) || !learnID.MatchString(v.Source) || v.Anchor != "" && !learnID.MatchString(v.Anchor) || len(v.SHA) > 64 {
				return nil, bad("Check the source reference")
			}
			if op == "entry" && index < 0 {
				batch := s.Active[v.Package]
				if batch == "" {
					return nil, missing
				}
				p, e := researchPaperFor(a, batch, v.Source)
				if e != nil {
					return nil, e
				}
				if v.SHA != "" && v.SHA != p.SHA || v.Anchor != "" && !slices.ContainsFunc(p.Passages, func(p researchPassage) bool { return p.ID == v.Anchor }) {
					return nil, problem{409, "The source anchor changed"}
				}
				v.SHA = p.SHA
			}
		} else {
			v.Package = ""
			v.Anchor = ""
			v.SHA = ""
		}
		if index >= 0 {
			old := s.Entries[index]
			v.Package = old.Package
			v.Source = old.Source
			v.SHA = old.SHA
			v.Anchor = old.Anchor
		} else if op != "restore" || v.ID == "" {
			v.ID = randomID()
		}
		v.Changed = time.Now().UTC().Format(time.RFC3339)
		if index >= 0 {
			s.Entries[index] = v
		} else {
			s.Entries = append(s.Entries, v)
		}
	}
	if len(s.Entries) > 500 {
		return nil, bad("Export or remove some notes before adding more")
	}
	_, e := a.save(x, s)
	if e == nil && op == "entry" && in.Entry.ID == "" && (in.Entry.Kind == "note" || in.Entry.Kind == "highlight" || in.Entry.Kind == "review") {
		reward, err := a.studyReward("research", in.Entry.Title+"/"+in.Entry.Text, 1)
		if reward != nil || err != nil {
			return fields{"ok": true, "studyAward": reward}, err
		}
	}
	return done, e
}
