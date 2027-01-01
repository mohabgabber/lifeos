package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
)

var learningSlots = make(chan bool, 2)

func learnBegin(a appRequest, in learnInput) (appFile, error) {
	if !learnText(in.Name, 380) || in.Size <= 0 || in.Size > 2<<30 || strings.ContainsAny(in.Name, "/\\") {
		return appFile{}, bad("Choose a named file up to 2 GiB")
	}
	x, e := a.save(appItem{Kind: "upload", Audience: "private"}, learnUpload{Name: in.Name, Status: "Uploading"})
	if e != nil {
		return appFile{}, e
	}
	f, e := a.beginFile(x.ID, "original", in.Fingerprint, in.Size)
	if e != nil {
		return f, e
	}
	if f.item != x.ID {
		e = a.erase(x.ID, x.Version)
	}
	return f, e
}
func learnFetch(a appRequest, in learnInput) (any, error) {
	if a.Restricted {
		return nil, forbidden
	}
	u, e := podcastURL(in.URL)
	if e != nil {
		return nil, bad("Use a public HTTPS course download link")
	}
	name := path.Base(u.Path)
	var f appFile
	if in.ID != "" {
		f, e = a.file(in.ID)
		if e != nil {
			return nil, e
		}
		if f.Checksum != "" || f.Slot != "original" {
			return nil, missing
		}
	}
	const amount = 4 * appChunk
	offset := f.Received
	if f.Size > 0 && offset == f.Size {
		return f, nil
	}
	h := http.Header{}
	h.Set("Range", fmt.Sprintf("bytes=%d-%d", offset, offset+amount-1))
	e = podcastRead(a.ctx, podcastOrigin{URL: u.String()}, h, func(r *http.Response) error {
		if r.StatusCode == 304 {
			return bad("Download unavailable")
		}
		var start, end, total int64
		if r.StatusCode == 206 {
			if _, err := fmt.Sscanf(r.Header.Get("Content-Range"), "bytes %d-%d/%d", &start, &end, &total); err != nil || start != offset || total <= offset || end != min(total, offset+amount)-1 {
				return bad("The source returned an incomplete byte range")
			}
		} else {
			total = r.ContentLength
			if total <= 0 || total > 32<<20 || offset != 0 {
				return bad("For a large link, the source must support byte ranges. Upload the file instead.")
			}
			end = total - 1
		}
		if title, e := url.PathUnescape(name); e == nil {
			name = title
		}
		fingerprint := digest(in.URL + "|" + r.Header.Get("ETag") + "|" + r.Header.Get("Last-Modified"))
		if f.ID == "" {
			var err error
			f, err = learnBegin(a, learnInput{Name: name, Size: total, Fingerprint: fingerprint})
			if err != nil {
				return err
			}
			if f.Received > 0 {
				return nil
			}
		} else {
			var known string
			if err := a.tx.QueryRowContext(a.ctx, "SELECT fingerprint FROM lifeos_file WHERE app=$1 AND id=$2", a.App, f.ID).Scan(&known); err != nil {
				return err
			}
			proof, err := appProof(a.App, a.ID, "upload/original", fmt.Sprint(fingerprint, "/", total))
			if err != nil {
				return err
			}
			if proof != known {
				return bad("The link or file changed. Discard the partial import first.")
			}
		}
		for f.Received <= end {
			part := make([]byte, min(int64(appChunk), f.Size-f.Received))
			if _, err := io.ReadFull(r.Body, part); err != nil {
				return bad("The file was interrupted. Resume from the same link.")
			}
			if err := a.writeFile(f, part); err != nil {
				return err
			}
			f.Received += int64(len(part))
		}
		return nil
	})
	if e == podcastUnavailable {
		return nil, bad("The course link could not be opened. Check access or upload the file.")
	}
	return f, e
}
func learnSummary(c learnCourse, mimes map[string]string, sum string, size int64) learnHeader {
	initialDue := 0
	var deck learnDeck
	deck.hideDuplicates(c.Cards)
	for _, card := range c.Cards {
		if card.Lesson == "" && !deck.Hidden[card.ID] {
			initialDue++
			if card.Reverse {
				initialDue++
			}
		}
	}
	return learnHeader{InitialDue: &initialDue, Title: c.Title, Summary: c.Summary, Package: c.Package, Revision: c.Revision, Lessons: len(c.Lessons), Cards: len(c.Cards), Questions: len(c.Questions), Mimes: mimes, Checksum: sum, Bytes: size}
}
func learnStatus(x appItem, h learnHeader) (string, learnHeader, error) {
	var old learnHeader
	if x.Version == 0 {
		return "New", old, nil
	}
	if e := json.Unmarshal(x.Data, &old); e != nil {
		return "", old, e
	}
	if old.Checksum == h.Checksum {
		return "Duplicate", old, nil
	}
	if h.Revision <= old.Revision {
		return "Conflict", old, nil
	}
	return "Update", old, nil
}

