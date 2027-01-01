package research

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"lifeos/backend/academy"
	academymodel "lifeos/backend/academy/model"
	"lifeos/backend/internal/platform"
	"lifeos/backend/packages"
	"lifeos/backend/storage"
	"net/http"
	"slices"
	"strings"
	"time"
)

var researchSlots = make(chan struct{}, 1)

const researchOps = "library resume begin chunk finish approve rollback rebuild remove backup search paper changes citations original entry restore"

func ResearchRoutes(s *platform.Server, register func(string, platform.Endpoint)) {
	storage.RegisterApp(s, register, "research", strings.Fields(researchOps), researchAPI)
}

func ResearchBatchOf(x platform.AppItem) (ResearchBatch, error) {
	var b ResearchBatch
	if !x.Owned || x.Kind != "archive" {
		return b, platform.Missing
	}
	e := json.Unmarshal(x.Data, &b)
	return b, e
}

func researchArchive(a platform.AppRequest, id string) (platform.AppItem, ResearchBatch, error) {
	x, e := a.Get(id, false)
	if e != nil {
		return x, ResearchBatch{}, e
	}
	b, e := ResearchBatchOf(x)
	return x, b, e
}

func ResearchArchives(a platform.AppRequest) ([]platform.AppItem, error) {
	rows, e := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.kind='archive' ORDER BY i.created DESC LIMIT 101", a.App, a.ID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	list := []platform.AppItem{}
	for rows.Next() {
		v, e := a.ReadItem(rows)
		if e != nil {
			return nil, e
		}
		list = append(list, v)
	}
	return list, rows.Err()
}

