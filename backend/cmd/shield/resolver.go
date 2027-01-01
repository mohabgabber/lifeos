package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"golang.org/x/net/dns/dnsmessage"
	"io"
	"lifeos/backend/internal/shield"
	"net"
	"os"
	"strings"
	atom "sync/atomic"
	"time"
)

type Rules map[string]uint8

var policy atom.Pointer[Rules]
var assigned atom.Pointer[map[string]shield.Peer]
var healthy atom.Bool
var disabled atom.Uint32
var canary = "blocked.lifeos.invalid"

func compile(change string, data []byte) (Rules, error) {
	rules := Rules{canary: 255}
	protection.Lock()
	set := append([]feed{}, feeds...)
	protection.Unlock()
	for i, src := range set {
		var b []byte
		if change == src.Name {
			b = data
		} else {
			if src.Hash == "" {
				continue
			}
			b, _ = os.ReadFile(dataPath(src.Name))
			if hash(b) != src.Hash {
				return nil, errors.New("previous list damaged")
			}
		}
		for line := range bytes.Lines(b) {
			if v := strings.TrimSpace(string(line)); v != "" {
				rules[v] |= 1 << i
			}
		}
	}
	return rules, nil
}
func verdict(name string, p shield.Peer, rules Rules, now int64) uint8 {
	m, _ := match(name, p, rules, now)
	return m
}
func match(name string, p shield.Peer, rules Rules, now int64) (uint8, string) {
	if name == canary {
		return 255, canary
	}
	mask := p.Filters() &^ uint8(disabled.Load())
	for d := name; d != ""; {
		for _, rule := range p.Rules {
			if d == rule.Domain && rule.Start <= now && (rule.Until == 0 || now < rule.Until) {
				if rule.Allow {
					return 0, d
				}
				return 16, d
			}
		}
		_, d, _ = strings.Cut(d, ".")
	}
	for d := name; d != ""; {
		if services[d]&p.Services != 0 {
			return 64, d
		}
		_, d, _ = strings.Cut(d, ".")
	}
	for d := name; d != ""; {
		if n := rules[d] & mask; n != 0 {
			return n, d
		}
		_, d, _ = strings.Cut(d, ".")
	}
	return 0, ""
}
func activate(name string, data []byte) error {
	return activateWithProbe(name, data, probe)
}
func activateWithProbe(name string, data []byte, check func() bool) error {
	candidate, e := compile(name, data)
	if e != nil {
		return e
	}
	if verdict(canary, shield.Peer{}, candidate, 0) == 0 || verdict("example.com", shield.Peer{}, candidate, 0) != 0 || !check() {
		return errors.New("candidate health check failed")
	}
	previous := policy.Swap(&candidate)
	if !check() || !testBlocked() {
		policy.Store(previous)
		return errors.New("resolver failed after update")
	}
	if e = previousList(name); e == nil {
		e = atomic(dataPath(name), data, 0600)
	}
	if e != nil {
		policy.Store(previous)
		return errors.New("could not persist verified list")
	}
	return nil
}
func relay(raw []byte, tcp bool, p shield.Peer) ([]byte, error) {
	src := "127.0.0.1"
	switch {
	case p.Profile == "Family" || p.FamilyDNS:
		src = "127.0.0.2"
	case p.Upstream == "AdGuard":
		src = "127.0.0.3"
	case p.Upstream == "Cloudflare":
		src = "127.0.0.4"
	}
	if src != "127.0.0.1" {
		return queryResolver(raw, tcp, src)
	}
	return automatic(raw, tcp, queryResolver)
}

