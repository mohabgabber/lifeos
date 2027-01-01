package main

import (
	"lifeos/backend/internal/shield"
	"net"
	"sync"
	atom "sync/atomic"
	"time"
)

// Stable category bits. Only suffixes under the service's own control belong
// here. Shared CDNs, identity providers and hosting platforms are excluded.
var services = map[string]uint8{
	"facebook.com": 1, "instagram.com": 1, "threads.net": 1, "x.com": 1, "twitter.com": 1, "snapchat.com": 1, "reddit.com": 1,
	"tiktok.com": 2, "tiktokcdn.com": 2, "tiktokv.com": 2,
	"steampowered.com": 4, "steamcommunity.com": 4, "epicgames.com": 4, "roblox.com": 4,
	"netflix.com": 8, "nflxvideo.net": 8, "disneyplus.com": 8, "youtube.com": 8, "googlevideo.com": 8, "primevideo.com": 8,
}

type capture struct {
	scope string
	data  shield.Trace
}

var diag = struct {
	sync.Mutex
	windows map[string]*capture
}{windows: make(map[string]*capture)}
var tracing atom.Int32

func eraseWindow(key string) {
	if v := diag.windows[key]; v != nil {
		clear(v.data.Events)
		delete(diag.windows, key)
		tracing.Add(-1)
	}
}
func traceRequest(req shield.Lookup, p shield.Peer) *shield.Trace {
	diag.Lock()
	defer diag.Unlock()
	now := time.Now().Unix()
	v := diag.windows[p.Key]
	if v != nil && v.data.Until <= now {
		eraseWindow(p.Key)
		v = nil
	}
	switch req.Trace {
	case "start":
		eraseWindow(p.Key)
		v = &capture{scope: req.Scope, data: shield.Trace{Until: now + 300}}
		diag.windows[p.Key] = v
		tracing.Add(1)
	case "stop":
		eraseWindow(p.Key)
		return &shield.Trace{}
	case "read":
	default:
		return nil
	}
	if v == nil || v.scope != req.Scope {
		return &shield.Trace{}
	}
	return &shield.Trace{Until: v.data.Until, Events: append([]shield.Observation{}, v.data.Events...)}
}
func observe(p shield.Peer, name, result string, mask uint8) {
	if !shield.Domain(name) || mask == 255 {
		return
	}
	diag.Lock()
	defer diag.Unlock()
	v := diag.windows[p.Key]
	if v == nil {
		return
	}
	now := time.Now().Unix()
	if v.data.Until <= now {
		eraseWindow(p.Key)
		return
	}
	switch {
	case mask&2 != 0:
		result = "Threat"
	case mask&8 != 0:
		result = "Family"
	case mask&1 != 0:
		result = "Ads and trackers"
	case mask&4 != 0:
		result = "Extended tracking protection"
	case mask == 16:
		result = "Custom rule"
	case mask == 32:
		result = "Private address rejected"
	case mask == 64:
		result = "Blocked service"
	}
	events := v.data.Events
	if len(events) == 50 {
		copy(events, events[1:])
		events = events[:49]
	}
	v.data.Events = append(events, shield.Observation{At: now, Domain: name, Result: result})
}

var hardened sync.Map

func isHardened(p shield.Peer) bool { _, ok := hardened.Load(p.Key); return ok }
func effective(p shield.Peer) shield.Peer {
	if isHardened(p) {
		// Preserve all configured groups and the Family upstream when adding
		// protection. No signal can remove an administrator's restriction.
		p.Extra = 7
	}
	return p
}
func pruneDiagnostics(current map[string]shield.Peer) {
	live := map[string]bool{}
	for _, p := range current {
		live[p.Key] = true
	}
	diag.Lock()
	for key, v := range diag.windows {
		if !live[key] || v.data.Until <= time.Now().Unix() {
			eraseWindow(key)
		}
	}
	diag.Unlock()
	hardened.Range(func(k, v any) bool {
		if !live[k.(string)] {
			hardened.Delete(k)
		}
		return true
	})
}

// Only reachable inside WireGuard. The authenticated source address determines
// the peer. A phone can request additional coverage for its own tunnel only.
func policySignals() {
	c, e := net.ListenPacket("udp4", "10.73.0.1:52820")
	if e != nil {
		panic("cannot bind tunnel policy listener")
	}
	defer c.Close()
	var msg [4]byte
	for {
		n, from, e := c.ReadFrom(msg[:])
		if e != nil {
			return
		}
		if n != 3 || msg[0] != 1 || msg[1] > 1 {
			continue
		}
		p, ok := (*assigned.Load())[from.(*net.UDPAddr).IP.String()]
		if !ok {
			continue
		}
		if msg[1] == 1 {
			hardened.Store(p.Key, true)
		} else {
			hardened.Delete(p.Key)
		}
		_, _ = c.WriteTo(msg[:n], from)
	}
}