func researchAPI(a platform.AppRequest, op string, r *http.Request) (any, error) {
	if op == "chunk" {
		return a.Chunk(r)
	}
	var in ResearchInput
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	if op == "approve" || op == "finish" || op == "rebuild" || op == "original" {
		select {
		case researchSlots <- struct{}{}:
			defer func() { <-researchSlots }()
		default:
			return nil, platform.Problem{Code: 429, Text: "An archive is in use. Try again shortly."}
		}
	}
	state, s, e := ResearchLoad(a)
	if e != nil {
		return nil, e
	}
	switch op {
	case "search":
		return ResearchSearch(a, s, in)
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
			return nil, platform.Missing
		}
		p, e := ResearchPaperFor(a, in.ID, in.Source)
		if e != nil {
			return nil, e
		}
		if op == "resume" {
			x, e := a.Personal("paper-position", in.ID)
			if e != nil {
				return nil, e
			}
			_, e = a.Save(x, platform.Fields{"source": p.Doc.ID})
			return platform.Done, e
		}
		_, b, e := researchArchive(a, in.ID)
		if e != nil {
			return nil, e
		}
		if op == "citations" {
			return ResearchCitations(p, b, in)
		}
		if op == "paper" || op == "changes" {
			var older *ResearchDocument
			if b.Previous != "" {
				// Only compare the stored predecessor of this active paper. The client
				// cannot supply an arbitrary historical archive or another member's ID.
				if _, prior, err := researchArchive(a, b.Previous); err == nil && prior.Package == b.Package && prior.Status == "published" && prior.Revision < b.Revision {
					if before, err := ResearchPaperFor(a, b.Previous, in.Source); err == nil && before.Doc.ID == p.Doc.ID {
						older = &before.Doc
						if op == "changes" {
							if in.Offset < 0 || in.Offset > 1_000_000 {
								return nil, platform.Bad("Choose a page of changes")
							}
							return ComparePapers(before, p, prior.Revision, in.Offset), nil
						}
					}
				}
			}
			if op == "changes" {
				return nil, platform.Missing
			}
			return platform.Fields{"batch": in.ID, "package_id": b.Package, "revision": b.Revision, "paper": p, "previous": older}, nil
		}
		f, e := a.File(b.File)
		if e != nil {
			return nil, e
		}
		if f.Item != in.ID || f.Checksum != b.SHA {
			return nil, platform.Missing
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
				return nil, platform.Bad("Could not verify this original")
			}
			return platform.Fields{"name": zf.Name, "bytes": data, "sha256": p.SHA}, nil
		}
		return nil, platform.Missing
	case "library":
		list, e := ResearchArchives(a)
		if e != nil {
			return nil, e
		}
		used, e := a.Usage()
		return platform.Fields{"items": list, "active": s.Active, "entries": s.Entries, "version": state.Version, "used": used, "quotaMB": a.Quota}, e
	case "begin":
		if !academymodel.LearnText(in.Name, 380) || strings.ContainsAny(in.Name, "/\\") || (!strings.HasSuffix(strings.ToLower(in.Name), ".lifeos-research") && !strings.HasSuffix(strings.ToLower(in.Name), ".lifeos")) || in.Size < 1 || in.Size > 256<<20 {
			return nil, platform.Bad("Select a .lifeos archive up to 256 MiB")
		}
		list, e := ResearchArchives(a)
		if e != nil {
			return nil, e
		}
		b := ResearchBatch{Name: in.Name, Bytes: in.Size, Status: "quarantined"}
		x, e := a.Save(platform.AppItem{Kind: "archive", Audience: "private"}, b)
		if e != nil {
			return nil, e
		}
		f, e := a.BeginFile(x.ID, "archive", in.Fingerprint, in.Size)
		if e != nil {
			return nil, e
		}
		if f.Item != x.ID {
			e = a.Erase(x.ID, x.Version)
		} else {
			if len(list) >= 100 {
				return nil, platform.Bad("Remove an inactive archive before adding more")
			}
			b.File = f.ID
			_, e = a.Save(x, b)
		}
		return packages.PackageBegin(a, f, e)
	case "finish":
		return researchFinish(a, s, in)
	}
	x, b, e := researchArchive(a, in.ID)
	if e != nil {
		return nil, e
	}
	if op == "backup" {
		if b.Status != "published" {
			return nil, platform.Missing
		}
		return a.Ticket(x.ID, "archive", false)
	}
	if x.Version != in.Version {
		return nil, platform.Problem{Code: 409, Text: "Refresh the review before making changes"}
	}
	switch op {
	case "remove":
		if s.Active[b.Package] == x.ID {
			return nil, platform.Bad("Switch revisions before removing this active batch")
		}
		return platform.Done, a.Erase(x.ID, x.Version)
	case "approve":
		if b.Status != "preview" || s.Active[b.Package] != b.Previous {
			return nil, platform.Problem{Code: 409, Text: "The active collection changed. Review a fresh upload."}
		}
		if b.Previous != "" {
			_, old, e := researchArchive(a, b.Previous)
			if e != nil {
				return nil, e
			}
			if old.Revision >= b.Revision {
				return nil, platform.Bad("Choose a higher package revision")
			}
		}
		// Only one immutable generation can claim a package revision.
		list, e := ResearchArchives(a)
		if e != nil {
			return nil, e
		}
		for _, other := range list {
			v, e := ResearchBatchOf(other)
			if e != nil {
				return nil, e
			}
			if v.Status == "published" && v.Package == b.Package && v.Revision == b.Revision {
				return nil, platform.Problem{Code: 409, Text: "This revision has already been published"}
			}
		}
		fallthrough
	case "rebuild":
		if op == "rebuild" && b.Status != "published" {
			return nil, platform.Missing
		}
		f, e := a.File(b.File)
		if e != nil {
			return nil, e
		}
		if f.Item != x.ID || f.Checksum != b.SHA {
			return nil, platform.Missing
		}
		bundle, e := ResearchUnpack(&researchReader{a: a, f: f}, f.Size)
		if e != nil {
			return nil, e
		}
		if e = researchIndex(a, x.ID, bundle); e != nil {
			return nil, e
		}
		if op == "rebuild" {
			return platform.Done, nil
		}
		b.Status = "published"
		if _, e = a.Save(x, b); e != nil {
			return nil, e
		}
	case "rollback":
		if b.Status != "published" || in.Checksum != s.Active[b.Package] {
			return nil, platform.Problem{Code: 409, Text: "Refresh before changing the active revision"}
		}
		var available bool
		if e = a.Tx.QueryRowContext(a.Ctx, "SELECT EXISTS(SELECT FROM research_index WHERE owner=$1 AND batch=$2 AND item='aliases')", a.ID, x.ID).Scan(&available); e != nil {
			return nil, e
		}
		if !available {
			return nil, platform.Bad("Rebuild this revision before switching")
		}
	default:
		return nil, platform.Missing
	}
	// The index, archive and active pointer commit together or roll back together.
	s.Active[b.Package] = x.ID
	_, e = a.Save(state, s)
	return platform.Done, e
}

