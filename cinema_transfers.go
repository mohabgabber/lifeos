package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// One explicitly assigned, dedicated Transmission 4 instance. The process is
// outside LifeOS and only a read-only staging mount crosses the boundary.
// Preserve transferFor's ordinary-library boundary, including for legacy source imports.
func scopedTransfers(a cinemaActor) *transferClient {
	if !a.hidden() {
		return transferFor(a)
	}
	a.proof = ""
	c := transferFor(a)
	if c != nil {
		c.label = "vault-" + strings.TrimPrefix(c.label, "lifeos-")
		c.concealed = true
	}
	return c
}

type transferClient struct {
	concealed                                          bool
	address, username, password, stage, label, session string
	verifying                                          map[string]time.Time
}
type transferAction struct {
	Action   string `json:"action"`
	ID       string `json:"id"`
	Magnet   string `json:"magnet"`
	Metainfo string `json:"metainfo"`
	Confirm  bool   `json:"confirm"`
	Wanted   []int  `json:"wanted"`
	Download int    `json:"down"`
	Upload   int    `json:"up"`
	Begin    int    `json:"begin"`
	End      int    `json:"end"`
}
type transferFile struct {
	Name      string `json:"name"`
	Length    int64  `json:"length"`
	Completed int64  `json:"bytesCompleted"`
}

const stageReserve = 32 << 20

var stageFull = problem{507, "Torrent storage is full. Free space by erasing staged copies after import. Your Cinema library stays intact."}

type transferJob struct {
	Outcomes       []string       `json:"outcomes,omitempty"`
	AutoClean      bool           `json:"autoClean,omitempty"`
	Selected       int            `json:"selected,omitempty"`
	RetryIn        int            `json:"retryIn,omitempty"`
	StageAvailable *int64         `json:"stageAvailable"`
	StageFull      bool           `json:"stageFull"`
	Peers          int            `json:"peersConnected"`
	ID             string         `json:"hashString"`
	Name           string         `json:"name"`
	Labels         []string       `json:"labels,omitempty"`
	Dir            string         `json:"downloadDir,omitempty"`
	Status         int            `json:"status"`
	Error          int            `json:"error"`
	Files          []transferFile `json:"files"`
	Wanted         []int          `json:"wanted"`
	Position       int            `json:"queuePosition"`
	Down           int            `json:"rateDownload"`
	Up             int            `json:"rateUpload"`
	Percent        float64        `json:"percentDone"`
	Metadata       float64        `json:"metadataPercentComplete"`
	DownLimited    bool           `json:"downloadLimited"`
	UpLimited      bool           `json:"uploadLimited"`
	DownLimit      int            `json:"downloadLimit"`
	UpLimit        int            `json:"uploadLimit"`
	Remaining      int64          `json:"leftUntilDone"`
	Unchecked      int64          `json:"haveUnchecked"`
	Verified       int64          `json:"haveValid"`
	Ready          bool           `json:"ready"`
	ImportSource   string         `json:"-"`
	Collection     string         `json:"collection,omitempty"`
	Phase          string         `json:"phase,omitempty"`
	Imported       int            `json:"imported,omitempty"`
	Skipped        int            `json:"skipped,omitempty"`
}
type transferArgs = map[string]any

var transferUnavailable = problem{503, "Transfer service unavailable. Check its dedicated instance and staging area."}
var transferHash = regexp.MustCompile("^[a-fA-F0-9]{40}$")
var magnetHash = regexp.MustCompile("(?i)^urn:btih:([a-f0-9]{40}|[a-z2-7]{32})$")

const stagedPrefix = "Verified transfer · "

