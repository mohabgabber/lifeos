package cinema

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// One explicitly assigned, dedicated Transmission 4 instance. The process is
// outside LifeOS and only a read-only staging mount crosses the boundary.
// Preserve transferFor's ordinary-library boundary, including for legacy source imports.
func scopedTransfers(a cinemamodel.CinemaActor) *TransferClient {
	if !a.Hidden() {
		return TransferFor(a)
	}
	a.Proof = ""
	c := TransferFor(a)
	if c != nil {
		c.Label = "vault-" + strings.TrimPrefix(c.Label, "lifeos-")
		c.Concealed = true
	}
	return c
}

type TransferClient struct {
	Concealed                                          bool   `json:"-"`
	Address, username, password, Stage, Label, session string `json:"-"`
	verifying                                          map[string]time.Time
}

func TransferFor(a cinemamodel.CinemaActor) *TransferClient {
	if a.Hidden() || a.Restricted || a.Age < 18 || a.ID == "" || a.ID != os.Getenv("LIFEOS_TRANSMISSION_MEMBER") || a.Role == "" || a.Role != os.Getenv("LIFEOS_TRANSMISSION_ROLE") || os.Getenv("LIFEOS_TRANSMISSION_ENABLED") != "1" {
		return nil
	}
	c := &TransferClient{Address: os.Getenv("LIFEOS_TRANSMISSION_URL"), username: os.Getenv("LIFEOS_TRANSMISSION_USER"), password: os.Getenv("LIFEOS_TRANSMISSION_PASSWORD"), Stage: os.Getenv("LIFEOS_TRANSMISSION_STAGE")}
	u, e := url.Parse(c.Address)
	if e != nil || u.User != nil || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" || u.Path != "/transmission/rpc" || !(u.Scheme == "https" || u.Scheme == "http" && u.Host == "transmission:9091") || c.username == "" || len(c.password) < 16 || !filepath.IsAbs(c.Stage) || filepath.Clean(c.Stage) != c.Stage || filepath.Dir(c.Stage) == c.Stage {
		return nil
	}
	mac, err := cinemamodel.CinemaMAC(a.ID, "staging", c.Address)
	if err != nil {
		return nil
	}
	c.Label = fmt.Sprintf("lifeos-%x", mac[:16])
	return c
}

