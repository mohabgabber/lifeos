package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCinemaStagingIsolation(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	a := cinemaActor{member: member{ID: "one", Role: "owner"}, age: 18}
	for k, v := range map[string]string{"ENABLED": "1", "USER": "unit", "PASSWORD": randomID(), "STAGE": t.TempDir(), "MEMBER": a.ID, "ROLE": a.Role, "URL": "http://transmission:9091/transmission/rpc"} {
		t.Setenv("LIFEOS_TRANSMISSION_"+k, v)
	}
	c := transferFor(a)
	if c == nil {
		t.Fatal("missing tenant")
	}
	a.proof = "concealed"
	if transferFor(a) != nil {
		t.Fatal("scope leaked")
	}
	a.proof = ""
	a.ID = "two"
	if transferFor(a) != nil {
		t.Fatal("access leaked")
	}
	a.ID = "one"
	t.Setenv("LIFEOS_TRANSMISSION_ENABLED", "")
	if transferFor(a) != nil {
		t.Fatal("disabled integration active")
	}
	j := transferJob{ID: strings.Repeat("a", 40), Dir: "/stage/" + c.label + "-sample", Labels: []string{c.label}, Metadata: 1, Percent: 1, Verified: 100, Files: []transferFile{{Name: "home.mp4", Length: 100, Completed: 100}, {Name: "../outside.mp4", Length: 30, Completed: 30}, {Name: "optional.mp4", Length: 12, Completed: 12}}, Wanted: []int{1, 1, 0}}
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
		json.NewEncoder(w).Encode(transferArgs{"result": "success", "arguments": transferArgs{"torrents": []transferJob{j, foreign, active}}})
	}))
	defer server.Close()
	c.address = server.URL
	staged, err := c.sources(t.Context(), "")
	if err != nil || len(staged) != 1 || len(staged[0].selected) != 1 || staged[0].selected[""+c.label+"-sample/home.mp4"] != 100 {
		t.Fatalf("invalid verified source: %v", err)
	}
	if _, err = c.manage(t.Context(), transferAction{Action: "add", Magnet: "file:///elsewhere", Confirm: true}); err == nil {
		t.Fatal("accepted local file")
	}
	if _, err = c.manage(t.Context(), transferAction{Action: "cancel", ID: j.ID}); err == nil {
		t.Fatal("unconfirmed erase")
	}
}

func TestCinemaTransferProgress(t *testing.T) {
	id := strings.Repeat("e", 40)
	base := transferJob{ID: id, Labels: []string{"lifeos-check"}, Dir: "/stage/lifeos-check-movie", Metadata: 1, Percent: 1, Verified: 100, Files: []transferFile{{Name: "test.mp4", Length: 100, Completed: 100}}, Wanted: []int{1}}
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
		json.NewEncoder(w).Encode(transferArgs{"result": "success", "arguments": transferArgs{"torrents": []transferJob{base, active, foreign}}})
	}))
	defer server.Close()
	c := &transferClient{address: server.URL, label: "lifeos-check"}
	info, err := c.manage(t.Context(), transferAction{Action: "progress"})
	if err != nil {
		t.Fatal(err)
	}
	jobs := info.(transferArgs)["jobs"].([]transferJob)
	if len(jobs) != 2 || jobs[0].ImportSource != stagedPrefix+id || jobs[1].ImportSource != "" {
		t.Fatal("unsafe import selection")
	}
	for _, j := range jobs {
		if j.Dir != "" || j.Labels != nil || j.Files != nil || j.Wanted != nil {
			t.Fatal("unexpected transfer details")
		}
	}
	info, err = c.manage(t.Context(), transferAction{Action: "list", ID: id})
	if err != nil {
		t.Fatal(err)
	}
	jobs = info.(transferArgs)["jobs"].([]transferJob)
	if len(jobs) != 1 || jobs[0].ID != id || len(jobs[0].Files) != 1 {
		t.Fatal("missing selection")
	}
	sources, err := c.sources(t.Context(), stagedPrefix+id)
	if err != nil || len(sources) != 1 || len(sources[0].selected) != 1 {
		t.Fatal("private import failed", err)
	}
}

func TestCinemaStagePressure(t *testing.T) {
	j := transferJob{Status: 4, Peers: 99, Metadata: 0.5}
	if !j.blockedByStage(0) || j.blockedByStage(2<<30) {
		t.Fatal("stuck metadata must report full staging only when measured")
	}
	j.StageFull = true
	if row := torrentSummary(j); row.State != "failed" || row.Label != "Torrent storage full" {
		t.Fatal(row)
	}
	j = transferJob{Metadata: 1, Remaining: 10 << 30, Down: 20000}
	if j.blockedByStage(2<<30) || j.blockedByStage(0) {
		t.Fatal("preallocated job")
	}
	j = transferJob{Metadata: 1, Ready: true}
	if j.blockedByStage(0) {
		t.Fatal("full stage must not block import")
	}
}

