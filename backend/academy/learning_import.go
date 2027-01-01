package academy

import (
	"encoding/json"
	"fmt"
	"io"
	academymodel "lifeos/backend/academy/model"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	musicservice "lifeos/backend/music/service"
	"lifeos/backend/packages"
	"net/http"
	"net/url"
	"path"
	"strings"
)

func learnFetch(a platform.AppRequest, in academymodel.LearnInput) (any, error) {
	if a.Restricted {
		return nil, platform.Forbidden
	}
	u, e := musicmodel.PodcastURL(in.URL)
	if e != nil {
		return nil, platform.Bad("Use a public HTTPS course download link")
	}
	name := path.Base(u.Path)
	var f platform.AppFile
	if in.ID != "" {
		f, e = a.File(in.ID)
		if e != nil {
			return nil, e
		}
		if f.Checksum != "" || f.Slot != "original" {
			return nil, platform.Missing
		}
	}
	const amount = 4 * platform.AppChunk
	offset := f.Received
	if f.Size > 0 && offset == f.Size {
		return f, nil
	}
	h := http.Header{}
	h.Set("Range", fmt.Sprintf("bytes=%d-%d", offset, offset+amount-1))
	e = musicservice.PodcastRead(a.Ctx, musicmodel.PodcastOrigin{URL: u.String()}, h, func(r *http.Response) error {
		if r.StatusCode == 304 {
			return platform.Bad("Download unavailable")
		}
		var start, end, total int64
		if r.StatusCode == 206 {
			if _, err := fmt.Sscanf(r.Header.Get("Content-Range"), "bytes %d-%d/%d", &start, &end, &total); err != nil || start != offset || total <= offset || end != min(total, offset+amount)-1 {
				return platform.Bad("The source returned an incomplete byte range")
			}
		} else {
			total = r.ContentLength
			if total <= 0 || total > 32<<20 || offset != 0 {
				return platform.Bad("For a large link, the source must support byte ranges. Upload the file instead.")
			}
			end = total - 1
		}
		if title, e := url.PathUnescape(name); e == nil {
			name = title
		}
		fingerprint := platform.Digest(in.URL + "|" + r.Header.Get("ETag") + "|" + r.Header.Get("Last-Modified"))
		if f.ID == "" {
			var err error
			f, err = academymodel.LearnBegin(a, academymodel.LearnInput{Name: name, Size: total, Fingerprint: fingerprint})
			if err != nil {
				return err
			}
			if f.Received > 0 {
				return nil
			}
		} else {
			var known string
			if err := a.Tx.QueryRowContext(a.Ctx, "SELECT fingerprint FROM lifeos_file WHERE app=$1 AND id=$2", a.App, f.ID).Scan(&known); err != nil {
				return err
			}
			proof, err := platform.AppProof(a.App, a.ID, "upload/original", fmt.Sprint(fingerprint, "/", total))
			if err != nil {
				return err
			}
			if proof != known {
				return platform.Bad("The link or file changed. Discard the partial import first.")
			}
		}
		for f.Received <= end {
			part := make([]byte, min(int64(platform.AppChunk), f.Size-f.Received))
			if _, err := io.ReadFull(r.Body, part); err != nil {
				return platform.Bad("The file was interrupted. Resume from the same link.")
			}
			if err := a.WriteFile(f, part); err != nil {
				return err
			}
			f.Received += int64(len(part))
		}
		return nil
	})
	if e == musicmodel.PodcastUnavailable {
		return nil, platform.Bad("The course link could not be opened. Check access or upload the file.")
	}
	return f, e
}

