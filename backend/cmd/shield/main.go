package main

import (
	"encoding/json"
	"fmt"
	"lifeos/backend/internal/shield"
	"net"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	config = "/run/shield/control/peers.json"
	report = "/run/shield/report/status.json"
)

var totals = map[string]shield.Traffic{}
var stats sync.Mutex

func count(id string, mask uint8) {
	if id == "" || mask == 255 {
		return
	}
	stats.Lock()
	defer stats.Unlock()
	t := totals[id]
	t.Queries++
	if mask != 0 {
		t.Blocked++
	}
	if mask != 255 && mask&2 != 0 {
		t.Threats++
	}
	if mask != 255 {
		switch {
		case mask&2 != 0:
		case mask&8 != 0:
			t.Family++
		case mask&1 != 0:
			t.Ads++
		case mask&4 != 0:
			t.Extended++
		}
	}
	totals[id] = t
}
func execWG(args ...string) (string, error) {
	raw, e := exec.Command("wg", args...).Output()
	return strings.TrimSpace(string(raw)), e
}

var egressPolicy string

func limitOutbound(allowed map[string]shield.Peer, routes []shield.MeshRoute) error {
	var changes []string
	for _, peer := range allowed {
		if peer.MeshOnly {
			changes = append(changes, "add element inet shield lan4 { "+peer.IP()+" }", "add element inet shield lan6 { "+peer.IPv6()+" }")
		}
		if peer.TorTCP && !peer.MeshOnly {
			changes = append(changes, "add element inet shield tor4 { "+peer.IP()+" }", "add element inet shield tor6 { "+peer.IPv6()+" }")
		}
		if peer.WebOnly {
			changes = append(changes, "add element inet shield web4 { "+peer.IP()+" }", "add element inet shield web6 { "+peer.IPv6()+" }")
		}
	}
	sort.Strings(changes)
	next := "flush set inet shield tor4\nflush set inet shield tor6\nflush set inet shield lan4\nflush set inet shield lan6\nflush set inet shield web4\nflush set inet shield web6\n" + strings.Join(changes, "\n") + "\n"
	leases := meshLeases(allowed, routes, time.Now().Unix())
	next += "flush set inet shield mesh4\nflush set inet shield mesh6\n" + leases
	if leases == "" && next == egressPolicy {
		return nil
	}
	cmd := exec.Command("nft", "-f", "-")
	cmd.Stdin = strings.NewReader(next)
	if e := cmd.Run(); e != nil {
		return e
	}
	egressPolicy = next
	return nil
}
func apply(key string) map[string]shield.Traffic {
	var c shield.Config
	raw, e := os.ReadFile(config)
	if e != nil || json.Unmarshal(raw, &c) != nil || time.Since(c.Stamp) > 70*time.Second || c.Stamp.After(time.Now().Add(time.Minute)) || key != c.Gateway || c.Disabled >= 15 {
		c.Peers = nil
	} else {
		disabled.Store(uint32(c.Disabled))
	}
	if !healthy.Load() {
		c.Peers = nil
	}
	allowed := map[string]shield.Peer{}
	clients := map[string]shield.Peer{}
	for _, p := range c.Peers {
		if !shield.Public(p.Key) || p.Slot < 2 || p.Slot > 254 {
			continue
		}
		allowed[p.Key] = p
		clients[p.IP()] = p
		clients[p.IPv6()] = p
	}
	dump, e := execWG("show", "wg0", "dump")
	if e != nil {
		panic("WireGuard unavailable")
	}
	seen := map[string]bool{}
	traffic := map[string]shield.Traffic{}
	for _, line := range strings.Split(dump, "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 8 {
			continue
		}
		pub := fields[0]
		p, ok := allowed[pub]
		if !ok || !strings.Contains(fields[3], p.IP()+"/32") || !strings.Contains(fields[3], p.IPv6()+"/128") {
			if _, e = execWG("set", "wg0", "peer", pub, "remove"); e != nil {
				panic("cannot revoke peer")
			}
			continue
		}
		seen[pub] = true
		stats.Lock()
		t := totals[p.ID]
		stats.Unlock()
		t.Hardened = isHardened(p)
		t.Handshake, _ = strconv.ParseInt(fields[4], 10, 64)
		t.Received, _ = strconv.ParseInt(fields[5], 10, 64)
		t.Sent, _ = strconv.ParseInt(fields[6], 10, 64)
		traffic[p.ID] = t
	}
	if e = limitOutbound(allowed, c.Mesh); e != nil {
		_ = exec.Command("ip", "link", "set", "wg0", "down").Run()
		panic("egress policy unavailable")
	}
	assigned.Store(&clients)
	publishTickets(allowed)
	pruneDiagnostics(clients)
	stats.Lock()
	for id := range totals {
		if _, ok := traffic[id]; !ok {
			delete(totals, id)
		}
	}
	stats.Unlock()
	for k, p := range allowed {
		if !seen[k] {
			if _, e = execWG("set", "wg0", "peer", k, "allowed-ips", p.IP()+"/32,"+p.IPv6()+"/128"); e != nil {
				panic("peer rejected")
			}
		}
		// Publish only after both WireGuard and the egress policy succeeded.
		t := traffic[p.ID]
		t.AppliedPolicy = p.Revision(key, c.Disabled)
		traffic[p.ID] = t
	}
	return traffic
}
func main() {
	if len(os.Args) == 2 && os.Args[1] == "link" {
		if serveLinks() != nil {
			panic("Shield HTTPS link unavailable")
		}
		return
	}
	if os.Getenv("SHIELD_ISOLATED") != "yes" {
		panic("requires isolated gateway namespace")
	}
	key, e := execWG("show", "wg0", "public-key")
	if e != nil || !shield.Public(key) {
		panic("missing gateway key")
	}
	restore()
	candidate, e := compile("", nil)
	if e != nil {
		panic("failed to load verified filters")
	}
	policy.Store(&candidate)
	assigned.Store(&map[string]shield.Peer{})
	go serveLookup()
	go policySignals()
	go serveDNS("10.73.0.1:53")
	go serveDNS("[fd73:4c69:6665::1]:53")
	var initial shield.Config
	if raw, err := os.ReadFile(config); err == nil && json.Unmarshal(raw, &initial) == nil && initial.Gateway == key && initial.Disabled < 15 {
		disabled.Store(uint32(initial.Disabled))
	}
	go func() {
		for !probe() {
			time.Sleep(3 * time.Second)
		}
		update()
	}()
	var previous shield.Report
	var measured *Rules
	var counts [16]int
	for {
		r := shield.Report{Gateway: key, Exit4: os.Getenv("SHIELD_EXIT4"), Exit6: os.Getenv("SHIELD_EXIT6")}
		before := time.Now()
		r.Resolver = probe()
		r.Latency = time.Since(before).Milliseconds()
		lastPolicy, _ := os.Stat(config)
		protection.Lock()
		canaryHealthy := testBlocked()
		r.Filter = canaryHealthy
		off := uint8(disabled.Load())
		for i, x := range feeds {
			src := x.Source
			src.Disabled = off&(1<<i) != 0
			if src.Disabled {
				src.Next = 0
			}
			r.Sources = append(r.Sources, src)
			if !src.Disabled && x.Count == 0 {
				r.Filter = false
			}
		}
		r.History = append([]string{}, history...)
		protection.Unlock()
		if next := policy.Load(); next != measured {
			counts = [16]int{}
			for _, v := range *next {
				if v < 16 {
					counts[v]++
				}
			}
			measured = next
		}
		for mask, n := range counts {
			if uint8(mask)&^off != 0 {
				r.Rules += n
			}
		}
		r.IPv4 = route("1.1.1.1")
		r.IPv6 = route("2606:4700:4700::1111")
		// Keep established peers through transient upstream failures. The
		// last verified filters remain active and DNS fails closed.
		healthy.Store(canaryHealthy && (r.Filter || healthy.Load() && r.Rules > 0))
		r.Traffic = apply(key)
		// Listener detection is not proof that a Tor circuit is usable.
		if os.Getenv("SHIELD_TOR") == "yes" {
			r.TorListener = true
			for _, addr := range []string{"10.73.0.1:9040", "[fd73:4c69:6665::1]:9040"} {
				c, err := net.DialTimeout("tcp", addr, 250*time.Millisecond)
				if err != nil {
					r.TorListener = false
					break
				}
				_ = c.Close()
			}
		}
		r.Timestamp = time.Now().Unix()
		if elapsed := r.Timestamp - previous.Timestamp; elapsed > 0 {
			for id, t := range r.Traffic {
				if last, ok := previous.Traffic[id]; ok {
					t.DownRate = max(0, t.Sent-last.Sent) / elapsed
					t.UpRate = max(0, t.Received-last.Received) / elapsed
					r.Traffic[id] = t
				}
			}
		}
		previous = r
		data, _ := json.Marshal(r)
		if e = atomic(report, data, 0644); e != nil {
			fmt.Println("status write failed")
		}
		for n := 0; n < 20; n++ {
			time.Sleep(250 * time.Millisecond)
			info, err := os.Stat(config)
			if err == nil && (lastPolicy == nil || !os.SameFile(info, lastPolicy) || !info.ModTime().Equal(lastPolicy.ModTime())) {
				break
			}
		}
	}
}
func route(ip string) bool {
	if net.ParseIP(ip) == nil {
		return false
	}
	b, e := exec.Command("ip", "route", "get", ip).Output()
	return e == nil && strings.Contains(string(b), "dev eth0")
}
