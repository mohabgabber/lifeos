package research

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	academymodel "lifeos/backend/academy/model"
	"lifeos/backend/internal/platform"
	"lifeos/backend/packages"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Decrypt a bounded window of the archive. One large PDF should not force the
// entire collection into memory or a plaintext temporary directory.
type researchReader struct {
	a     platform.AppRequest
	f     platform.AppFile
	n     int64
	data  []byte
	reads int
}

func (r *researchReader) ReadAt(dst []byte, off int64) (int, error) {
	if off < 0 {
		return 0, io.ErrUnexpectedEOF
	}
	pos := 0
	for len(dst) > 0 {
		if off >= r.f.Size {
			return pos, io.EOF
		}
		part := off / platform.AppChunk
		if part != r.n || r.data == nil {
			r.reads++
			if r.reads > 2048 {
				return pos, platform.Bad("Archive is too fragmented")
			}
			var sealed []byte
			if e := r.a.Tx.QueryRowContext(r.a.Ctx, "SELECT sealed FROM lifeos_file_part WHERE app=$1 AND file_id=$2 AND part=$3", r.a.App, r.f.ID, part).Scan(&sealed); e != nil {
				return pos, e
			}
			block, e := platform.AppSeal(r.a.App, r.a.ID, platform.FileAAD(r.f.ID, part), sealed, false)
			if e != nil || len(block) != int(min(platform.AppChunk, r.f.Size-part*platform.AppChunk)) {
				return pos, io.ErrUnexpectedEOF
			}
			r.n, r.data = part, block
		}
		size := copy(dst, r.data[off%platform.AppChunk:])
		off += int64(size)
		dst = dst[size:]
		pos += size
	}
	return pos, nil
}

var researchPath = regexp.MustCompile(`^sources/[a-zA-Z0-9_-]{1,100}\.(pdf|txt)$`)

var researchPDFDeny = regexp.MustCompile(`(?i)/(JavaScript|JS|Launch|OpenAction|AA|RichMedia|EmbeddedFiles?|Filespec|XFA|AcroForm|SubmitForm|GoToR|ImportData|Encrypt|ObjStm|URI|Sound|Movie|3D|Collection)\b|/[a-zA-Z0-9]*#[a-fA-F0-9]{2}`)

var researchPDFPage = regexp.MustCompile(`/Type\s*/Page\b`)

var researchXref = regexp.MustCompile(`startxref\s+([0-9]+)\s+%%EOF\s*$`)

var researchKinds = []string{"documents", "authors", "passages", "claims", "terms", "references", "edges", "exhibits"}

type researchOriginal struct {
	sha   string
	pages int
	issue string
}

type researchBundle struct {
	m         researchManifest
	originals map[string]researchOriginal
	papers    map[string]*ResearchPaper
	Rows      []ResearchRow `json:"-"`
	records   map[string][]byte
}

func ResearchSource(name string, data []byte) (researchOriginal, error) {
	v := researchOriginal{sha: fmt.Sprintf("%x", sha256.Sum256(data))}
	if strings.HasSuffix(name, ".txt") {
		if !utf8.Valid(data) || bytes.Contains(data, []byte{0}) || len(bytes.TrimSpace(data)) == 0 {
			return v, platform.Bad("Supply UTF-8 source text")
		}
		v.pages = 1 + bytes.Count(data, []byte{12})
	} else {
		if researchPDFDeny.Match(data) {
			return v, platform.Bad("Use a flattened static PDF without active content, encrypted objects or object streams")
		}
		ref := researchXref.FindSubmatch(data)
		if bytes.HasPrefix(data, []byte("%PDF-")) && len(ref) > 0 && bytes.Contains(data, []byte("/Catalog")) {
			at, e := strconv.Atoi(string(ref[1]))
			if e == nil && at >= 0 && at < len(data) && bytes.HasPrefix(data[at:], []byte("xref")) {
				v.pages = len(researchPDFPage.FindAllIndex(data, 10001))
			}
		}
	}
	if v.pages < 1 || v.pages > 10000 {
		v.issue = "Malformed or unsupported source pagination"
	}
	return v, nil
}

func researchReadFile(f *zip.File) ([]byte, error) {
	rc, e := f.Open()
	if e != nil {
		return nil, platform.Bad("Cannot open an archive entry")
	}
	defer rc.Close()
	data, e := io.ReadAll(io.LimitReader(rc, int64(f.UncompressedSize64)+1))
	if e != nil || uint64(len(data)) != f.UncompressedSize64 {
		return nil, platform.Bad("Entry length or integrity check failed")
	}
	return data, nil
}