func TestRetryDiscoveryStaysInLibrary(t *testing.T) {
	id := strings.Repeat("b", 40)
	c := &transferClient{label: "vault-test", concealed: true}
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
		json.NewEncoder(w).Encode(transferArgs{"result": "success", "arguments": transferArgs{"torrents": []transferJob{{ID: id, Labels: []string{"vault-test"}, Dir: "/stage/vault-test-sample", Status: 4}}}})
	}))
	defer host.Close()
	c.address = host.URL
	if _, err := c.manage(t.Context(), transferAction{Action: "discover", ID: id}); err != nil || calls != 1 {
		t.Fatal("retry failed", err)
	}
	c.label = "lifeos-test"
	if _, err := c.manage(t.Context(), transferAction{Action: "discover", ID: id}); err == nil || calls != 1 {
		t.Fatal("cross-library discovery")
	}
}

func TestCleanupAutomaticAfterVerifiedPublication(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	m := member{ID: "one"}
	if err := db.QueryRow("SELECT role FROM members WHERE id=$1", m.ID).Scan(&m.Role); err != nil {
		t.Fatal(err)
	}
	c := &transferClient{label: "vault-test", concealed: true}
	j := transferJob{ID: strings.Repeat("f", 40), Dir: "/stage/vault-test-sample", Labels: []string{c.label}, Ready: true, Metadata: 1, Percent: 1, Verified: 80, Files: []transferFile{{Name: "metadata.NFO", Length: 34, Completed: 34}, {Name: "sample.mp4", Length: 80, Completed: 80}}, Wanted: []int{1, 1}}
	j.Collection = collectionKey(j)
	var removed atomic.Int32
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Method string }
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("bad request")
		}
		if req.Method == "torrent-remove" {
			removed.Add(1)
		}
		json.NewEncoder(w).Encode(transferArgs{"result": "success", "arguments": transferArgs{"torrents": []transferJob{j}}})
	}))
	defer host.Close()
	c.address = host.URL
	s := server{db: db}
	exec := func(q string, args ...any) {
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	check := func(expect int32) {
		t.Helper()
		if err := s.cleanVerifiedTransfers(t.Context(), c, m, []transferJob{j}); err != nil || removed.Load() != expect {
			t.Fatalf("removals %d expected %d: %v", removed.Load(), expect, err)
		}
	}
	exec("INSERT INTO cinema_collections(id,owner,name,phase) VALUES($1,'one','fixture','done')", j.Collection)
	check(0)
	exec("INSERT INTO cinema_objects(id,owner,concealed,age,purpose,state,bytes,received,metadata,checksum,fingerprint) VALUES('video','one',true,18,'video','ready',80,80,'fixture','verified','original')")
	exec("INSERT INTO media_sources(owner,app,source,item) VALUES('one','cinema',$1,'video')", digest("transfer/"+j.Collection+"/sample.mp4"))
	exec("INSERT INTO cinema_stage_cleanup(owner,collection,keep_files) VALUES('one',$1,true)", j.Collection)
	check(0)
	exec("DELETE FROM cinema_stage_cleanup WHERE collection=$1", j.Collection)
	check(1)
}

func TestCinemaNoCleanupForUnverifiedExtras(t *testing.T) {
	j := transferJob{Ready: true, Files: []transferFile{{Name: "notes.nfo", Completed: 34, Length: 34}}, Wanted: []int{1}}
	if cleanupManifest(j) {
		t.Fatal("no video")
	}
	j.Files = append(j.Files, transferFile{Name: "film.mp4", Completed: 123, Length: 123})
	j.Wanted = []int{0, 1}
	if cleanupManifest(j) {
		t.Fatal("unselected notes")
	}
	j.Wanted[0] = 1
	for _, f := range []transferFile{{Name: "../unsafe.nfo", Completed: 34, Length: 34}, {Name: "large.nfo", Length: 70000, Completed: 70000}, {Name: "caption.srt", Length: 123, Completed: 123}, {Name: "partial.nfo", Length: 10, Completed: 9}} {
		j.Files[0] = f
		if cleanupManifest(j) {
			t.Fatal(f.Name)
		}
	}
}