func learnImport(a platform.AppRequest, op string, in academymodel.LearnInput) (any, error) {
	if op == "begin" {
		f, e := academymodel.LearnBegin(a, in)
		if strings.HasSuffix(strings.ToLower(in.Name), ".lifeos") || strings.HasSuffix(strings.ToLower(in.Name), ".lifeos-course") {
			return packages.PackageBegin(a, f, e)
		}
		return platform.Fields{"id": f.ID, "item": f.Item, "chunkBytes": platform.AppChunk, "received": f.Received}, e
	}
	if op == "fetch" {
		return learnFetch(a, in)
	}
	if op == "cancel" {
		x, e := a.Get(in.ID, true)
		if e != nil {
			return nil, e
		}
		if !x.Owned || x.Kind != "upload" {
			return nil, platform.Missing
		}
		return platform.Done, a.Erase(x.ID, in.Version)
	}
	select {
	case academymodel.LearningSlots <- true:
		defer func() { <-academymodel.LearningSlots }()
	default:
		return nil, platform.Problem{Code: 429, Text: "Another course is importing. Try again shortly."}
	}
	var upload platform.AppItem
	var f platform.AppFile
	var data academymodel.LearnBundle
	var checksum string
	var err error
	var source string
	var size int64
	enhancing := op == "enhance"
	if enhancing {
		if in.ID == "" || in.Version < 1 {
			return nil, platform.Missing
		}
		op = "save"
		in.Course = &academymodel.LearnCourse{}
	}
	if op == "save" {
		if in.Course == nil {
			return nil, platform.Bad("Supply course content")
		}
		data.Course = *in.Course
		if in.ID == "" {
			data.Course.Revision = 1
			if data.Course.Package == "" {
				data.Course.Package = platform.RandomID()
			}
			data.Mimes = map[string]string{}
		} else {
			current, e := a.Get(in.ID, true)
			if e != nil {
				return nil, e
			}
			if !current.Owned || current.Kind != "course" || current.Version != in.Version {
				return nil, platform.Problem{Code: 409, Text: "Reload the latest course before editing"}
			}
			var old academymodel.LearnHeader
			if e = json.Unmarshal(current.Data, &old); e != nil {
				return nil, e
			}
			snap, e := academymodel.LearnVersion(a, old.Snapshot)
			if e != nil {
				return nil, e
			}
			if enhancing {
				if err = academymodel.GuardUpgrade(a, in.ID); err != nil {
					return nil, err
				}
				switch in.Action {
				case "preview":
					_, drafts, e := academymodel.EnhanceAcademy(snap, nil, false)
					return platform.Fields{"drafts": drafts, "reversible": old.Enhanced}, e
				case "apply":
					data.Course, _, err = academymodel.EnhanceAcademy(snap, in.Sources, true)
					if err != nil {
						return nil, err
					}
				case "revert":
					if !old.Enhanced || old.Previous == "" {
						return nil, platform.Bad("Only the latest guided upgrade can be reversed")
					}
					prev, e := academymodel.LearnVersion(a, old.Previous)
					if e != nil {
						return nil, e
					}
					if prev.Course.Package != old.Package {
						return nil, platform.Missing
					}
					data.Course = prev.Course
				default:
					return nil, platform.Bad("Preview the proposed changes first")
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
		if err = data.Course.Validate(data.Mimes); err != nil {
			return nil, err
		}
		raw, _ := json.Marshal(data.Course)
		checksum = platform.Digest(string(raw))
	} else {
		f, err = a.File(in.ID)
		if err != nil {
			return nil, err
		}
		upload, err = a.Get(f.Item, true)
		if err != nil {
			return nil, err
		}
		if upload.Kind != "upload" || !upload.Owned || f.Checksum != "" {
			return nil, platform.Missing
		}
		var staged academymodel.LearnUpload
		if err = json.Unmarshal(upload.Data, &staged); err != nil {
			return nil, err
		}
		if op == "publish" && (staged.Header.Checksum == "" || in.Checksum != staged.Header.Checksum || upload.Version != in.Version) {
			return nil, platform.Problem{Code: 409, Text: "Refresh the import preview"}
		}
		data, checksum, err = courseUpload(a, f, staged.Name)
		if err != nil {
			return nil, err
		}
		if in.Checksum != "" && in.Checksum != checksum {
			return nil, platform.Bad("The upload checksum does not match")
		}
		size = f.Size
	}
	h := academymodel.LearnSummary(data.Course, data.Mimes, checksum, size)
	current, err := a.Personal("course", h.Package)
	if err != nil {
		return nil, err
	}
	status, old, err := academymodel.LearnStatus(current, h)
	if err != nil {
		return nil, err
	}
	if data.Merge && status == "Update" {
		previous, loadErr := academymodel.LearnVersion(a, old.Snapshot)
		if loadErr != nil {
			return nil, loadErr
		}
		sources, mergeErr := academymodel.MergeCourse(previous, &data)
		if mergeErr != nil {
			return nil, mergeErr
		}
		h = academymodel.LearnSummary(data.Course, data.Mimes, checksum, size+old.Bytes)
		h.Sources = sources
	}
	if op == "finish" {
		var previous academymodel.LearnUpload
		if err = json.Unmarshal(upload.Data, &previous); err != nil {
			return nil, err
		}
		preview := academymodel.LearnUpload{Name: previous.Name, Header: h, Status: status}
		preview.Header.Previous = old.Snapshot
		return a.Save(upload, preview)
	}
	if status == "Duplicate" || status == "Conflict" || op == "save" && current.ID != in.ID && current.Version > 0 {
		return nil, platform.Problem{Code: 409, Text: "That course already exists. Use a newer revision."}
	}
	if op == "publish" {
		var reviewed academymodel.LearnUpload
		if err = json.Unmarshal(upload.Data, &reviewed); err != nil {
			return nil, err
		}
		if reviewed.Header.Previous != old.Snapshot {
			return nil, platform.Problem{Code: 409, Text: "The library changed. Refresh the import preview."}
		}
	}
	h.Snapshot = platform.RandomID()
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
	snap := academymodel.LearnSnapshot{Header: h, Course: data.Course}
	if _, err = a.Save(platform.AppItem{ID: h.Snapshot, Kind: "snapshot", Audience: "private", Parent: current.ID}, snap); err != nil {
		return nil, err
	}
	if data.Mimes["original"] != "" && source == "" {
		if _, err = a.Tx.ExecContext(a.Ctx, "UPDATE lifeos_file SET item=$1 WHERE app=$2 AND owner=$3 AND id=$4", h.Snapshot, a.App, a.ID, f.ID); err != nil {
			return nil, err
		}
		f.Item = h.Snapshot
		if err = a.PublishFile(f, data.Mimes["original"], checksum); err != nil {
			return nil, err
		}
	}
	if upload.ID != "" {
		if err = a.Erase(upload.ID, upload.Version); err != nil {
			return nil, err
		}
	}
	for name, bytes := range data.Files {
		if err = platform.StoreAppAsset(a, h.Snapshot, name, data.Mimes[name], bytes); err != nil {
			return nil, err
		}
	}
	if current.Version > 0 {
		if err = academymodel.ReviseStudyTimes(a, current.ID, data.Course); err != nil {
			return nil, err
		}
	}
	if in.RetainReviews && current.Version == 0 {
		for start := 0; start < len(data.Reviews); start += 250 {
			if _, e := a.Save(platform.AppItem{Kind: "reviews", Parent: current.ID, Audience: "private"}, data.Reviews[start:min(start+250, len(data.Reviews))]); e != nil {
				return nil, e
			}
		}
	}
	return a.Save(current, h)
}
