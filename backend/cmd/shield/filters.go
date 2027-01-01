package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"lifeos/backend/internal/shield"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var state = "/var/lib/shield"

type feed struct {
	shield.Source
	Tag, Modified string
}

var feeds = []feed{
	{Source: shield.Source{Name: "light", Category: "Ads and trackers", Hours: 8}},
	{Source: shield.Source{Name: "tif.medium", Category: "Malware, scams and phishing", Hours: 8}},
	{Source: shield.Source{Name: "pro.mini", Category: "Extended ads, trackers and telemetry", Hours: 8}},
	{Source: shield.Source{Name: "gambling", Category: "Family gambling protection", Hours: 8}},
}
var client = &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
var protection sync.Mutex
var history []string

func atomic(file string, b []byte, mode os.FileMode) error {
	if e := os.WriteFile(file+".tmp", b, mode); e != nil {
		return e
	}
	return os.Rename(file+".tmp", file)
}
func validate(r io.Reader, old int, host string) ([]byte, int, error) {
	const size = 32 << 20
	limited := &io.LimitedReader{R: r, N: size + 1}
	scan := bufio.NewScanner(limited)
	set := map[string]bool{}
	for scan.Scan() {
		line := strings.ToLower(strings.TrimSpace(scan.Text()))
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		if !shield.Domain(line) {
			return nil, 0, errors.New("malformed domain")
		}
		for _, critical := range []string{"example.com", "github.com", "raw.githubusercontent.com", "unfiltered.adguard-dns.com", "family.cloudflare-dns.com", "cloudflare-dns.com", "google.com", "microsoft.com", host} {
			if critical == line || strings.HasSuffix(critical, "."+line) {
				return nil, 0, errors.New("critical domain in list")
			}
		}
		set[line] = true
	}
	n := len(set)
	if scan.Err() != nil || limited.N <= 0 || n < 500 || old > 0 && (n < old*65/100 || n > old*150/100) {
		return nil, 0, errors.New("unexpected list size")
	}
	keys := make([]string, 0, n)
	for x := range set {
		keys = append(keys, x)
	}
	sort.Strings(keys)
	return []byte(strings.Join(keys, "\n") + "\n"), n, nil
}
func dataPath(name string) string { return filepath.Join(state, name+".domains") }
func hash(b []byte) string        { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func schedule(f *feed, res *http.Response, now int64) {
	if expires, err := http.ParseTime(res.Header.Get("Expires")); err == nil {
		f.Next = max(f.Next, expires.Unix())
	}
	if v := res.Header.Get("Retry-After"); v != "" {
		if seconds, e := strconv.ParseInt(v, 10, 32); e == nil {
			f.Next = max(f.Next, now+seconds)
		} else if d, e := http.ParseTime(v); e == nil {
			f.Next = max(f.Next, d.Unix())
		}
	}
	for _, entry := range strings.Split(res.Header.Get("Cache-Control"), ",") {
		if s, ok := strings.CutPrefix(strings.TrimSpace(entry), "max-age="); ok {
			if d, e := strconv.ParseInt(s, 10, 32); e == nil {
				f.Next = max(f.Next, now+d)
			}
		}
	}
}
func refresh(f *feed, base string, activate func(string, []byte) error) error {
	now := time.Now().Unix()
	raw, e := os.ReadFile(dataPath(f.Name))
	intact := e == nil && hash(raw) == f.Hash && f.Count > 0
	req, e := http.NewRequest("GET", base+f.Name+"-onlydomains.txt", nil)
	if e != nil {
		return e
	}
	if intact {
		if f.Tag != "" {
			req.Header.Set("If-None-Match", f.Tag)
		}
		if f.Modified != "" {
			req.Header.Set("If-Modified-Since", f.Modified)
		}
	}
	res, e := client.Do(req)
	if e != nil {
		return errors.New("publisher unreachable")
	}
	defer res.Body.Close()
	schedule(f, res, now)
	if res.StatusCode == 304 && intact {
		return nil
	}
	if res.StatusCode != 200 {
		return fmt.Errorf("publisher status %d", res.StatusCode)
	}
	// Respect increases in the publisher's cache horizon, including on a
	// successful check with unchanged normalized content.
	body := bufio.NewReader(res.Body)
	head, _ := body.Peek(4096)
	hours := 8
	for line := range strings.Lines(string(head)) {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), "# Expires: "); ok {
			var wait int
			if _, err := fmt.Sscanf(value, "%d hours", &wait); err == nil && wait >= 8 && wait <= 720 {
				hours = wait
			}
		}
	}
	data, count, e := validate(body, f.Count, os.Getenv("SHIELD_HOST"))
	if e != nil {
		return e
	}
	if hash(data) != f.Hash || !intact {
		if e = activate(f.Name, data); e != nil {
			return e
		}
		f.Hash = hash(data)
		f.Count = count
		f.Changed = now
	}
	f.Hours = hours
	f.Tag = res.Header.Get("ETag")
	f.Modified = res.Header.Get("Last-Modified")
	return nil
}
func record(f *feed, now int64, e error) {
	result := "unchanged"
	if e != nil {
		f.Failures++
		f.Error = e.Error()
		result = f.Error
		f.Next = max(f.Next, now+min(21600, int64(120)<<min(8, f.Failures)))
	} else {
		f.Checked = now
		f.Error = ""
		f.Failures = 0
		f.Next = max(f.Next, now+3600*int64(f.Hours))
		if f.Changed >= now {
			result = "updated"
		}
	}
	f.Next += int64(rand.IntN(180))
	history = append([]string{time.Unix(now, 0).UTC().Format(time.RFC3339) + " · " + f.Name + " · " + result}, history...)
	history = history[:min(48, len(history))]
}
func update() {
	for {
		for i := range feeds {
			protection.Lock()
			f := feeds[i]
			protection.Unlock()
			now := time.Now().Unix()
			if disabled.Load()&(1<<i) != 0 || now < f.Next {
				continue
			}
			e := refresh(&f, "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/wildcard/", activate)
			protection.Lock()
			record(&f, now, e)
			feeds[i] = f
			body, _ := json.Marshal(feeds)
			_ = atomic(state+"/scheduler.json", body, 0600)
			body, _ = json.Marshal(history)
			_ = atomic(state+"/events.json", body, 0600)
			protection.Unlock()
		}
		time.Sleep(time.Minute)
	}
}
func recoverList(f feed) (feed, bool) {
	path := dataPath(f.Name)
	valid := func(b []byte) bool { return f.Count > 0 && hash(b) == f.Hash }
	if b, e := os.ReadFile(path); e == nil && valid(b) {
		return f, true
	}
	backup, e := os.ReadFile(path + ".previous")
	if e != nil {
		return f, false
	}
	if !valid(backup) {
		var meta feed
		raw, e := os.ReadFile(path + ".previous.json")
		if e != nil || json.Unmarshal(raw, &meta) != nil || meta.Name != f.Name || meta.Count < 500 || hash(backup) != meta.Hash {
			return f, false
		}
		f = meta
	}
	if atomic(path, backup, 0600) != nil {
		return f, false
	}
	f.Error = "Recovered previous verified list"
	f.Next = time.Now().Unix()
	return f, true
}
func previousList(name string) error {
	protection.Lock()
	defer protection.Unlock()
	for _, f := range feeds {
		if f.Name != name || f.Hash == "" {
			continue
		}
		path := dataPath(name)
		b, e := os.ReadFile(path)
		if e != nil || hash(b) != f.Hash {
			return nil
		} // Never overwrite a sound backup with damaged data.
		meta, e := json.Marshal(f)
		if e != nil {
			return e
		}
		if e = atomic(path+".previous", b, 0600); e != nil {
			return e
		}
		return atomic(path+".previous.json", meta, 0600)
	}
	return nil
}
func restore() {
	var saved []feed
	raw, _ := os.ReadFile(state + "/scheduler.json")
	if json.Unmarshal(raw, &saved) == nil {
		for i, f := range feeds {
			for _, prior := range saved {
				if f.Name == prior.Name {
					if prior, ok := recoverList(prior); ok {
						feeds[i] = prior
						feeds[i].Category, feeds[i].Hours = f.Category, max(f.Hours, prior.Hours)
					} else {
						feeds[i].Error = "Local integrity check failed"
					}
				}
			}
		}
	}
	raw, _ = os.ReadFile(state + "/events.json")
	_ = json.Unmarshal(raw, &history)
}
