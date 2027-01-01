package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"golang.org/x/net/websocket"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestShieldRelay(t *testing.T) {
	listener, e := net.ListenPacket("udp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer listener.Close()
	token := strings.Repeat("A", 43) + "="
	h := sha256.Sum256([]byte(token))
	key := hex.EncodeToString(h[:])
	s := &links{grants: grants{time.Now().Unix(), map[string]bool{key: true}}, sessions: map[string]int{}, dest: listener.LocalAddr().String()}
	host := httptest.NewServer(s)
	defer host.Close()
	cfg, e := websocket.NewConfig("ws"+strings.TrimPrefix(host.URL, "http")+"/api/shield/tunnel", host.URL)
	if e != nil {
		t.Fatal(e)
	}
	if w, e := websocket.DialConfig(cfg); e == nil {
		w.Close()
		t.Fatal("accepted without credential")
	}
	cfg.Header.Set("Authorization", "Bearer "+token)
	w, e := websocket.DialConfig(cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer w.Close()
	w.SetDeadline(time.Now().Add(3 * time.Second))
	listener.SetDeadline(time.Now().Add(3 * time.Second))
	data := make([]byte, 148)
	data[0] = 1
	if e = websocket.Message.Send(w, data); e != nil {
		t.Fatal(e)
	}
	var b [256]byte
	n, addr, e := listener.ReadFrom(b[:])
	if e != nil || !bytes.Equal(b[:n], data) {
		t.Fatal("outbound frame", e)
	}
	if _, e = listener.WriteTo(data, addr); e != nil {
		t.Fatal(e)
	}
	var received []byte
	if e = websocket.Message.Receive(w, &received); e != nil || !bytes.Equal(data, received) {
		t.Fatal("inbound frame", e)
	}
	if wirePacket(data[:128]) || wirePacket(nil) {
		t.Fatal("malformed packet")
	}
	s.Lock()
	s.grants.At -= 30
	s.Unlock()
	if s.valid(key) {
		t.Fatal("stale file accepted")
	}
	if w, e := websocket.DialConfig(cfg); e == nil {
		w.Close()
		t.Fatal("stale credential")
	}
}