func transferFor(a cinemaActor) *transferClient {
	if a.hidden() || a.Restricted || a.age < 18 || a.ID == "" || a.ID != os.Getenv("LIFEOS_TRANSMISSION_MEMBER") || a.Role == "" || a.Role != os.Getenv("LIFEOS_TRANSMISSION_ROLE") || os.Getenv("LIFEOS_TRANSMISSION_ENABLED") != "1" {
		return nil
	}
	c := &transferClient{address: os.Getenv("LIFEOS_TRANSMISSION_URL"), username: os.Getenv("LIFEOS_TRANSMISSION_USER"), password: os.Getenv("LIFEOS_TRANSMISSION_PASSWORD"), stage: os.Getenv("LIFEOS_TRANSMISSION_STAGE")}
	u, e := url.Parse(c.address)
	if e != nil || u.User != nil || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" || u.Path != "/transmission/rpc" || !(u.Scheme == "https" || u.Scheme == "http" && u.Host == "transmission:9091") || c.username == "" || len(c.password) < 16 || !filepath.IsAbs(c.stage) || filepath.Clean(c.stage) != c.stage || filepath.Dir(c.stage) == c.stage {
		return nil
	}
	mac, err := cinemaMAC(a.ID, "staging", c.address)
	if err != nil {
		return nil
	}
	c.label = fmt.Sprintf("lifeos-%x", mac[:16])
	return c
}
func (c *transferClient) rpc(ctx context.Context, method string, args transferArgs, out any) error {
	data, err := json.Marshal(transferArgs{"method": method, "arguments": args})
	if err != nil {
		return transferUnavailable
	}
	transport := &http.Transport{DisableCompression: true, DisableKeepAlives: true, MaxResponseHeaderBytes: 32768}
	client := http.Client{Transport: transport, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for attempt := 0; attempt < 2; attempt++ {
		req, e := http.NewRequestWithContext(ctx, http.MethodPost, c.address, bytes.NewReader(data))
		if e != nil {
			return transferUnavailable
		}
		req.SetBasicAuth(c.username, c.password)
		req.Header.Set("Content-Type", "application/json")
		if c.session != "" {
			req.Header.Set("X-Transmission-Session-Id", c.session)
		}
		res, e := client.Do(req)
		if e != nil {
			return transferUnavailable
		}
		if res.StatusCode == 409 {
			res.Body.Close()
			c.session = res.Header.Get("X-Transmission-Session-Id")
			if c.session == "" || len(c.session) > 256 {
				return transferUnavailable
			}
			continue
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return transferUnavailable
		}
		var response struct {
			Result    string
			Arguments json.RawMessage
		}
		raw, e := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		if e != nil || json.Unmarshal(raw, &response) != nil || response.Result != "success" {
			return problem{502, "The transfer manager declined this request"}
		}
		if out != nil && json.Unmarshal(response.Arguments, out) != nil {
			return transferUnavailable
		}
		return nil
	}
	return transferUnavailable
}
func (c *transferClient) owns(j transferJob) bool {
	return transferHash.MatchString(j.ID) && slices.Contains(j.Labels, c.label) && strings.HasPrefix(j.Dir, "/stage/"+c.label+"-") && path.Dir(j.Dir) == "/stage" && !strings.ContainsAny(j.Dir, ":\\")
}

// Polling needs only scalar progress. File selection and private import always
// read a full manifest and recheck the owning label and staging directory.
func (c *transferClient) jobs(ctx context.Context, id string, brief bool) ([]transferJob, error) {
	var res struct{ Torrents []transferJob }
	fields := strings.Fields("hashString name labels downloadDir status error peersConnected queuePosition rateDownload rateUpload percentDone metadataPercentComplete downloadLimit uploadLimit downloadLimited uploadLimited leftUntilDone haveUnchecked haveValid")
	if !brief {
		fields = append(fields, "files", "wanted")
	}
	args := transferArgs{"fields": fields}
	if id != "" {
		if !transferHash.MatchString(id) {
			return nil, missing
		}
		args["ids"] = []string{id}
	}
	err := c.rpc(ctx, "torrent-get", args, &res)
	if err != nil {
		return nil, err
	}
	free, known := stageFreeBytes(c.stage)
	result := []transferJob{}
	for _, j := range res.Torrents {
		if !c.owns(j) || id != "" && j.ID != id || len(j.Files) != len(j.Wanted) {
			continue
		}
		j.Ready = j.Error == 0 && j.Status == 0 && j.Metadata == 1 && j.Remaining == 0 && j.Unchecked == 0 && j.Verified > 0 && j.Percent == 1
		j.StageAvailable = nil
		j.StageFull = false
		if known {
			j.StageAvailable = &free
			j.StageFull = j.blockedByStage(free)
		}
		j.ImportSource = ""
		j.Collection = collectionKey(j)
		j.Phase = ""
		j.Outcomes = nil
		j.AutoClean = false
		j.Selected = 0
		j.RetryIn = 0
		j.Imported = 0
		j.Skipped = 0
		if j.Ready {
			j.ImportSource = stagedPrefix + j.ID
		}
		if brief {
			j.Files = nil
			j.Wanted = nil
		}
		result = append(result, j)
	}
	return result, nil
}

// Transmission reserves files in advance. Remaining payload can legitimately
// exceed filesystem free space for an already allocated transfer.
func (j transferJob) blockedByStage(free int64) bool {
	return free < stageReserve && !j.Ready && (j.Error != 0 || j.Metadata < 1 || (free == 0 && j.Down == 0 && j.Remaining > 0))
}

func (c *transferClient) manage(ctx context.Context, t transferAction) (any, error) {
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
		return transferArgs{"jobs": jobs}, nil
	case "add":
		if !t.Confirm || len(jobs) >= 40 || (t.Magnet == "") == (t.Metainfo == "") {
			return nil, bad("Choose one torrent file or magnet link. Limit 40 transfers.")
		}
		if n, ok := stageFreeBytes(c.stage); ok && n < stageReserve {
			return nil, stageFull
		}
		args := transferArgs{"download-dir": "/stage/" + c.label + "-" + randomID(), "labels": []string{c.label}, "paused": true}
		if t.Magnet != "" {
			u, e := url.Parse(t.Magnet)
			if e != nil || len(t.Magnet) > 8192 || u.Scheme != "magnet" || u.Host != "" || u.Opaque != "" || u.Path != "" || u.User != nil || u.Fragment != "" || !magnetHash.MatchString(u.Query().Get("xt")) {
				return nil, bad("Choose a valid BitTorrent magnet link")
			}
			// Use the content hash only. Discard embedded URLs and tracker passkeys.
			args["filename"] = "magnet:?xt=" + u.Query().Get("xt")
		} else {
			raw, err := base64.StdEncoding.DecodeString(t.Metainfo)
			if err != nil || len(raw) < 12 || len(raw) > 1<<20 || raw[0] != 'd' || raw[len(raw)-1] != 'e' {
				return nil, bad("Choose a torrent file up to 1 MiB")
			}
			args["metainfo"] = t.Metainfo
		}
		var added struct {
			Added *transferJob `json:"torrent-added"`
		}
		if err = c.rpc(ctx, "torrent-add", args, &added); err != nil {
			return nil, err
		}
		if added.Added == nil {
			return nil, problem{409, "This transfer already exists or could not be added"}
		}
		// Install the zero-seed policy before starting the newly created job.
		if !transferHash.MatchString(added.Added.ID) {
			return nil, transferUnavailable
		}
		ids := []string{added.Added.ID}
		if err = c.rpc(ctx, "torrent-set", transferArgs{"ids": ids, "downloadLimited": false, "uploadLimited": false, "seedRatioMode": 1, "seedRatioLimit": 0, "honorsSessionLimits": true}, nil); err != nil {
			return nil, err
		}
		return done, c.rpc(ctx, "torrent-start", transferArgs{"ids": ids}, nil)
	case "schedule":
		if c.concealed {
			return nil, forbidden
		}
		if t.Begin < 0 || t.Begin >= 1440 || t.End < 0 || t.End >= 1440 || t.Download < 0 || t.Upload < 0 || t.Download > 100000 || t.Upload > 100000 {
			return nil, bad("Check the daily schedule and limits")
		}
		return done, c.rpc(ctx, "session-set", transferArgs{"alt-speed-time-enabled": t.Begin != t.End, "alt-speed-enabled": false, "alt-speed-time-begin": t.Begin, "alt-speed-time-end": t.End, "alt-speed-time-day": 127, "alt-speed-down": t.Download, "alt-speed-up": t.Upload}, nil)
	}
	idx := slices.IndexFunc(jobs, func(j transferJob) bool { return j.ID == t.ID })
	if idx < 0 {
		return nil, missing
	}
	j := jobs[idx]
	args := transferArgs{"ids": []string{j.ID}}
	if t.Action == "discover" {
		if j.Status != 4 || j.Peers > 0 {
			return done, nil
		}
		return done, c.rpc(ctx, "torrent-reannounce", args, nil)
	}
	method := map[string]string{"pause": "torrent-stop", "verify": "torrent-verify", "first": "queue-move-top", "last": "queue-move-bottom", "cancel": "torrent-remove", "resume": "torrent-start"}[t.Action]
	if method == "" {
		return nil, bad("Unknown transfer action")
	}
	if t.Action == "cancel" {
		if !t.Confirm {
			return nil, bad("Confirm removal of this staged copy")
		}
		args["delete-local-data"] = true
	}
	if t.Action == "resume" {
		if !t.Confirm || t.Download < 0 || t.Upload < 0 || t.Download > 100000 || t.Upload > 100000 {
			return nil, bad("Check the transfer limits. Use zero for unlimited speed")
		}
		if j.StageFull {
			return nil, stageFull
		}
		changes := transferArgs{"ids": args["ids"], "downloadLimited": t.Download > 0, "uploadLimited": t.Upload > 0, "seedRatioMode": 1, "seedRatioLimit": 0, "honorsSessionLimits": true}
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
					return nil, bad("Check file selection")
				}
				selected[n] = true
			}
			if len(selected) == 0 {
				return nil, bad("Select files to download")
			}
			changes["files-wanted"] = t.Wanted
			ignored := []int{}
			for n := range j.Files {
				if !selected[n] {
					ignored = append(ignored, n)
				}
			}
			if j.Metadata == 1 && allSelectedComplete(j.Files, t.Wanted) {
				return nil, bad("The selected files are complete. Verified videos are added automatically.")
			}
			if len(ignored) > 0 {
				changes["files-unwanted"] = ignored
			}
		}
		if err = c.rpc(ctx, "torrent-set", changes, nil); err != nil {
			return nil, err
		}
	}
	return done, c.rpc(ctx, method, args, nil)
}

func (c *transferClient) sources(ctx context.Context, requested string) ([]cinemaSource, error) {
	jobs, err := c.jobs(ctx, strings.TrimPrefix(requested, stagedPrefix), false)
	if err != nil {
		return nil, err
	}
	result := []cinemaSource{}
	for _, j := range jobs {
		if !j.Ready {
			continue
		}
		name := stagedPrefix + j.ID
		if requested != "" && name != requested {
			continue
		}
		src := cinemaSource{Name: name, Mount: c.stage, selected: map[string]int64{}}
		for i, f := range j.Files {
			if j.Wanted[i] != 1 || f.Completed != f.Length || f.Length <= 0 || !fs.ValidPath(f.Name) || strings.ContainsAny(f.Name, ":\\") {
				continue
			}
			src.selected[path.Base(j.Dir)+"/"+f.Name] = f.Length
		}
		if len(src.selected) > 0 {
			result = append(result, src)
		}
	}
	return result, nil
}
