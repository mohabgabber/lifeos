package main

import (
	"encoding/json"
	"fmt"
	"lifeos/backend/internal/shield"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestShieldFilterValidation(t *testing.T) {
	var b strings.Builder
	for i := range 600 {
		fmt.Fprintf(&b, "ad%d.example.org\n", i)
	}
	raw := b.String()
	for _, bad := range []string{"", raw + "google.com\n", raw + "<html>", raw + "lifeos.example.com\n"} {
		if _, _, e := validate(strings.NewReader(bad), 0, "lifeos.example.com"); e == nil {
			t.Fatal("accepted invalid list")
		}
	}
	if _, n, e := validate(strings.NewReader(raw+raw), 0, ""); e != nil || n != 600 {
		t.Fatal(e, n)
	}
	if _, _, e := validate(strings.NewReader(raw), 2000, ""); e == nil {
		t.Fatal("unexpected drop")
	}
	if _, _, e := validate(strings.NewReader(raw), 200, ""); e == nil {
		t.Fatal("unexpected growth")
	}
}
func TestShieldFailureKeepsWorkingList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "86400")
		w.WriteHeader(429)
	}))
	defer srv.Close()
	f := feed{Source: shield.Source{Name: "fixture", Hash: "previous", Count: 2000, Hours: 24}}
	now := time.Now().Unix()
	e := refresh(&f, srv.URL+"/", func(string, []byte) error { t.Fatal("unverified update"); return nil })
	if e == nil || f.Hash != "previous" || f.Next < now+86400 {
		t.Fatal("bad backoff or lost state")
	}
}
func TestShieldPolicy(t *testing.T) {
	rules := Rules{"blocked.example": 2}
	p := shield.Peer{Rules: []shield.Rule{{Domain: "allow.blocked.example", Allow: true, Until: 999}}}
	if verdict("allow.blocked.example", p, rules, 500) != 0 || verdict("allow.blocked.example", p, rules, 1000) != 2 || verdict("allow.blocked.example", shield.Peer{}, rules, 500) != 2 {
		t.Fatal("exception leaked")
	}
}

func TestShieldPublisherSnapshots(t *testing.T) {
	dir := os.Getenv("SHIELD_TEST_LISTS")
	if dir == "" {
		t.Skip("optional offline publisher snapshots")
	}
	for _, source := range feeds {
		f, e := os.Open(filepath.Join(dir, source.Name+".txt"))
		if e != nil {
			t.Fatal(e)
		}
		data, n, e := validate(f, 0, "vpn.example.test")
		f.Close()
		if e != nil || n < 500 || len(data) == 0 {
			t.Fatal(source.Name, n, e)
		}
		t.Log(source.Name, n)
	}
}
func TestShieldRestartAndCaching(t *testing.T) {
	prev, orig, ev := state, feeds, history
	defer func() { state = prev; feeds = orig; history = ev }()
	state = t.TempDir()
	var b strings.Builder
	for i := range 600 {
		fmt.Fprintf(&b, "ad%d.example.org\n", i)
	}
	data := []byte(b.String())
	f := feed{Source: shield.Source{Name: "test", Hours: 8, Count: 600, Hash: hash(data)}, Tag: "etag"}
	feeds = []feed{f}
	path := dataPath(f.Name)
	write := func(name string, raw []byte) {
		if err := atomic(name, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(path, data)
	if e := previousList(f.Name); e != nil {
		t.Fatal(e)
	}
	f.Hash = hash([]byte("later"))
	raw, _ := json.Marshal([]feed{f})
	write(state+"/scheduler.json", raw)
	write(path, []byte("damage"))
	restore()
	recovered := feeds[0]
	raw, _ = os.ReadFile(path)
	if hash(raw) != hash(data) || recovered.Hash != hash(data) || recovered.Error == "" {
		t.Fatal("backup not restored")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") != "etag" {
			t.Error("missing conditional request")
		}
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.WriteHeader(304)
	}))
	defer srv.Close()
	now := time.Now().Unix()
	e := refresh(&recovered, srv.URL+"/", func(string, []byte) error { t.Fatal("unexpected replacement"); return nil })
	record(&recovered, now, e)
	if e != nil || recovered.Next < now+86400 || recovered.Checked == 0 || recovered.Changed != 0 {
		t.Fatal("invalid no-change result")
	}
}
func TestShieldModulesAndLookup(t *testing.T) {
	old := policy.Load()
	defer policy.Store(old)
	rules := Rules{"metric.example": 4, "risk.example": 2}
	policy.Store(&rules)
	if explain("metric.example", shield.Peer{}).Blocked {
		t.Fatal("wrong profile")
	}
	for i, f := range feeds {
		if f.Name != shield.Sources[i] {
			t.Fatal("source order drift")
		}
	}
	disabled.Store(4)
	if explain("sub.metric.example", shield.Peer{Profile: "Maximum privacy"}).Blocked {
		t.Fatal("disabled source active")
	}
	disabled.Store(0)
	d := explain("sub.metric.example", shield.Peer{Profile: "Custom", Modules: 4})
	if !d.Blocked || d.Match != "metric.example" || len(d.Sources) != 1 {
		t.Fatal("wrong attribution")
	}
	if !explain("risk.example", shield.Peer{Profile: "Performance"}).Blocked {
		t.Fatal("threats disabled")
	}
}

func TestShieldPostActivationRollback(t *testing.T) {
	old, orig, dir := policy.Load(), feeds, state
	defer func() { policy.Store(old); feeds = orig; state = dir }()
	state = t.TempDir()
	feeds = []feed{{Source: shield.Source{Name: "fixture"}}}
	active := Rules{canary: 255, "old.example": 1}
	policy.Store(&active)
	var calls int
	check := func() bool { calls++; return calls == 1 }
	e := activateWithProbe("fixture", []byte("new.example\n"), check)
	if e == nil || calls != 2 || policy.Load() != &active {
		t.Fatal("failed to roll back after failed DNS health check")
	}
	if _, err := os.Stat(dataPath("fixture")); !os.IsNotExist(err) {
		t.Fatal("unverified candidate persisted")
	}
	if e = activateWithProbe("fixture", []byte("new.example\n"), func() bool { return true }); e != nil || (*policy.Load())["new.example"] != 1 {
		t.Fatal("verified candidate rejected", e)
	}
}

func TestShieldExtendedPublisherExpiry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "# Expires: 48 hours")
		for i := range 800 {
			fmt.Fprintf(w, "ad%d.example.org\n", i)
		}
	}))
	defer srv.Close()
	f := feed{Source: shield.Source{Name: "fixture", Hours: 8}}
	now := time.Now().Unix()
	if e := refresh(&f, srv.URL+"/", func(string, []byte) error { return nil }); e != nil {
		t.Fatal(e)
	}
	prior := history
	defer func() { history = prior }()
	record(&f, now, nil)
	if f.Hours != 48 || f.Next < now+48*3600 {
		t.Fatal("ignored publisher expiry")
	}
}