// A resolver may explicitly refuse a query on a hosting network. Retry
// transient failures only, never NXDOMAIN, filtered answers or Family rules.
func automatic(raw []byte, tcp bool, query func([]byte, bool, string) ([]byte, error)) ([]byte, error) {
	b, e := query(raw, tcp, "127.0.0.1")
	if e == nil && len(b) >= 12 && b[3]&15 != 2 && b[3]&15 != 5 {
		return b, nil
	}
	return query(raw, tcp, "127.0.0.3")
}
func queryResolver(raw []byte, tcp bool, src string) ([]byte, error) {
	dial := net.Dialer{Timeout: 2 * time.Second, LocalAddr: &net.UDPAddr{IP: net.ParseIP(src)}}
	network := "udp"
	if tcp {
		network = "tcp"
		dial.LocalAddr = &net.TCPAddr{IP: net.ParseIP(src)}
	}
	c, e := dial.Dial(network, "127.0.0.1:5353")
	if e != nil {
		return nil, e
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(4 * time.Second))
	if tcp {
		if e = writeTCP(c, raw); e != nil {
			return nil, e
		}
		return readTCP(c)
	}
	if _, e = c.Write(raw); e != nil {
		return nil, e
	}
	b := make([]byte, 65535)
	n, e := c.Read(b)
	return b[:n], e
}
func readTCP(c net.Conn) ([]byte, error) {
	var size uint16
	if e := binary.Read(c, binary.BigEndian, &size); e != nil {
		return nil, e
	}
	b := make([]byte, size)
	_, e := io.ReadFull(c, b)
	return b, e
}
func writeTCP(c net.Conn, b []byte) error {
	if e := binary.Write(c, binary.BigEndian, uint16(len(b))); e != nil {
		return e
	}
	_, e := c.Write(b)
	return e
}
func answer(raw []byte, p shield.Peer, tcp bool) []byte {
	var q dnsmessage.Message
	if q.Unpack(raw) != nil || q.Response || len(q.Questions) != 1 || q.OpCode != 0 {
		return nil
	}
	name := strings.TrimSuffix(strings.ToLower(q.Questions[0].Name.String()), ".")
	now := time.Now().Unix()
	p = effective(p)
	blocked, matched := match(name, p, *policy.Load(), now)
	result := "Resolver failed"
	if p.ID != "" && tracing.Load() > 0 {
		defer func() { observe(p, name, result, blocked) }()
	}
	if blocked == 0 && matched != "" {
		for _, rule := range p.Rules {
			if rule.Domain != matched || rule.Start > now || rule.Until != 0 && rule.Until <= now {
				continue
			}
			if rule.Address != "" {
				result = "DNS record"
				return recordAnswer(q, p, rule.Address)
			}
			break
		}
	}
	if blocked == 0 {
		// Strip client subnet and other query extensions before relaying to AdGuard.
		q.Additionals = nil
		q.Answers = nil
		q.Authorities = nil
		packet, e := q.Pack()
		if e != nil {
			return nil
		}
		res, e := relay(packet, tcp, p)
		var reply dnsmessage.Message
		if e == nil && reply.Unpack(res) == nil && reply.Response && reply.ID == q.ID {
			for _, a := range reply.Answers {
				switch v := a.Body.(type) {
				case *dnsmessage.AResource:
					if denied(net.IP(v.A[:])) {
						blocked = 32
					}
				case *dnsmessage.AAAAResource:
					if denied(net.IP(v.AAAA[:])) {
						blocked = 32
					}
				case *dnsmessage.CNAMEResource:
					if v := verdict(strings.TrimSuffix(strings.ToLower(v.CNAME.String()), "."), p, *policy.Load(), time.Now().Unix()); v != 0 {
						blocked = v
					}
				}
			}
			if blocked == 0 {
				result = reply.RCode.String()
				if reply.RCode == 0 {
					result = "Resolved"
				}
				count(p.ID, 0)
				return res
			}
		}
	}
	q.Response = true
	q.RecursionAvailable = true
	q.AuthenticData = false
	q.Answers = nil
	q.Authorities = nil
	q.Additionals = nil
	q.RCode = dnsmessage.RCodeServerFailure
	if blocked != 0 {
		q.RCode = dnsmessage.RCodeNameError
	}
	count(p.ID, blocked)
	b, _ := q.Pack()
	return b
}
func recordAnswer(q dnsmessage.Message, p shield.Peer, addr string) []byte {
	ip := net.ParseIP(addr)
	if denied(ip) {
		return nil
	}
	ask := q.Questions[0]
	q.Response = true
	q.RecursionAvailable = true
	q.AuthenticData = false
	q.Additionals = nil
	q.Answers = nil
	q.Authorities = nil
	rr := dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: ask.Name, Type: ask.Type, Class: dnsmessage.ClassINET, TTL: 30}}
	if v := ip.To4(); v != nil && ask.Type == dnsmessage.TypeA {
		rr.Body = &dnsmessage.AResource{A: [4]byte(v)}
	} else if v == nil && ask.Type == dnsmessage.TypeAAAA {
		rr.Body = &dnsmessage.AAAAResource{AAAA: [16]byte(ip.To16())}
	}
	if rr.Body != nil {
		q.Answers = []dnsmessage.Resource{rr}
	}
	count(p.ID, 0)
	b, _ := q.Pack()
	return b
}
func denied(ip net.IP) bool {
	return !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.Equal(net.IPv4(168, 63, 129, 16))
}
func query(name string) []byte {
	m := dnsmessage.Message{Header: dnsmessage.Header{ID: 321, RecursionDesired: true}, Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName(name + "."), Class: dnsmessage.ClassINET, Type: dnsmessage.TypeA}}}
	b, _ := m.Pack()
	return b
}
func probe() bool {
	raw, e := relay(query("example.com"), false, shield.Peer{})
	var m dnsmessage.Message
	return e == nil && m.Unpack(raw) == nil && m.ID == 321 && m.RCode == 0 && len(m.Answers) > 0
}
func testBlocked() bool {
	var m dnsmessage.Message
	return m.Unpack(answer(query(canary), shield.Peer{}, false)) == nil && m.RCode == dnsmessage.RCodeNameError
}

var connections = make(chan struct{}, 128)

func serveDNS(address string) {
	listener, e := net.Listen("tcp", address)
	if e != nil {
		panic(e)
	}
	udp, e := net.ListenPacket("udp", address)
	if e != nil {
		panic(e)
	}
	go func() {
		for {
			c, e := listener.Accept()
			if e != nil {
				return
			}
			peer, ok := (*assigned.Load())[c.RemoteAddr().(*net.TCPAddr).IP.String()]
			if !ok {
				c.Close()
				continue
			}
			connections <- struct{}{}
			go func() {
				defer func() { c.Close(); <-connections }()
				_ = c.SetDeadline(time.Now().Add(12 * time.Second))
				raw, e := readTCP(c)
				if e == nil {
					if b := answer(raw, peer, true); b != nil {
						_ = writeTCP(c, b)
					}
				}
			}()
		}
	}()
	for {
		buf := make([]byte, 4096)
		n, a, e := udp.ReadFrom(buf)
		if e != nil {
			return
		}
		peer, ok := (*assigned.Load())[a.(*net.UDPAddr).IP.String()]
		if !ok {
			continue
		}
		connections <- struct{}{}
		go func() {
			defer func() { <-connections }()
			if b := answer(buf[:n], peer, false); b != nil {
				_, _ = udp.WriteTo(b, a)
			}
		}()
	}
}
