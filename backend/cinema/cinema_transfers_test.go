package cinema

import (
	"encoding/json"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCinemaStagingIsolation(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	a := cinemamodel.CinemaActor{Member: platform.Member{ID: "one", Role: "owner"}, Age: 18}
	for k, v := range map[string]string{"ENABLED": "1", "USER": "unit", "PASSWORD": platform.RandomID(), "STAGE": t.TempDir(), "MEMBER": a.ID, "ROLE": a.Role, "URL": "http://transmission:9091/transmission/rpc"} {
		t.Setenv("LIFEOS_TRANSMISSION_"+k, v)
	}
	c := TransferFor(a)
	if c == nil {
		t.Fatal("missing tenant")
	}
	a.Proof = "concealed"
	if TransferFor(a) != nil {
		t.Fatal("scope leaked")
	}
	a.Proof = ""
	a.ID = "two"
	if TransferFor(a) != nil {
		t.Fatal("access leaked")
	}
	a.ID = "one"
	t.Setenv("LIFEOS_TRANSMISSION_ENABLED", "")
	if TransferFor(a) != nil {
		t.Fatal("disabled integration active")
	}
	j := cinemamodel.TransferJob{ID: strings.Repeat("a", 40), Dir: "/stage/" + c.Label + "-sample", Labels: []string{c.Label}, Metadata: 1, Percent: 1, Verified: 100, Files: []cinemamodel.TransferFile{{Name: "home.mp4", Length: 100, Completed: 100}, {Name: "../outside.mp4", Length: 30, Completed: 30}, {Name: "optional.mp4", Length: 12, Completed: 12}}, Wanted: []int{1, 1, 0}}
	foreign := j
	foreign.Dir = "/stage/other"
	active := j
	active.Status = 4
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Transmission-Session-Id") != "trial" {
			w.Header().Set("X-Transmission-Session-Id", "trial")
			w.WriteHeader(409)
			return
		}
		json.NewEncoder(w).Encode(cinemamodel.TransferArgs{"result": "success", "arguments": cinemamodel.TransferArgs{"torrents": []cinemamodel.TransferJob{j, foreign, active}}})
	}))
	defer server.Close()
	c.Address = server.URL
	staged, err := c.sources(t.Context(), "")
	if err != nil || len(staged) != 1 || len(staged[0].Selected) != 1 || staged[0].Selected[""+c.Label+"-sample/home.mp4"] != 100 {
		t.Fatalf("invalid verified source: %v", err)
	}
	if _, err = c.Manage(t.Context(), cinemamodel.TransferAction{Action: "add", Magnet: "file:///elsewhere", Confirm: true}); err == nil {
		t.Fatal("accepted local file")
	}
	if _, err = c.Manage(t.Context(), cinemamodel.TransferAction{Action: "cancel", ID: j.ID}); err == nil {
		t.Fatal("unconfirmed erase")
	}
}

func TestCinemaTransferProgress(t *testing.T) {
	id := strings.Repeat("e", 40)
	base := cinemamodel.TransferJob{ID: id, Labels: []string{"lifeos-check"}, Dir: "/stage/lifeos-check-movie", Metadata: 1, Percent: 1, Verified: 100, Files: []cinemamodel.TransferFile{{Name: "test.mp4", Length: 100, Completed: 100}}, Wanted: []int{1}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method    string
			Arguments struct{ Fields, IDs []string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Method != "torrent-get" {
			t.Error("progress must be read-only")
			return
		}
		if len(req.Arguments.IDs) == 0 {
			for _, key := range req.Arguments.Fields {
				if key == "files" || key == "wanted" {
					t.Error("progress loaded the manifest")
				}
			}
		} else if len(req.Arguments.IDs) != 1 || req.Arguments.IDs[0] != id {
			t.Error("wrong manifest")
		}
		active := base
		active.ID = strings.Repeat("b", 40)
		active.Status = 4
		active.ImportSource = "untrusted"
		foreign := base
		foreign.ID = strings.Repeat("f", 40)
		foreign.Labels = []string{"other"}
		json.NewEncoder(w).Encode(cinemamodel.TransferArgs{"result": "success", "arguments": cinemamodel.TransferArgs{"torrents": []cinemamodel.TransferJob{base, active, foreign}}})
	}))
	defer server.Close()
	c := &TransferClient{Address: server.URL, Label: "lifeos-check"}
	info, err := c.Manage(t.Context(), cinemamodel.TransferAction{Action: "progress"})
	if err != nil {
		t.Fatal(err)
	}
	jobs := info.(cinemamodel.TransferArgs)["jobs"].([]cinemamodel.TransferJob)
	if len(jobs) != 2 || jobs[0].ImportSource != cinemamodel.StagedPrefix+id || jobs[1].ImportSource != "" {
		t.Fatal("unsafe import selection")
	}
	for _, j := range jobs {
		if j.Dir != "" || j.Labels != nil || j.Files != nil || j.Wanted != nil {
			t.Fatal("unexpected transfer details")
		}
	}
	info, err = c.Manage(t.Context(), cinemamodel.TransferAction{Action: "list", ID: id})
	if err != nil {
		t.Fatal(err)
	}
	jobs = info.(cinemamodel.TransferArgs)["jobs"].([]cinemamodel.TransferJob)
	if len(jobs) != 1 || jobs[0].ID != id || len(jobs[0].Files) != 1 {
		t.Fatal("missing selection")
	}
	sources, err := c.sources(t.Context(), cinemamodel.StagedPrefix+id)
	if err != nil || len(sources) != 1 || len(sources[0].Selected) != 1 {
		t.Fatal("private import failed", err)
	}
}

