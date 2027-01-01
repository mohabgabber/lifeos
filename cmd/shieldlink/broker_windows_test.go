package main

import (
	"context"
	"fmt"
	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
	"net"
	"os"
	"testing"
	"time"
)

func TestBrokerProfileBoundary(t *testing.T) {
	p := desktopProfile{Endpoint: "vpn.example.org:51820", Public: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", Linked: true, Exit: "192.0.2.17"}
	oldKey, oldEndpoint, oldExit := gatewayPublic, gatewayEndpoint, gatewayExit
	t.Cleanup(func() { gatewayPublic, gatewayEndpoint, gatewayExit = oldKey, oldEndpoint, oldExit })
	gatewayPublic, gatewayEndpoint, gatewayExit = "", "", ""
	if allowed(p) {
		t.Fatal("unconfigured gateway accepted")
	}
	gatewayPublic, gatewayEndpoint, gatewayExit = p.Public, p.Endpoint, p.Exit
	if !allowed(p) {
		t.Fatal("pinned gateway rejected")
	}
	q := p
	q.Exit = "192.168.0.1"
	if allowed(q) {
		t.Fatal("accepted exit")
	}
	q = p
	q.Public = "bad"
	if allowed(q) {
		t.Fatal("accepted key")
	}
	q = p
	q.Endpoint = "other.example:51820"
	if allowed(q) {
		t.Fatal("accepted endpoint")
	}
	q = p
	q.Token = "not for system"
	if allowed(q) {
		t.Fatal("accepted credentials")
	}
}
func TestRejectUntrustedPipe(t *testing.T) {
	path := fmt.Sprintf("%s-test-%d", pipePath, os.Getpid())
	l, e := winio.ListenPipe(path, &winio.PipeConfig{SecurityDescriptor: "D:P(A;;GA;;;SY)(A;;GA;;;OW)(A;;0x00100083;;;IU)"})
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	ready := make(chan net.Conn, 1)
	go func() { c, _ := l.Accept(); ready <- c }()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	c, e := winio.DialPipeAccess(ctx, path, windows.FILE_READ_DATA|windows.FILE_WRITE_DATA|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	select {
	case server := <-ready:
		if server == nil {
			t.Fatal("no pipe")
		}
		defer server.Close()
		if trustedPipe(c, true) || trustedPipe(server, false) {
			t.Error("accepted an untrusted process")
		}
	case <-ctx.Done():
		t.Fatal("pipe timeout")
	}
}