func learnImport(a appRequest, op string, in learnInput) (any, error) {
	if op == "begin" {
		f, e := learnBegin(a, in)
		if strings.HasSuffix(strings.ToLower(in.Name), ".lifeos") || strings.HasSuffix(strings.ToLower(in.Name), ".lifeos-course") {
			return packageBegin(a, f, e)
		}
		return fields{"id": f.ID, "item": f.item, "chunkBytes": appChunk, "received": f.Received}, e
	}
	if op == "fetch" {
		return learnFetch(a, in)
	}
	if op == "cancel" {
		x, e := a.get(in.ID, true)
		if e != nil {
			return nil, e
		}
		if !x.Owned || x.Kind != "upload" {
			return nil, missing
		}
		return done, a.erase(x.ID, in.Version)
	}
	select {
	case learningSlots <- true:
		defer func() { <-learningSlots }()
	default:
		return nil, problem{429, "Another course is importing. Try again shortly."}
	}
	var upload appItem
	var f appFile
	var data learnBundle
	var checksum string
	var err error
	var source string
	var size int64
	enhancing := op == "enhance"
	if enhancing {
		if in.ID == "" || in.Version < 1 {
			return nil, missing
		}
		op = "save"
		in.Course = &learnCourse{}
	}
	if op == "save" {
		if in.Course == nil {
			return nil, bad("Supply course content")
		}
		data.Course = *in.Course
		if in.ID == "" {
			data.Course.Revision = 1
			if data.Course.Package == "" {
				data.Course.Package = randomID()
			}
			data.Mimes = map[string]string{}
		} else {
			current, e := a.get(in.ID, true)
			if e != nil {
				return nil, e
			}
			if !current.Owned || current.Kind != "course" || current.Version != in.Version {
				return nil, problem{409, "Reload the latest course before editing"}
			}
			var old learnHeader
			if e = json.Unmarshal(current.Data, &old); e != nil {
				return nil, e
			}
			snap, e := learnVersion(a, old.Snapshot)
			if e != nil {
				return nil, e
			}
			if enhancing {
				if err = guardUpgrade(a, in.ID); err != nil {
					return nil, err
				}
				switch in.Action {
				case "preview":
					_, drafts, e := enhanceAcademy(snap, nil, false)
					return fields{"drafts": drafts, "reversible": old.Enhanced}, e
				case "apply":
					data.Course, _, err = enhanceAcademy(snap, in.Sources, true)
					if err != nil {
						return nil, err
					}
				case "revert":
					if !old.Enhanced || old.Previous == "" {
						return nil, bad("Only the latest guided upgrade can be reversed")
					}
					prev, e := learnVersion(a, old.Previous)
					if e != nil {
						return nil, e
					}
					if prev.Course.Package != old.Package {
						return nil, missing
					}
					data.Course = prev.Course
				default:
					return nil, bad("Preview the proposed changes first")
				}
			}
			data.Course.Package = old.Package
			data.Course.Revision = old.Revision + 1
			// Existing answer keys never need to round trip through an editor.
			if !enhancing {
				data.Course.Questions = append(snap.Course.Questions, data.Course.Questions...)
			}
			data.Mimes = old.Mimes
			size = old.Bytes
			source = old.Snapshot
		}
		if err = data.Course.validate(data.Mimes); err != nil {
			return nil, err
		}
		raw, _ := json.Marshal(data.Course)
		checksum = digest(string(raw))
	} else {
		f, err = a.file(in.ID)
		if err != nil {
			return nil, err
		}
		upload, err = a.get(f.item, true)
		if err != nil {
			return nil, err
		}
		if upload.Kind != "upload" || !upload.Owned || f.Checksum != "" {
			return nil, missing
		}
		var staged learnUpload
		if err = json.Unmarshal(upload.Data, &staged); err != nil {
			return nil, err
		}
		if op == "publish" && (staged.Header.Checksum == "" || in.Checksum != staged.Header.Checksum || upload.Version != in.Version) {
			return nil, problem{409, "Refresh the import preview"}
		}
		data, checksum, err = courseUpload(a, f, staged.Name)
		if err != nil {
			return nil, err
		}
		if in.Checksum != "" && in.Checksum != checksum {
			return nil, bad("The upload checksum does not match")
		}
		size = f.Size
	}
	h := learnSummary(data.Course, data.Mimes, checksum, size)
	current, err := a.personal("course", h.Package)
	if err != nil {
		return nil, err
	}
	status, old, err := learnStatus(current, h)
	if err != nil {
		return nil, err
	}
	if data.Merge && status == "Update" {
		previous, loadErr := learnVersion(a, old.Snapshot)
		if loadErr != nil {
			return nil, loadErr
		}
		sources, mergeErr := mergeCourse(previous, &data)
		if mergeErr != nil {
			return nil, mergeErr
		}
		h = learnSummary(data.Course, data.Mimes, checksum, size+old.Bytes)
		h.Sources = sources
	}
	if op == "finish" {
		var previous learnUpload
		if err = json.Unmarshal(upload.Data, &previous); err != nil {
			return nil, err
		}
		preview := learnUpload{Name: previous.Name, Header: h, Status: status}
		preview.Header.Previous = old.Snapshot
		return a.save(upload, preview)
	}
	if status == "Duplicate" || status == "Conflict" || op == "save" && current.ID != in.ID && current.Version > 0 {
		return nil, problem{409, "That course already exists. Use a newer revision."}
	}
	if op == "publish" {
		var reviewed learnUpload
		if err = json.Unmarshal(upload.Data, &reviewed); err != nil {
			return nil, err
		}
		if reviewed.Header.Previous != old.Snapshot {
			return nil, problem{409, "The library changed. Refresh the import preview."}
		}
	}
	h.Snapshot = randomID()
	h.Previous = old.Snapshot
	if enhancing {
		h.Enhanced = in.Action == "apply"
		h.EvidenceFrom = old.EvidenceFrom
		if h.EvidenceFrom == 0 {
			h.EvidenceFrom = old.Revision
		}
	}
	if source != "" {
		h.Sources = old.Sources
		h.Media = old.Media
		if h.Media == "" {
			h.Media = source
		}
	}
	snap := learnSnapshot{Header: h, Course: data.Course}
	if _, err = a.save(appItem{ID: h.Snapshot, Kind: "snapshot", Audience: "private", Parent: current.ID}, snap); err != nil {
		return nil, err
	}
	if data.Mimes["original"] != "" && source == "" {
		if _, err = a.tx.ExecContext(a.ctx, "UPDATE lifeos_file SET item=$1 WHERE app=$2 AND owner=$3 AND id=$4", h.Snapshot, a.App, a.ID, f.ID); err != nil {
			return nil, err
		}
		f.item = h.Snapshot
		if err = a.publishFile(f, data.Mimes["original"], checksum); err != nil {
			return nil, err
		}
	}
	if upload.ID != "" {
		if err = a.erase(upload.ID, upload.Version); err != nil {
			return nil, err
		}
	}
	for name, bytes := range data.Files {
		if err = storeAppAsset(a, h.Snapshot, name, data.Mimes[name], bytes); err != nil {
			return nil, err
		}
	}
	if current.Version > 0 {
		if err = a.reviseStudyTimes(current.ID, data.Course); err != nil {
			return nil, err
		}
	}
	if in.RetainReviews && current.Version == 0 {
		for start := 0; start < len(data.Reviews); start += 250 {
			if _, e := a.save(appItem{Kind: "reviews", Parent: current.ID, Audience: "private"}, data.Reviews[start:min(start+250, len(data.Reviews))]); e != nil {
				return nil, e
			}
		}
	}
	return a.save(current, h)
}
