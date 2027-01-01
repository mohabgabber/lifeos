package research

import (
	"bytes"
	"encoding/json"
	"lifeos/backend"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	researchpkg "lifeos/backend/research"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func researchExample(t *testing.T, name string) []byte {
	t.Helper()
	data, e := os.ReadFile("../../../contracts/research/" + name + ".lifeos-research")
	if e != nil {
		t.Fatal(e)
	}
	return data
}

func TestResearchReview(t *testing.T) {
	raw := researchExample(t, "hundred")
	b, e := researchpkg.ResearchUnpack(bytes.NewReader(raw), int64(len(raw)))
	if e != nil {
		t.Fatal(e)
	}
	if len(b.Rows) != 100 || b.Rows[99].Exclude == "" || b.Rows[98].Exclude == "" || len(b.Rows[97].Warnings) < 2 {
		t.Fatal("Missing review of malformed, duplicate or inconsistent page labels")
	}
	for _, data := range [][]byte{raw[:len(raw)/2], bytes.ReplaceAll(raw, []byte("sources/paper1.pdf"), []byte("../evil/paper1.pdf")), researchExample(t, "invalid-digest")} {
		if _, e = researchpkg.ResearchUnpack(bytes.NewReader(data), int64(len(data))); e == nil {
			t.Fatal("Invalid archive passed")
		}
	}
	if _, e := researchpkg.ResearchSource("x.pdf", []byte("%PDF- /OpenAction")); e == nil {
		t.Fatal("Active content passed")
	}
}

func TestResearchGeneration(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)}
	api := backend.Handler(&s)
	var userUpload string
	call := func(user, op string, body any, code int) platform.Fields {
		t.Helper()
		data, _ := json.Marshal(body)
		raw, chunk := body.([]byte)
		if chunk {
			data = raw
		}
		req := httptest.NewRequest("POST", "/api/v1/research/"+op, bytes.NewReader(data))
		req.Header.Set("X-Ledger", "1")
		req.Header.Set("Authorization", "Bearer "+user)
		if chunk {
			req.Header.Set("X-Upload", userUpload)
			req.Header.Set("X-Offset", "0")
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s returned %d %s", op, w.Code, researchpkg.ResearchClip(w.Body.String(), 260))
		}
		var dataOut platform.Fields
		if e := json.Unmarshal(w.Body.Bytes(), &dataOut); e != nil {
			t.Fatal(e)
		}
		return dataOut
	}
	upload := func(name string) platform.Fields {
		t.Helper()
		data := researchExample(t, name)
		begin := call("one", "begin", platform.Fields{"name": name + ".lifeos-research", "size": len(data), "fingerprint": platform.Digest(string(data))}, 200)
		userUpload = begin["id"].(string)
		call("one", "chunk", data, 200)
		return call("one", "finish", platform.Fields{"id": userUpload}, 200)
	}
	act := func(op string, b platform.Fields) platform.Fields {
		return call("one", op, platform.Fields{"id": b["id"], "version": b["version"]}, 200)
	}
	list := func() platform.Fields { return call("one", "library", platform.Fields{}, 200) }
	search := func(who, q string, n float64) {
		t.Helper()
		res := call(who, "search", platform.Fields{"query": platform.Fields{"text": q}}, 200)
		if res["total"] != n {
			t.Fatal(q, res["total"], n)
		}
	}
	b := upload("example")
	search("one", "", 0)
	act("approve", b)
	for _, q := range []string{"ZQTI", "ZQIT", "مُؤَشِّر حَرارَة الرُّبع", "\"Zenith Quadrant Thermal Index\"", "zen*"} {
		search("one", q, 2)
	}
	search("one", "ZQTI -cloud", 1)
	search("two", "ZQTI", 0)
	overview := func(who, q, status, pub string) []any {
		t.Helper()
		return call(who, "search", platform.Fields{"query": platform.Fields{"text": q, "status": status, "publication": pub}}, 200)["concepts"].([]any)
	}
	if len(overview("two", "ZQTI", "", "")) != 0 || len(overview("one", "ZQIT", "", "")) != 0 || len(overview("one", "ZQTI", "", "Other")) != 0 {
		t.Fatal("unrelated term summary")
	}
	for _, term := range []string{"ZQTI", "مُؤَشِّر حَرارَة الرُّبع", "Zenith Quadrant Thermal Index"} {
		group := overview("one", term, "", "Fictional Methods")
		if len(group) != 1 || group[0].(platform.Fields)["batch"] != b["id"] {
			t.Fatal("term identity")
		}
		rows := group[0].(platform.Fields)["sources"].([]any)
		if len(rows) != 2 || rows[0].(platform.Fields)["id"] != "paper1" || rows[1].(platform.Fields)["id"] != "paper2" || rows[0].(platform.Fields)["page"] != float64(2) {
			t.Fatal("timeline")
		}
		if rows[0].(platform.Fields)["claims"].([]any)[0].(platform.Fields)["status"] != "supports" || rows[1].(platform.Fields)["claims"].([]any)[0].(platform.Fields)["status"] != "contradicts" || rows[0].(platform.Fields)["exhibits"].([]any)[0].(platform.Fields)["kind"] != "equation" {
			t.Fatal("evidence omitted")
		}
	}
	if len(overview("one", "ZQTI", "contradicts", "")[0].(platform.Fields)["sources"].([]any)) != 1 {
		t.Fatal("filtered evidence")
	}
	req := platform.Fields{"id": b["id"], "source": "paper1"}
	call("two", "paper", req, 404)
	call("two", "citations", req, 404)
	graph := call("one", "citations", req, 200)
	if graph["direction"] != "citedBy" || graph["unavailable"] != float64(1) || graph["cites"] != float64(0) || graph["links"].([]any)[0].(platform.Fields)["id"] != "paper2" {
		t.Fatal("backlinks", graph)
	}
	other := call("one", "citations", platform.Fields{"id": b["id"], "source": "paper2"}, 200)
	if other["links"].([]any)[0].(platform.Fields)["id"] != "paper1" || other["direction"] != "cites" {
		t.Fatal("forward link", other)
	}
	unavailable := call("one", "citations", platform.Fields{"id": b["id"], "source": "paper1", "direction": "unavailable"}, 200)
	if unavailable["links"].([]any)[0].(platform.Fields)["id"] != nil {
		t.Fatal("unavailable paper exposed a link")
	}
	call("two", "original", req, 404)
	paper := call("one", "paper", req, 200)["paper"].(platform.Fields)
	if paper["passages"].([]any)[0].(platform.Fields)["page"] != float64(2) || call("one", "original", req, 200)["sha256"] != paper["sha256"] {
		t.Fatal("Lost anchor")
	}
	call("one", "entry", platform.Fields{"version": list()["version"], "entry": platform.Fields{"kind": "note", "title": "My note", "package_id": "practice-2", "source": "paper1", "anchor": "p1"}}, 200)
	if upload("example")["duplicate"] != true || upload("reused-revision")["data"].(platform.Fields)["status"] != "failed" {
		t.Fatal("revision identity")
	}
	b2 := upload("revision-2")
	act("approve", b2)
	current := platform.Fields{"id": b2["id"], "source": "paper1"}
	call("two", "changes", current, 404)
	call("one", "citations", req, 404)
	call("one", "changes", req, 404)
	diff := call("one", "changes", current, 200)
	if diff["revision"] != float64(1) || diff["originalChanged"] != true || diff["total"].(float64) < 2 {
		t.Fatal("missing correction", diff)
	}
	passage := false
	for _, v := range diff["items"].([]any) {
		row := v.(platform.Fields)
		if row["kind"] == "Passage" && row["id"] == "p1" && row["action"] == "Edited" && row["anchors"].([]any)[0] == "p1" {
			passage = true
		}
	}
	if !passage {
		t.Fatal("expected a passage edit and current source", diff)
	}
	same := call("one", "changes", platform.Fields{"id": b2["id"], "source": "paper2"}, 200)
	if same["total"] != float64(0) || same["originalChanged"] != false {
		t.Fatal("spurious difference", same)
	}
	search("one", "revised", 1)
	if overview("one", "ZQTI", "", "")[0].(platform.Fields)["batch"] != b2["id"] {
		t.Fatal("old definition after revision")
	}
	call("one", "paper", req, 404)
	call("one", "rollback", platform.Fields{"id": b["id"], "version": b["version"].(float64) + 1, "checksum": b2["id"]}, 200)
	call("one", "citations", current, 404)
	call("one", "citations", req, 200)
	call("one", "changes", current, 404)
	call("one", "changes", req, 404)
	search("one", "revised", 0)
	if overview("one", "ZQTI", "", "")[0].(platform.Fields)["batch"] != b["id"] {
		t.Fatal("stale definition after rollback")
	}
	if _, e := db.Exec("DELETE FROM research_index WHERE batch=$1", b["id"]); e != nil {
		t.Fatal(e)
	}
	call("one", "rebuild", platform.Fields{"id": b["id"], "version": b["version"].(float64) + 1}, 200)
	search("one", "zqti", 2)
	if len(list()["entries"].([]any)) != 1 || len(call("two", "library", platform.Fields{}, 200)["entries"].([]any)) != 0 {
		t.Fatal("Notebook isolation or retention")
	}
	// Export just the current revision before adding a second collection.
	for _, style := range []string{"APA", "Harvard", "IEEE", "BibTeX", "Evidence"} {
		if call("one", "search", platform.Fields{"style": style}, 200)["count"] != float64(2) {
			t.Fatal(style)
		}
	}
	large := upload("hundred")
	if len(large["data"].(platform.Fields)["rows"].([]any)) != 100 {
		t.Fatal("incomplete review")
	}
	act("approve", large)
	res := call("one", "search", platform.Fields{"id": large["id"], "query": platform.Fields{"text": "ZQTI"}}, 200)
	if res["total"] != float64(98) {
		t.Fatal("excluded documents entered the index", res["total"])
	}
	for _, h := range res["items"].([]any) {
		if h.(platform.Fields)["runs"].([]any)[1] != "ZQTI" {
			t.Fatal("excerpt omits acronym")
		}
	}
	call("two", "citations", platform.Fields{"id": large["id"], "source": "paper1"}, 404)
	call("one", "citations", platform.Fields{"id": large["id"], "source": "paper1"}, 200)
	search("two", "ZQTI", 0)
}

