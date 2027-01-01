// Disposable Android emulator peer. It has no forwarding path or external DNS.
package main

import (
	"bufio"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"golang.org/x/net/dns/dnsmessage"
	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun"
	"net"
	"os"
	"time"
)

type fixture struct {
	q      chan []byte
	events chan tun.Event
}

func (d *fixture) File() *os.File        { return nil }
func (d *fixture) Name() (string, error) { return "looptest", nil }
func (d *fixture) Read(b [][]byte, s []int, off int) (int, error) {
	pkt, ok := <-d.q
	if !ok {
		return 0, os.ErrClosed
	}
	s[0] = copy(b[0][off:], pkt)
	return 1, nil
}
func (d *fixture) MTU() (int, error)        { return 1380, nil }
func (d *fixture) BatchSize() int           { return 1 }
func (d *fixture) Events() <-chan tun.Event { return d.events }
func (d *fixture) Close() error             { close(d.q); close(d.events); return nil }
func (d *fixture) Write(bufs [][]byte, off int) (int, error) {
	for _, b := range bufs {
		b = b[off:]
		if len(b) < 40 || b[0] != 0x45 || b[9] != 17 || binary.BigEndian.Uint16(b[22:]) != 53 || !net.IP(b[16:20]).Equal(net.IPv4(10, 73, 0, 1)) {
			continue
		}
		var msg dnsmessage.Message
		if msg.Unpack(b[28:]) != nil || msg.Response || len(msg.Questions) != 1 {
			continue
		}
		q := msg.Questions[0]
		msg.Additionals = nil
		msg.Response = true
		msg.RecursionAvailable = true
		switch q.Name.String() {
		case "example.com.":
			msg.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 5}, Body: &dnsmessage.AResource{A: [4]byte{203, 0, 113, 7}}}}
		case "blocked.lifeos.invalid.":
			msg.RCode = dnsmessage.RCodeNameError
		default:
			continue
		}
		data, e := msg.Pack()
		if e != nil {
			continue
		}
		pkt := make([]byte, 28+len(data))
		pkt[0] = 0x45
		pkt[8] = 64
		pkt[9] = 17
		copy(pkt[12:16], b[16:20])
		copy(pkt[16:20], b[12:16])
		binary.BigEndian.PutUint16(pkt[2:], uint16(len(pkt)))
		sum := uint32(0)
		for i := 0; i < 20; i += 2 {
			sum += uint32(binary.BigEndian.Uint16(pkt[i:]))
		}
		for sum > 65535 {
			sum = sum&65535 + sum>>16
		}
		binary.BigEndian.PutUint16(pkt[10:], ^uint16(sum))
		copy(pkt[20:22], b[22:24])
		copy(pkt[22:24], b[20:22])
		binary.BigEndian.PutUint16(pkt[24:], uint16(len(data)+8))
		copy(pkt[28:], data)
		d.q <- pkt
		fmt.Println("Encrypted DNS fixture answered")
	}
	return len(bufs), nil
}
func must(e error) {
	if e != nil {
		panic(e)
	}
}
func main() {
	time.AfterFunc(4*time.Minute, func() { os.Exit(0) })
	l, e := net.Listen("tcp", "127.0.0.1:38931")
	must(e)
	fmt.Println("Ready")
	c, e := l.Accept()
	must(e)
	l.Close()
	k, e := bufio.NewReader(c).ReadString('\n')
	must(e)
	remote, e := base64.StdEncoding.DecodeString(k)
	must(e)
	pair, e := ecdh.X25519().GenerateKey(rand.Reader)
	must(e)
	wg := device.NewDevice(&fixture{make(chan []byte, 8), make(chan tun.Event)}, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	must(wg.IpcSet(fmt.Sprintf("private_key=%x\nlisten_port=59763\npublic_key=%x\nallowed_ip=10.73.0.2/32\nallowed_ip=fd73:4c69:6665::2/128\n", pair.Bytes(), remote)))
	must(wg.Up())
	fmt.Fprintln(c, base64.StdEncoding.EncodeToString(pair.PublicKey().Bytes()))
	c.Close()
	<-wg.Wait()
}