func ResearchUnpack(reader io.ReaderAt, size int64) (*researchBundle, error) {
	z, e := zip.NewReader(reader, size)
	if e != nil || len(z.File) < 4 || len(z.File) > 540 {
		return nil, platform.Bad("Choose a research package with up to 500 documents")
	}
	b := &researchBundle{records: map[string][]byte{}, originals: map[string]researchOriginal{}, papers: map[string]*ResearchPaper{}}
	files := map[string]*zip.File{}
	var total, recordSize uint64
	for _, f := range z.File {
		isRecord := strings.HasPrefix(f.Name, "records/") && strings.HasSuffix(f.Name, ".jsonl") && slices.Contains(researchKinds, strings.TrimSuffix(strings.TrimPrefix(f.Name, "records/"), ".jsonl"))
		if !f.Mode().IsRegular() || f.Flags&1 != 0 || files[f.Name] != nil || (!isRecord && f.Name != "manifest.json" && !researchPath.MatchString(f.Name)) || f.UncompressedSize64 > 48<<20 || f.UncompressedSize64 > 220*(1+f.CompressedSize64) {
			return nil, platform.Bad("Invalid package entry, path or expansion")
		}
		if isRecord || f.Name == "manifest.json" {
			recordSize += f.UncompressedSize64
		}
		total += f.UncompressedSize64
		if total > 512<<20 || recordSize > 24<<20 || f.Name == "manifest.json" && f.UncompressedSize64 > 512<<10 {
			return nil, platform.Bad("Package exceeds the expanded size limit")
		}
		files[f.Name] = f
	}
	if files["manifest.json"] == nil {
		return nil, platform.Bad("Missing manifest.json")
	}
	raw, e := researchReadFile(files["manifest.json"])
	m := &b.m
	if e != nil || !academymodel.StrictData(raw, m) || m.Destination != nil && (!packages.StoredPackageHeader(reader, files["manifest.json"]) || !packages.UnambiguousManifest(raw)) || !m.Compatible("research") || m.Schema != "lifeos.research/1" || !academymodel.LearnID.MatchString(m.Package) || !academymodel.LearnText(m.Title, 240) || m.Revision < 1 || m.Revision > 100000000 || len(m.Files) != len(files)-1 || !academymodel.LearnText(m.Locale, 24) || len(m.Preparation.Report) > 16000 || len(m.Preparation.Failures) > 500 {
		return nil, platform.Bad("Check the schema, title, package ID, revision, report and file list")
	}
	delete(files, "manifest.json")
	for _, entry := range m.Files {
		f, ok := files[entry.Path]
		if !ok || int64(f.UncompressedSize64) != entry.Bytes {
			return nil, platform.Bad("Manifest paths or byte counts do not match")
		}
		delete(files, entry.Path)
		data, e := researchReadFile(f)
		if e != nil {
			return nil, e
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != entry.SHA {
			return nil, platform.Bad("A file does not match its SHA-256 digest")
		}
		if strings.HasPrefix(entry.Path, "sources/") {
			v, e := ResearchSource(entry.Path, data)
			if e != nil {
				return nil, e
			}
			b.originals[entry.Path] = v
		} else {
			b.records[strings.TrimSuffix(strings.TrimPrefix(entry.Path, "records/"), ".jsonl")] = data
		}
	}
	if len(m.Counts) != len(researchKinds) || len(b.records) != len(researchKinds) {
		return nil, platform.Bad("Include each record file and its exact count, using empty files for empty sets")
	}
	return b, b.link()
}

func researchRecords[T any](b *researchBundle, kind string, ids map[string]string, fn func(T) (string, bool)) error {
	n := 0
	for line := range bytes.Lines(b.records[kind]) {
		n++
		var v T
		if len(line) > 512<<10 || !academymodel.StrictData(line, &v) || n > 60000 {
			return platform.Bad(fmt.Sprintf("Invalid %s record at line %d", kind, n))
		}
		id, ok := fn(v)
		if !ok || !academymodel.LearnID.MatchString(id) || ids[id] != "" {
			return platform.Bad(fmt.Sprintf("Check %s line %d for invalid fields, duplicate IDs or unresolved anchors", kind, n))
		}
		ids[id] = kind
	}
	if count, ok := b.m.Counts[kind]; !ok || count != n {
		return platform.Bad("Incorrect count for " + kind)
	}
	return nil
}

func (b *researchBundle) link() error {
	ids := map[string]string{}
	authors := map[string]researchAuthor{}
	used := map[string]bool{}
	terms := map[string]researchTerm{}
	anchors := map[string]ResearchPassage{}
	owners := map[string][]string{}
	seen := map[string]string{}
	row := map[string]int{}
	if e := researchRecords(b, "authors", ids, func(v researchAuthor) (string, bool) {
		authors[v.ID] = v
		return v.ID, academymodel.LearnText(v.Name, 300) && len(v.Affiliation) <= 600 && len(v.Identifier) < 256
	}); e != nil {
		return e
	}
	if e := researchRecords(b, "documents", ids, func(v ResearchDocument) (string, bool) {
		original, ok := b.originals[v.Path]
		if !ok || used[v.Path] || len(b.Rows) >= 500 || !academymodel.LearnText(v.Title, 512) || len(v.Authors) > 120 || len(v.Topics) > 80 || v.Year < 0 || v.Year > 9999 || len(v.DOI) > 300 || len(v.Labels) > 10000 {
			return "", false
		}
		used[v.Path] = true
		p := &ResearchPaper{Doc: v, SHA: original.sha}
		r := ResearchRow{ID: v.ID, Title: v.Title, Pages: original.pages, SHA: original.sha, Exclude: original.issue, Warnings: []string{}}
		if id := seen[original.sha]; id != "" {
			r.Exclude = "Duplicate of " + id
		} else if r.Exclude == "" {
			seen[original.sha] = v.ID
		}
		if len(v.Labels) > 0 && len(v.Labels) != original.pages {
			r.Warnings = append(r.Warnings, "Printed page labels do not match the original")
		}
		if v.DOI == "" || len(v.Authors) == 0 || v.Publication == "" || v.Year == 0 {
			r.Warnings = append(r.Warnings, "Incomplete citation metadata")
		}
		for _, a := range v.Authors {
			if authors[a].ID == "" {
				return "", false
			}
			p.Authors = append(p.Authors, authors[a])
		}
		for _, t := range v.Topics {
			if !academymodel.LearnText(t, 128) {
				return "", false
			}
		}
		b.papers[v.ID] = p
		row[v.ID] = len(b.Rows)
		b.Rows = append(b.Rows, r)
		owners[v.ID] = []string{v.ID}
		return v.ID, true
	}); e != nil {
		return e
	}
	if len(b.Rows) < 1 || len(used) != len(b.originals) {
		return platform.Bad("List each original exactly once in documents.jsonl")
	}
	if e := researchRecords(b, "passages", ids, func(v ResearchPassage) (string, bool) {
		p := b.papers[v.Source]
		if p == nil || v.Page < 1 || v.Page > 10000 || !academymodel.LearnText(v.Text, 32000) || len(v.Section) > 360 || v.Start < 0 || v.End < v.Start || len(v.Box) != 0 && len(v.Box) != 4 {
			return "", false
		}
		for _, n := range v.Box {
			if n < 0 || n > 1 {
				return "", false
			}
		}
		r := &b.Rows[row[v.Source]]
		if v.Page > r.Pages && r.Exclude == "" {
			r.Exclude = "A passage points outside the original"
		}
		if v.OCR && !slices.Contains(r.Warnings, "Review OCR text") {
			r.Warnings = append(r.Warnings, "Review OCR text")
		}
		anchors[v.ID] = v
		owners[v.ID] = []string{v.Source}
		p.Passages = append(p.Passages, v)
		return v.ID, true
	}); e != nil {
		return e
	}
	valid := func(k string) bool { return b.papers[k] != nil && b.Rows[row[k]].Exclude == "" }
	for i, r := range b.Rows {
		if len(b.papers[r.ID].Passages) == 0 && r.Exclude == "" {
			b.Rows[i].Exclude = "Missing source passages"
		}
	}
	if e := researchRecords(b, "terms", ids, func(v researchTerm) (string, bool) {
		if !academymodel.LearnText(v.Name, 180) || len(v.Aliases) > 40 || len(v.Anchors) == 0 || len(v.Anchors) > 100 || len(v.Simple)+len(v.Technical) > 6400 {
			return "", false
		}
		for _, t := range v.Aliases {
			if !academymodel.LearnText(t, 180) {
				return "", false
			}
		}
		for _, a := range v.Anchors {
			p := anchors[a]
			if p.ID == "" {
				return "", false
			}
			if !slices.Contains(owners[v.ID], p.Source) {
				owners[v.ID] = append(owners[v.ID], p.Source)
			}
		}
		terms[v.ID] = v
		return v.ID, true
	}); e != nil {
		return e
	}
	if e := researchRecords(b, "claims", ids, func(v ResearchClaim) (string, bool) {
		p := b.papers[v.Source]
		if p == nil || !academymodel.LearnText(v.Text, 12000) || len(v.Anchors) < 1 || len(v.Anchors) > 50 || len(v.Terms) > 32 || !academymodel.LearnText(v.Rationale, 4000) || !slices.Contains([]string{"supports", "contradicts", "qualifies", "cites"}, v.Status) || !slices.Contains([]string{"reported", "synthesis", "illustration"}, v.Provenance) {
			return "", false
		}
		for _, k := range v.Anchors {
			if anchors[k].Source != v.Source {
				return "", false
			}
		}
		for _, k := range v.Terms {
			if terms[k].ID == "" || !slices.Contains(owners[k], v.Source) {
				return "", false
			}
		}
		owners[v.ID] = []string{v.Source}
		p.Claims = append(p.Claims, v)
		return v.ID, true
	}); e != nil {
		return e
	}
	if e := researchRecords(b, "references", ids, func(v ResearchReference) (string, bool) {
		p := b.papers[v.Source]
		if p == nil || !academymodel.LearnText(v.Citation, 2600) || v.Target != "" && b.papers[v.Target] == nil {
			return "", false
		}
		if valid(v.Target) && valid(v.Source) {
			b.papers[v.Target].Backlinks = append(b.papers[v.Target].Backlinks, v)
		} else {
			v.Target = ""
		}
		p.References = append(p.References, v)
		owners[v.ID] = []string{v.Source}
		return v.ID, true
	}); e != nil {
		return e
	}
	if e := researchRecords(b, "exhibits", ids, func(v researchExhibit) (string, bool) {
		p := b.papers[v.Source]
		if p == nil || anchors[v.Anchor].Source != v.Source || !academymodel.LearnText(v.Title, 340) || !slices.Contains([]string{"figure", "table", "equation"}, v.Kind) || len(v.LaTeX) > 4000 {
			return "", false
		}
		p.Exhibits = append(p.Exhibits, v)
		owners[v.ID] = []string{v.Source}
		return v.ID, true
	}); e != nil {
		return e
	}
	links := 0
	if e := researchRecords(b, "edges", ids, func(v researchEdge) (string, bool) {
		if len(owners[v.From]) == 0 || len(owners[v.To]) == 0 || v.To == v.From || !academymodel.LearnText(v.Relation, 100) || len(v.Rationale) > 500 {
			return "", false
		}
		var targets []string
		for _, key := range []string{v.From, v.To} {
			for _, owner := range owners[key] {
				if !valid(owner) {
					return v.ID, true
				}
				if !slices.Contains(targets, owner) {
					targets = append(targets, owner)
				}
			}
		}
		links += len(targets)
		if links > 50000 || len(targets) > 64 {
			return "", false
		}
		for _, owner := range targets {
			b.papers[owner].Edges = append(b.papers[owner].Edges, v)
		}
		return v.ID, true
	}); e != nil {
		return e
	}
	var termIDs []string
	for k := range terms {
		termIDs = append(termIDs, k)
	}
	slices.Sort(termIDs)
	for _, k := range termIDs {
		v := terms[k]
		for _, owner := range owners[k] {
			if !valid(owner) {
				continue
			}
			links += 1 + (len(v.Simple)+len(v.Technical)+len(strings.Join(v.Aliases, "")))/512
			if links > 80000 {
				return platform.Bad("Too many cross-document links")
			}
			local := v
			local.Anchors = nil
			for _, a := range v.Anchors {
				if anchors[a].Source == owner {
					local.Anchors = append(local.Anchors, a)
				} else if !valid(anchors[a].Source) {
					local.Simple = ""
					local.Technical = ""
				}
			}
			b.papers[owner].Terms = append(b.papers[owner].Terms, local)
		}
	}
	total := 0
	for i, r := range b.Rows {
		if !valid(r.ID) {
			continue
		}
		raw, err := json.Marshal(b.papers[r.ID])
		total += len(raw)
		if err != nil || len(raw) > 2<<20 || total > 48<<20 {
			return platform.Bad("Reduce the linked record data to 2 MiB per source and 48 MiB in total")
		}
		b.Rows[i].Hash = fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	return nil
}