func TestResearchChanges(t *testing.T) {
	original := researchpkg.ResearchPaper{Claims: []researchpkg.ResearchClaim{{ID: "edited", Status: "supports", Anchors: []string{"old"}}, {ID: "gone", Text: "Past result", Anchors: []string{"removed"}}}}
	next := researchpkg.ResearchPaper{Claims: []researchpkg.ResearchClaim{{ID: "edited", Status: "contradicts", Anchors: []string{"now"}}}}
	for i := 0; i < 8; i++ {
		next.Passages = append(next.Passages, researchpkg.ResearchPassage{ID: platform.RandomID(), Page: i + 1, Text: "Sample"})
	}
	first := researchpkg.ComparePapers(original, next, 1, 0)
	second := researchpkg.ComparePapers(original, next, 1, first.Size)
	if first.Total != 10 || len(first.Items) != 8 || len(second.Items) != 2 || first.Items[1].Action != "Added" {
		t.Fatal("missing or repeated changes")
	}
	edit := first.Items[0]
	if edit.Action != "Edited" || edit.Fields[0].Name != "Evidence" || edit.Fields[0].Before != "supports" || edit.Fields[0].After != "contradicts" || edit.Anchors[0] != "now" {
		t.Fatal("lost current source or evidence change", edit)
	}
	gone := second.Items[1]
	if gone.Action != "Removed" || gone.ID != "gone" || len(gone.Anchors) > 0 {
		t.Fatal("obsolete source was linked")
	}
}

