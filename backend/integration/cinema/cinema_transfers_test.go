package cinema

import (
	"encoding/json"
	cinemapkg "lifeos/backend/cinema"
	cinemamodel "lifeos/backend/cinema/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCleanupAutomaticAfterVerifiedPublication(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	m := platform.Member{ID: "one"}
	if err := db.QueryRow("SELECT role FROM members WHERE id=$1", m.ID).Scan(&m.Role); err != nil {
		t.Fatal(err)
	}
	c := &cinemapkg.TransferClient{Label: "vault-test", Concealed: true}
	j := cinemamodel.TransferJob{ID: strings.Repeat("f", 40), Dir: "/stage/vault-test-sample", Labels: []string{c.Label}, Ready: true, Metadata: 1, Percent: 1, Verified: 80, Files: []cinemamodel.TransferFile{{Name: "metadata.NFO", Length: 34, Completed: 34}, {Name: "sample.mp4", Length: 80, Completed: 80}}, Wanted: []int{1, 1}}
	j.Collection = cinemamodel.CollectionKey(j)
	var removed atomic.Int32
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Method string }
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("bad request")
		}
		if req.Method == "torrent-remove" {
			removed.Add(1)
		}
		json.NewEncoder(w).Encode(cinemamodel.TransferArgs{"result": "success", "arguments": cinemamodel.TransferArgs{"torrents": []cinemamodel.TransferJob{j}}})
	}))
	defer host.Close()
	c.Address = host.URL
	s := platform.Server{Db: db}
	exec := func(q string, args ...any) {
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	check := func(expect int32) {
		t.Helper()
		if err := cinemapkg.CleanVerifiedTransfers(&s, t.Context(), c, m, []cinemamodel.TransferJob{j}); err != nil || removed.Load() != expect {
			t.Fatalf("removals %d expected %d: %v", removed.Load(), expect, err)
		}
	}
	exec("INSERT INTO cinema_collections(id,owner,name,phase) VALUES($1,'one','fixture','done')", j.Collection)
	check(0)
	exec("INSERT INTO cinema_objects(id,owner,concealed,age,purpose,state,bytes,received,metadata,checksum,fingerprint) VALUES('video','one',true,18,'video','ready',80,80,'fixture','verified','original')")
	exec("INSERT INTO media_sources(owner,app,source,item) VALUES('one','cinema',$1,'video')", platform.Digest("transfer/"+j.Collection+"/sample.mp4"))
	exec("INSERT INTO cinema_stage_cleanup(owner,collection,keep_files) VALUES('one',$1,true)", j.Collection)
	check(0)
	exec("DELETE FROM cinema_stage_cleanup WHERE collection=$1", j.Collection)
	check(1)
}