func (c *TransferClient) rpc(ctx context.Context, method string, args cinemamodel.TransferArgs, out any) error {
	data, err := json.Marshal(cinemamodel.TransferArgs{"method": method, "arguments": args})
	if err != nil {
		return cinemamodel.TransferUnavailable
	}
	transport := &http.Transport{DisableCompression: true, DisableKeepAlives: true, MaxResponseHeaderBytes: 32768}
	client := http.Client{Transport: transport, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for attempt := 0; attempt < 2; attempt++ {
		req, e := http.NewRequestWithContext(ctx, http.MethodPost, c.Address, bytes.NewReader(data))
		if e != nil {
			return cinemamodel.TransferUnavailable
		}
		req.SetBasicAuth(c.username, c.password)
		req.Header.Set("Content-Type", "application/json")
		if c.session != "" {
			req.Header.Set("X-Transmission-Session-Id", c.session)
		}
		res, e := client.Do(req)
		if e != nil {
			return cinemamodel.TransferUnavailable
		}
		if res.StatusCode == 409 {
			res.Body.Close()
			c.session = res.Header.Get("X-Transmission-Session-Id")
			if c.session == "" || len(c.session) > 256 {
				return cinemamodel.TransferUnavailable
			}
			continue
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return cinemamodel.TransferUnavailable
		}
		var response struct {
			Result    string
			Arguments json.RawMessage
		}
		raw, e := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		if e != nil || json.Unmarshal(raw, &response) != nil || response.Result != "success" {
			return platform.Problem{Code: 502, Text: "The transfer manager declined this request"}
		}
		if out != nil && json.Unmarshal(response.Arguments, out) != nil {
			return cinemamodel.TransferUnavailable
		}
		return nil
	}
	return cinemamodel.TransferUnavailable
}

func (c *TransferClient) owns(j cinemamodel.TransferJob) bool {
	return cinemamodel.TransferHash.MatchString(j.ID) && slices.Contains(j.Labels, c.Label) && strings.HasPrefix(j.Dir, "/stage/"+c.Label+"-") && path.Dir(j.Dir) == "/stage" && !strings.ContainsAny(j.Dir, ":\\")
}

// Polling needs only scalar progress. File selection and private import always
// read a full manifest and recheck the owning label and staging directory.
func (c *TransferClient) jobs(ctx context.Context, id string, brief bool) ([]cinemamodel.TransferJob, error) {
	var res struct{ Torrents []cinemamodel.TransferJob }
	fields := strings.Fields("hashString name labels downloadDir status error peersConnected queuePosition rateDownload rateUpload percentDone metadataPercentComplete downloadLimit uploadLimit downloadLimited uploadLimited leftUntilDone haveUnchecked haveValid")
	if !brief {
		fields = append(fields, "files", "wanted")
	}
	args := cinemamodel.TransferArgs{"fields": fields}
	if id != "" {
		if !cinemamodel.TransferHash.MatchString(id) {
			return nil, platform.Missing
		}
		args["ids"] = []string{id}
	}
	err := c.rpc(ctx, "torrent-get", args, &res)
	if err != nil {
		return nil, err
	}
	free, known := platform.StageFreeBytes(c.Stage)
	result := []cinemamodel.TransferJob{}
	for _, j := range res.Torrents {
		if !c.owns(j) || id != "" && j.ID != id || len(j.Files) != len(j.Wanted) {
			continue
		}
		j.Ready = j.Error == 0 && j.Status == 0 && j.Metadata == 1 && j.Remaining == 0 && j.Unchecked == 0 && j.Verified > 0 && j.Percent == 1
		j.StageAvailable = nil
		j.StageFull = false
		if known {
			j.StageAvailable = &free
			j.StageFull = j.BlockedByStage(free)
		}
		j.ImportSource = ""
		j.Collection = cinemamodel.CollectionKey(j)
		j.Phase = ""
		j.Outcomes = nil
		j.AutoClean = false
		j.Selected = 0
		j.RetryIn = 0
		j.Imported = 0
		j.Skipped = 0
		if j.Ready {
			j.ImportSource = cinemamodel.StagedPrefix + j.ID
		}
		if brief {
			j.Files = nil
			j.Wanted = nil
		}
		result = append(result, j)
	}
	return result, nil
}

func (c *TransferClient) Manage(ctx context.Context, t cinemamodel.TransferAction) (any, error) {
	id := t.ID
	// Adding must still enforce the quota across the entire queue.
	if t.Action == "add" || t.Action == "schedule" {
		id = ""
	}
	jobs, err := c.jobs(ctx, id, t.Action == "progress")
	if err != nil {
		return nil, err
	}
	switch t.Action {
	case "list", "progress":
		for i := range jobs {
			jobs[i].Dir = ""
			jobs[i].Labels = nil
		}
		return cinemamodel.TransferArgs{"jobs": jobs}, nil
	case "add":
		if !t.Confirm || len(jobs) >= 40 || (t.Magnet == "") == (t.Metainfo == "") {
			return nil, platform.Bad("Choose one torrent file or magnet link. Limit 40 transfers.")
		}
		if n, ok := platform.StageFreeBytes(c.Stage); ok && n < cinemamodel.StageReserve {
			return nil, cinemamodel.StageFull
		}
		args := cinemamodel.TransferArgs{"download-dir": "/stage/" + c.Label + "-" + platform.RandomID(), "labels": []string{c.Label}, "paused": true}
		if t.Magnet != "" {
			u, e := url.Parse(t.Magnet)
			if e != nil || len(t.Magnet) > 8192 || u.Scheme != "magnet" || u.Host != "" || u.Opaque != "" || u.Path != "" || u.User != nil || u.Fragment != "" || !cinemamodel.MagnetHash.MatchString(u.Query().Get("xt")) {
				return nil, platform.Bad("Choose a valid BitTorrent magnet link")
			}
			// Use the content hash only. Discard embedded URLs and tracker passkeys.
			args["filename"] = "magnet:?xt=" + u.Query().Get("xt")
		} else {
			raw, err := base64.StdEncoding.DecodeString(t.Metainfo)
			if err != nil || len(raw) < 12 || len(raw) > 1<<20 || raw[0] != 'd' || raw[len(raw)-1] != 'e' {
				return nil, platform.Bad("Choose a torrent file up to 1 MiB")
			}
			args["metainfo"] = t.Metainfo
		}
		var added struct {
			Added *cinemamodel.TransferJob `json:"torrent-added"`
		}
		if err = c.rpc(ctx, "torrent-add", args, &added); err != nil {
			return nil, err
		}
		if added.Added == nil {
			return nil, platform.Problem{Code: 409, Text: "This transfer already exists or could not be added"}
		}
		// Install the zero-seed policy before starting the newly created job.
		if !cinemamodel.TransferHash.MatchString(added.Added.ID) {
			return nil, cinemamodel.TransferUnavailable
		}
		ids := []string{added.Added.ID}
		if err = c.rpc(ctx, "torrent-set", cinemamodel.TransferArgs{"ids": ids, "downloadLimited": false, "uploadLimited": false, "seedRatioMode": 1, "seedRatioLimit": 0, "honorsSessionLimits": true}, nil); err != nil {
			return nil, err
		}
		return platform.Done, c.rpc(ctx, "torrent-start", cinemamodel.TransferArgs{"ids": ids}, nil)
	case "schedule":
		if c.Concealed {
			return nil, platform.Forbidden
		}
		if t.Begin < 0 || t.Begin >= 1440 || t.End < 0 || t.End >= 1440 || t.Download < 0 || t.Upload < 0 || t.Download > 100000 || t.Upload > 100000 {
			return nil, platform.Bad("Check the daily schedule and limits")
		}
		return platform.Done, c.rpc(ctx, "session-set", cinemamodel.TransferArgs{"alt-speed-time-enabled": t.Begin != t.End, "alt-speed-enabled": false, "alt-speed-time-begin": t.Begin, "alt-speed-time-end": t.End, "alt-speed-time-day": 127, "alt-speed-down": t.Download, "alt-speed-up": t.Upload}, nil)
	}
	idx := slices.IndexFunc(jobs, func(j cinemamodel.TransferJob) bool { return j.ID == t.ID })
	if idx < 0 {
		return nil, platform.Missing
	}
	j := jobs[idx]
	args := cinemamodel.TransferArgs{"ids": []string{j.ID}}
	if t.Action == "discover" {
		if j.Status != 4 || j.Peers > 0 {
			return platform.Done, nil
		}
		return platform.Done, c.rpc(ctx, "torrent-reannounce", args, nil)
	}
	method := map[string]string{"pause": "torrent-stop", "verify": "torrent-verify", "first": "queue-move-top", "last": "queue-move-bottom", "cancel": "torrent-remove", "resume": "torrent-start"}[t.Action]
	if method == "" {
		return nil, platform.Bad("Unknown transfer action")
	}
	if t.Action == "cancel" {
		if !t.Confirm {
			return nil, platform.Bad("Confirm removal of this staged copy")
		}
		args["delete-local-data"] = true
	}
	if t.Action == "resume" {
		if !t.Confirm || t.Download < 0 || t.Upload < 0 || t.Download > 100000 || t.Upload > 100000 {
			return nil, platform.Bad("Check the transfer limits. Use zero for unlimited speed")
		}
		if j.StageFull {
			return nil, cinemamodel.StageFull
		}
		changes := cinemamodel.TransferArgs{"ids": args["ids"], "downloadLimited": t.Download > 0, "uploadLimited": t.Upload > 0, "seedRatioMode": 1, "seedRatioLimit": 0, "honorsSessionLimits": true}
		if t.Download > 0 {
			changes["downloadLimit"] = t.Download
		}
		if t.Upload > 0 {
			changes["uploadLimit"] = t.Upload
		}
		if len(j.Files) > 0 {
			selected := make(map[int]bool)
			for _, n := range t.Wanted {
				if n < 0 || n >= len(j.Files) {
					return nil, platform.Bad("Check file selection")
				}
				selected[n] = true
			}
			if len(selected) == 0 {
				return nil, platform.Bad("Select files to download")
			}
			changes["files-wanted"] = t.Wanted
			ignored := []int{}
			for n := range j.Files {
				if !selected[n] {
					ignored = append(ignored, n)
				}
			}
			if j.Metadata == 1 && cinemamodel.AllSelectedComplete(j.Files, t.Wanted) {
				return nil, platform.Bad("The selected files are complete. Verified videos are added automatically.")
			}
			if len(ignored) > 0 {
				changes["files-unwanted"] = ignored
			}
		}
		if err = c.rpc(ctx, "torrent-set", changes, nil); err != nil {
			return nil, err
		}
	}
	return platform.Done, c.rpc(ctx, method, args, nil)
}

func (c *TransferClient) sources(ctx context.Context, requested string) ([]cinemamodel.CinemaSource, error) {
	jobs, err := c.jobs(ctx, strings.TrimPrefix(requested, cinemamodel.StagedPrefix), false)
	if err != nil {
		return nil, err
	}
	result := []cinemamodel.CinemaSource{}
	for _, j := range jobs {
		if !j.Ready {
			continue
		}
		name := cinemamodel.StagedPrefix + j.ID
		if requested != "" && name != requested {
			continue
		}
		src := cinemamodel.CinemaSource{Name: name, Mount: c.Stage, Selected: map[string]int64{}}
		for i, f := range j.Files {
			if j.Wanted[i] != 1 || f.Completed != f.Length || f.Length <= 0 || !fs.ValidPath(f.Name) || strings.ContainsAny(f.Name, ":\\") {
				continue
			}
			src.Selected[path.Base(j.Dir)+"/"+f.Name] = f.Length
		}
		if len(src.Selected) > 0 {
			result = append(result, src)
		}
	}
	return result, nil
}