func TestResearchCitationPages(t *testing.T) {
	p := researchpkg.ResearchPaper{Doc: researchpkg.ResearchDocument{ID: "origin"}}
	b := researchpkg.ResearchBatch{Rows: []researchpkg.ResearchRow{{ID: "origin", Title: "Origin"}, {ID: "old", Title: "Excluded title", Exclude: "duplicate"}}}
	for i := 0; i < 13; i++ {
		id := strconv.Itoa(i)
		b.Rows = append(b.Rows, researchpkg.ResearchRow{ID: id, Title: "Paper " + id})
		p.References = append(p.References, researchpkg.ResearchReference{Source: "origin", Target: id, Citation: "Reference " + id})
	}
	p.References = append(p.References, p.References[0], researchpkg.ResearchReference{Source: "origin", Target: "old", Citation: "Cited only"})
	p.Backlinks = append(p.Backlinks, researchpkg.ResearchReference{Target: "origin", Source: "old"})
	first, e := researchpkg.ResearchCitations(p, b, researchpkg.ResearchInput{})
	if e != nil || len(first.Links) != 10 || first.Cites != 13 || first.CitedBy != 0 || first.Unavailable != 1 || first.Links[0].Records != 2 {
		t.Fatal(first, e)
	}
	last, e := researchpkg.ResearchCitations(p, b, researchpkg.ResearchInput{Offset: 10})
	if e != nil || len(last.Links) != 3 || last.Links[0].ID != "10" {
		t.Fatal(last, e)
	}
	unavailable, e := researchpkg.ResearchCitations(p, b, researchpkg.ResearchInput{Direction: "unavailable"})
	if e != nil || unavailable.Links[0].ID != "" || unavailable.Links[0].Title != "Cited only" {
		t.Fatal("exposed unavailable target")
	}
	if _, e = researchpkg.ResearchCitations(p, b, researchpkg.ResearchInput{Offset: -1}); e == nil {
		t.Fatal("negative offset")
	}
}

func TestResearchExcerpt(t *testing.T) {
	for _, test := range []struct{ raw, q, expected string }{
		{"Résumé of testimony", "resume", "Résumé"},
		{"One. Two; three.", "\"two three\"", "Two; three"},
		{strings.Repeat("نص عربي ", 80) + "مُؤَشِّرُ الحَرارةِ للمكان", "\"مؤشر الحرارة\"", "مُؤَشِّرُ الحَرارةِ"},
		{"اختبار ١٢٣٤٥", "123*", "١٢٣٤٥"},
		{"An atlas of matters and matter", "matter -ignored", "matter"},
	} {
		m, e := researchpkg.ResearchParse(test.q)
		if e != nil {
			t.Fatal(e)
		}
		snippet, runs := researchpkg.ResearchExcerpt(test.raw, m)
		if len(runs) < 2 || runs[1] != test.expected || strings.Join(runs, "") != snippet {
			t.Fatalf("term %q: %q", test.q, runs)
		}
	}
}
