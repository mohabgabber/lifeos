package main

import (
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"
)

// Operational data is intentionally ephemeral and contains no member or device identifiers.
type clientSample struct {
	Platform string `json:"platform"`
	Build    int    `json:"build"`
	Area     string `json:"area"`
	Phase    string `json:"phase"`
	MS       int    `json:"ms"`
	Outcome  string `json:"outcome"`
}
type observedSample struct {
	clientSample
	At int64 `json:"at"`
}

var clientPerf struct {
	sync.Mutex
	ring []observedSample
}

func (s *server) clientTimings(w http.ResponseWriter, r *http.Request) (any, error) {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	me, e := sessionMember(ctx, tx, r)
	if e != nil {
		return nil, e
	}
	var input struct {
		Items []clientSample `json:"items"`
	}
	if r.Method == "GET" {
		if me.Role != "owner" {
			return nil, forbidden
		}
	} else {
		if e = decode(r, &input); e != nil {
			return nil, e
		}
		if len(input.Items) == 0 || len(input.Items) > 24 {
			return nil, bad("Invalid timing batch")
		}
		for _, x := range input.Items {
			if !slices.Contains([]string{"windows", "android"}, x.Platform) || x.Build < 20600 || x.Build > 999999 || x.MS < 0 || x.MS > 120000 ||
				!slices.Contains([]string{"shell", "shield", "projects", "health", "daily", "cinema", "music", "learning", "careers", "listen", "library-desk", "preferences", "handoff", "updates"}, x.Area) ||
				!slices.Contains([]string{"baseline", "speculate", "baselineUse", "disk", "ahead", "cold", "warm", "resume", "restored", "decode", "request", "paint", "verify", "transfer", "reuse", "freeze", "frame", "memory", "setup", "failure", "tab", "register", "policy", "tunnel", "direct", "tor", "change", "enroll", "piper", "kokoro", "instant", "cloud"}, x.Phase) ||
				!slices.Contains([]string{"ok", "failed", "slow"}, x.Outcome) {
				return nil, bad("Invalid performance sample")
			}
		}
		if e = tx.Rollback(); e != nil {
			return nil, e
		}
		if e = s.limit(ctx, "timings/"+me.ID, 24); e != nil {
			return nil, e
		}
	}
	now := time.Now().Unix()
	clientPerf.Lock()
	defer clientPerf.Unlock()
	clientPerf.ring = slices.DeleteFunc(clientPerf.ring, func(x observedSample) bool { return x.At < now-86400 })
	if r.Method == "GET" {
		return fields{"unmatchedBarcodesSinceRestart": missedBarcodes.Load(), "samples": slices.Clone(clientPerf.ring), "summary": timingSummary(clientPerf.ring)}, nil
	}
	for _, x := range input.Items {
		clientPerf.ring = append(clientPerf.ring, observedSample{x, now})
	}
	if len(clientPerf.ring) > 1024 {
		clientPerf.ring = slices.Clone(clientPerf.ring[len(clientPerf.ring)-1024:])
	}
	return done, nil
}

// These are sampled observations. Do not interpret their percentiles
// as end-to-end benchmarks across all requests.
func timingSummary(samples []observedSample) fields {
	groups := map[string][]int{}
	failures := map[string]int{}
	slow := map[string]int{}
	for _, s := range samples {
		k := strconv.Itoa(s.Build) + "/" + s.Platform + "/" + s.Area + "/" + s.Phase
		if _, ok := groups[k]; !ok {
			groups[k] = nil
		}
		if s.Outcome == "failed" {
			failures[k]++
			continue
		}
		groups[k] = append(groups[k], s.MS)
		if s.Outcome == "slow" {
			slow[k]++
		}
	}
	out := fields{}
	for k, group := range groups {
		slices.Sort(group)
		n := len(group)
		result := fields{"count": n, "failures": failures[k], "slow": slow[k]}
		if n > 0 {
			result["p50"] = group[(n-1)/2]
			result["p95"] = group[(n*95-1)/100]
		}
		out[k] = result
	}
	return out
}