func researchFinish(a platform.AppRequest, s researchState, in ResearchInput) (any, error) {
	f, e := a.File(in.ID)
	if e != nil {
		return nil, e
	}
	x, b, e := researchArchive(a, f.Item)
	if e != nil {
		return nil, e
	}
	if f.ID != b.File || f.Slot != "archive" || b.Status != "quarantined" {
		return nil, platform.Missing
	}
	_, sum, e := a.InspectFile(f, 0)
	if e != nil {
		return nil, e
	}
	fail := func(message string) (any, error) {
		b.Status = "failed"
		b.Message = message
		return a.Save(x, b)
	}
	if in.Checksum != "" && sum != in.Checksum {
		return fail("The uploaded file does not match the selected archive. Remove it and retry.")
	}
	b.SHA = sum
	bundle, e := ResearchUnpack(&researchReader{a: a, f: f}, f.Size)
	if e != nil {
		var p platform.Problem
		if errors.As(e, &p) {
			return fail(p.Text)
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
	b.Rows = bundle.Rows
	b.Previous = s.Active[m.Package]
	b.Report = ResearchClip(strings.Join(append([]string{m.Preparation.Report}, m.Preparation.Failures...), "\n"), 16000)
	list, e := ResearchArchives(a)
	if e != nil {
		return nil, e
	}
	b.Status = "preview"
	old := map[string]string{}
	for _, other := range list {
		if other.ID == x.ID {
			continue
		}
		v, e := ResearchBatchOf(other)
		if e != nil {
			return nil, e
		}
		if v.Package != b.Package || v.Status != "published" && v.Status != "preview" {
			continue
		}
		if v.Revision == m.Revision {
			if v.SHA == sum {
				if e = a.Erase(x.ID, x.Version); e != nil {
					return nil, e
				}
				return platform.Fields{"duplicate": true, "id": other.ID}, nil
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
	if e = a.PublishFile(f, "application/zip", sum); e != nil {
		return nil, e
	}
	return a.Save(x, b)
}

func researchWrite(a platform.AppRequest, x platform.AppItem, s researchState, in ResearchInput, op string) (any, error) {
	if in.Version != x.Version {
		return nil, platform.Problem{Code: 409, Text: "Notebook changed. Refresh before saving."}
	}
	adding := []researchEntry{in.Entry}
	if op == "restore" {
		adding = in.Entries
		if len(adding) > 500 {
			return nil, platform.Bad("Choose a smaller notebook")
		}
	}
	for _, v := range adding {
		index := slices.IndexFunc(s.Entries, func(q researchEntry) bool { return q.ID == v.ID })
		if op == "restore" && index >= 0 {
			continue
		}
		if v.Kind == "remove" && op == "entry" {
			if index < 0 {
				return nil, platform.Missing
			}
			s.Entries = slices.Delete(s.Entries, index, index+1)
			continue
		}
		if !slices.Contains([]string{"note", "highlight", "review", "collection", "query", "correction"}, v.Kind) || !academymodel.LearnText(v.Title, 320) || len(v.Text) > 60000 || v.ID != "" && !academymodel.LearnID.MatchString(v.ID) || v.Kind == "query" && v.Query == nil {
			return nil, platform.Bad("Check the entry type, title and content")
		}
		if v.Query != nil {
			if raw, _ := json.Marshal(v.Query); len(raw) > 3000 {
				return nil, platform.Bad("Choose a shorter saved search")
			}
		}
		if v.Source != "" {
			if !academymodel.LearnID.MatchString(v.Package) || !academymodel.LearnID.MatchString(v.Source) || v.Anchor != "" && !academymodel.LearnID.MatchString(v.Anchor) || len(v.SHA) > 64 {
				return nil, platform.Bad("Check the source reference")
			}
			if op == "entry" && index < 0 {
				batch := s.Active[v.Package]
				if batch == "" {
					return nil, platform.Missing
				}
				p, e := ResearchPaperFor(a, batch, v.Source)
				if e != nil {
					return nil, e
				}
				if v.SHA != "" && v.SHA != p.SHA || v.Anchor != "" && !slices.ContainsFunc(p.Passages, func(p ResearchPassage) bool { return p.ID == v.Anchor }) {
					return nil, platform.Problem{Code: 409, Text: "The source anchor changed"}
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
			v.ID = platform.RandomID()
		}
		v.Changed = time.Now().UTC().Format(time.RFC3339)
		if index >= 0 {
			s.Entries[index] = v
		} else {
			s.Entries = append(s.Entries, v)
		}
	}
	if len(s.Entries) > 500 {
		return nil, platform.Bad("Export or remove some notes before adding more")
	}
	_, e := a.Save(x, s)
	if e == nil && op == "entry" && in.Entry.ID == "" && (in.Entry.Kind == "note" || in.Entry.Kind == "highlight" || in.Entry.Kind == "review") {
		reward, err := academy.StudyReward(a, "research", in.Entry.Title+"/"+in.Entry.Text, 1)
		if reward != nil || err != nil {
			return platform.Fields{"ok": true, "studyAward": reward}, err
		}
	}
	return platform.Done, e
}