func TestCinemaStagePressure(t *testing.T) {
	j := cinemamodel.TransferJob{Status: 4, Peers: 99, Metadata: 0.5}
	if !j.BlockedByStage(0) || j.BlockedByStage(2<<30) {
		t.Fatal("stuck metadata must report full staging only when measured")
	}
	j.StageFull = true
	if row := mediamodel.TorrentSummary(j); row.State != "failed" || row.Label != "Torrent storage full" {
		t.Fatal(row)
	}
	j = cinemamodel.TransferJob{Metadata: 1, Remaining: 10 << 30, Down: 20000}
	if j.BlockedByStage(2<<30) || j.BlockedByStage(0) {
		t.Fatal("preallocated job")
	}
	j = cinemamodel.TransferJob{Metadata: 1, Ready: true}
	if j.BlockedByStage(0) {
		t.Fatal("full stage must not block import")
	}
}

func TestRetryDiscoveryStaysInLibrary(t *testing.T) {
	id := strings.Repeat("b", 40)
	c := &TransferClient{Label: "vault-test", Concealed: true}
	calls := 0
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method    string
			Arguments struct{ IDs []string }
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("invalid request")
		}
		if req.Method == "torrent-reannounce" {
			calls++
			if len(req.Arguments.IDs) != 1 || req.Arguments.IDs[0] != id {
				t.Error("must scope discovery to one job")
			}
		}
		json.NewEncoder(w).Encode(cinemamodel.TransferArgs{"result": "success", "arguments": cinemamodel.TransferArgs{"torrents": []cinemamodel.TransferJob{{ID: id, Labels: []string{"vault-test"}, Dir: "/stage/vault-test-sample", Status: 4}}}})
	}))
	defer host.Close()
	c.Address = host.URL
	if _, err := c.Manage(t.Context(), cinemamodel.TransferAction{Action: "discover", ID: id}); err != nil || calls != 1 {
		t.Fatal("retry failed", err)
	}
	c.Label = "lifeos-test"
	if _, err := c.Manage(t.Context(), cinemamodel.TransferAction{Action: "discover", ID: id}); err == nil || calls != 1 {
		t.Fatal("cross-library discovery")
	}
}

func TestCinemaNoCleanupForUnverifiedExtras(t *testing.T) {
	j := cinemamodel.TransferJob{Ready: true, Files: []cinemamodel.TransferFile{{Name: "notes.nfo", Completed: 34, Length: 34}}, Wanted: []int{1}}
	if cinemamodel.CleanupManifest(j) {
		t.Fatal("no video")
	}
	j.Files = append(j.Files, cinemamodel.TransferFile{Name: "film.mp4", Completed: 123, Length: 123})
	j.Wanted = []int{0, 1}
	if cinemamodel.CleanupManifest(j) {
		t.Fatal("unselected notes")
	}
	j.Wanted[0] = 1
	for _, f := range []cinemamodel.TransferFile{{Name: "../unsafe.nfo", Completed: 34, Length: 34}, {Name: "large.nfo", Length: 70000, Completed: 70000}, {Name: "caption.srt", Length: 123, Completed: 123}, {Name: "partial.nfo", Length: 10, Completed: 9}} {
		j.Files[0] = f
		if cinemamodel.CleanupManifest(j) {
			t.Fatal(f.Name)
		}
	}
}
