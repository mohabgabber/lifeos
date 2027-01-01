// Command shieldlink provides the loopback transport for desktop WireGuard.
// On Windows, the installer also uses it as the restricted LifeOS network service.
package main

import (
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/net/websocket"
)

type profile struct{ Address, Token string }

// Configured only by a trusted distributor using -ldflags -X.
// Never use a server name from an untrusted profile as the TLS identity.
var host string

var managed func()

func main() {
	if managed != nil && len(os.Args) > 1 && (os.Args[1] == "--connect" || os.Args[1] == "--install" || os.Args[1] == "--remove" || os.Args[1] == "--service") {
		managed()
		return
	}
	exe, e := os.Executable()
	if e != nil {
		return
	}
	file := filepath.Join(filepath.Dir(exe), "LifeOS.link")
	if len(os.Args) > 1 {
		file = os.Args[1]
	}
	if err := run(file); err != nil {
		fmt.Println(err)
		fmt.Println("Press Enter to exit.")
		_, _ = fmt.Scanln()
	}
}

func run(path string) error {
	var p profile
	raw, e := os.ReadFile(path)
	if e != nil || len(raw) > 2048 || json.Unmarshal(raw, &p) != nil {
		return errors.New("Place LifeOS.link beside this program or drop it onto the program.")
	}
	return relay(p)
}
func relay(p profile) error {
	if host == "" {
		return errors.New("Shield Link requires an operator-configured gateway.")
	}
	addr, e := netip.ParseAddr(p.Address)
	token, err := base64.StdEncoding.Strict().DecodeString(p.Token)
	if e != nil || !addr.Is4() || !addr.IsGlobalUnicast() || addr.IsPrivate() || err != nil || len(token) != 32 || len(p.Token) != 44 {
		return errors.New("Invalid link. Create a new profile in Shield.")
	}
	local, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 52821})
	if e != nil {
		return errors.New("Port 52821 is in use. Close other copies of Shield Link first.")
	}
	defer local.Close()
	fmt.Fprintln(os.Stderr, "Shield Link · Keep this window open. Disconnect WireGuard before closing.")
	delay := time.Second
	for {
		started := time.Now()
		if connect(local, p) == nil {
			return nil
		}
		if time.Since(started) > 30*time.Second {
			delay = time.Second
		}
		fmt.Fprintln(os.Stderr, "HTTPS unavailable. Retrying. If this continues, check the network and enrollment.")
		time.Sleep(delay)
		delay = min(delay*2, 30*time.Second)
	}
}
func connect(local *net.UDPConn, p profile) error {
	cfg, e := websocket.NewConfig("wss://"+host+"/api/shield/tunnel", "https://"+host)
	if e != nil {
		return e
	}
	cfg.Header.Set("Authorization", "Bearer "+p.Token)
	c, e := tls.DialWithDialer(&net.Dialer{Timeout: 8 * time.Second}, "tcp4", net.JoinHostPort(p.Address, "443"), &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	if e != nil {
		return e
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	ws, e := websocket.NewClient(cfg, c)
	if e != nil {
		return e
	}
	defer ws.Close()
	_ = c.SetDeadline(time.Time{})
	ws.MaxPayloadBytes = 2048
	fmt.Fprintln(os.Stderr, "HTTPS connected. Activate the Shield profile in WireGuard.")
	var mu sync.Mutex
	var sender *net.UDPAddr
	done := make(chan struct{})
	_ = local.SetReadDeadline(time.Time{})
	go func() {
		defer close(done)
		defer local.SetReadDeadline(time.Now())
		for {
			var b []byte
			_ = ws.SetReadDeadline(time.Now().Add(110 * time.Second))
			if websocket.Message.Receive(ws, &b) != nil {
				return
			}
			mu.Lock()
			dst := sender
			mu.Unlock()
			if dst != nil {
				_, _ = local.WriteToUDP(b, dst)
			}
		}
	}()
	defer func() { _ = c.Close(); <-done }()
	b := make([]byte, 2048)
	for {
		n, src, err := local.ReadFromUDP(b)
		if err != nil {
			return err
		}
		if n < 32 || b[0] < 1 || b[0] > 4 || b[1]|b[2]|b[3] != 0 {
			continue
		}
		mu.Lock()
		if n == 148 && b[0] == 1 {
			sender = src
		}
		ok := sender != nil && sender.Port == src.Port
		mu.Unlock()
		if !ok {
			continue
		}
		_ = ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if e = websocket.Message.Send(ws, b[:n]); e != nil {
			return e
		}
	}
}
