package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"lifeos/backend/internal/shield"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/websocket"
)

// Link carries only WireGuard datagrams to the fixed private gateway.
// TLS terminates at the existing edge proxy. Only token digests cross the
// volume boundary. The relay has neither VPN keys nor access to peer rules.
const ticketsPath = "/run/link/tickets.json"

type grants struct {
	At     int64
	Hashes map[string]bool
}

func publishTickets(allowed map[string]shield.Peer) {
	if os.Getenv("SHIELD_LINK") != "yes" {
		return
	}
	g := grants{time.Now().Unix(), map[string]bool{}}
	for _, p := range allowed {
		if len(p.LinkHash) == 64 {
			g.Hashes[p.LinkHash] = true
		}
	}
	raw, _ := json.Marshal(g)
	if atomic(ticketsPath, raw, 0644) != nil {
		log.Print("Could not refresh link grants")
	}
}

type links struct {
	sync.Mutex
	grants   grants
	sessions map[string]int
	dest     string
}

func (s *links) allowed(key string) bool {
	now := time.Now().Unix()
	return s.grants.At > now-20 && s.grants.At <= now+2 && s.grants.Hashes[key]
}
func (s *links) valid(key string) bool { s.Lock(); defer s.Unlock(); return s.allowed(key) }
func (s *links) refresh() {
	var next grants
	raw, e := os.ReadFile(ticketsPath)
	if e == nil && json.Unmarshal(raw, &next) == nil {
		s.Lock()
		s.grants = next
		s.Unlock()
	}
}
func (s *links) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(token) != 44 || r.Method != "GET" || r.URL.Path != "/api/shield/tunnel" || r.URL.RawQuery != "" {
		http.NotFound(w, r)
		return
	}
	h := sha256.Sum256([]byte(token))
	key := hex.EncodeToString(h[:])
	s.Lock()
	if !s.allowed(key) || s.sessions[key] >= 2 {
		s.Unlock()
		http.NotFound(w, r)
		return
	}
	s.sessions[key]++
	s.Unlock()
	defer func() {
		s.Lock()
		s.sessions[key]--
		if s.sessions[key] == 0 {
			delete(s.sessions, key)
		}
		s.Unlock()
	}()
	if r.Header.Get("Accept") == "application/octet-stream" {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", "attachment; filename=ShieldLink.exe")
		http.ServeFile(w, r, "/opt/ShieldLink.exe")
		return
	}
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || r.Header.Get("Sec-WebSocket-Version") != "13" {
		http.NotFound(w, r)
		return
	}
	srv := websocket.Server{Handler: func(ws *websocket.Conn) { s.bridge(ws, key) }}
	srv.ServeHTTP(w, r)
}
func (s *links) bridge(ws *websocket.Conn, key string) {
	c, err := net.DialTimeout("udp4", s.dest, 3*time.Second)
	if err != nil {
		return
	}
	defer c.Close()
	ws.MaxPayloadBytes = 2048
	done := make(chan struct{})
	defer close(done)
	go func() {
		tick := time.NewTicker(4 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				if !s.valid(key) {
					_ = ws.SetDeadline(time.Now())
					_ = c.Close()
					return
				}
			}
		}
	}()
	go func() {
		defer ws.SetReadDeadline(time.Now())
		var buf [2048]byte
		for {
			_ = c.SetReadDeadline(time.Now().Add(100 * time.Second))
			n, e := c.Read(buf[:])
			if e != nil {
				return
			}
			_ = ws.SetWriteDeadline(time.Now().Add(12 * time.Second))
			if websocket.Message.Send(ws, buf[:n]) != nil {
				return
			}
		}
	}()
	for {
		_ = ws.SetReadDeadline(time.Now().Add(90 * time.Second))
		var packet []byte
		if websocket.Message.Receive(ws, &packet) != nil || !wirePacket(packet) {
			return
		}
		if _, e := c.Write(packet); e != nil {
			return
		}
	}
}
func wirePacket(b []byte) bool {
	if len(b) < 32 || len(b) > 2048 || b[1] != 0 || b[2] != 0 || b[3] != 0 {
		return false
	}
	switch b[0] {
	case 1:
		return len(b) == 148
	case 2:
		return len(b) == 92
	case 3:
		return len(b) == 64
	case 4:
		return true
	}
	return false
}
func serveLinks() error {
	if os.Getuid() == 0 {
		return errors.New("run link as an unprivileged user")
	}
	s := &links{sessions: map[string]int{}, dest: "shield:51820"}
	s.refresh()
	go func() {
		for {
			time.Sleep(2 * time.Second)
			s.refresh()
		}
	}()
	srv := http.Server{Addr: ":8088", Handler: s, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 8192, ErrorLog: log.New(io.Discard, "", 0)}
	return srv.ListenAndServe()
}
