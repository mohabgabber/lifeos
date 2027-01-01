package main

import (
	"encoding/json"
	"io"
	"lifeos/backend/internal/shield"
	"net"
	"os"
	"time"
)

// Management is local to the shared report directory. A lookup is a policy
// simulation, never a DNS request. Do not log queries or resolved names.
func serveLookup() {
	const path = "/run/shield/report/lookup.sock"
	_ = os.Remove(path)
	listener, e := net.Listen("unix", path)
	if e != nil {
		panic("cannot open policy lookup socket")
	}
	defer listener.Close()
	if os.Chmod(path, 0660) != nil {
		panic("policy socket permissions")
	}
	for {
		c, e := listener.Accept()
		if e != nil {
			return
		}
		_ = c.SetDeadline(time.Now().Add(time.Second))
		var req shield.Lookup
		if json.NewDecoder(io.LimitReader(c, 1024)).Decode(&req) == nil && (shield.Domain(req.Domain) || req.Trace != "" && len(req.Scope) == 64) {
			for _, p := range *assigned.Load() {
				if p.ID != req.ID {
					continue
				}
				if req.Trace != "" {
					_ = json.NewEncoder(c).Encode(shield.Decision{Trace: traceRequest(req, p)})
				} else {
					_ = json.NewEncoder(c).Encode(explain(req.Domain, effective(p)))
				}
				break
			}
		}
		c.Close()
	}
}
func explain(name string, p shield.Peer) shield.Decision {
	mask, d := match(name, p, *policy.Load(), time.Now().Unix())
	out := shield.Decision{Blocked: mask != 0, Match: d}
	if d == "" {
		return out
	}
	if mask == 64 {
		out.Categories = []string{"Blocked service"}
		return out
	}
	if mask == 16 || mask == 0 {
		out.Categories = []string{"Custom rule"}
		return out
	}
	if d == canary {
		out.Categories = []string{"Shield diagnostic"}
		return out
	}
	protection.Lock()
	defer protection.Unlock()
	for i, f := range feeds {
		if mask&(1<<i) == 0 {
			continue
		}
		out.Sources = append(out.Sources, "HaGeZi "+f.Name)
		out.Categories = append(out.Categories, f.Category)
	}
	return out
}
