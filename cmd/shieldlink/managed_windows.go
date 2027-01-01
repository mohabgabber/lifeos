package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"

	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

func init()                 { managed = manage }
func wide(x string) *uint16 { return windows.StringToUTF16Ptr(x) }

// Only LocalSystem writes the short-lived encrypted configuration.
func protect(raw []byte, name string) ([]byte, error) {
	if len(raw) == 0 || len(raw) > 16384 {
		return nil, errors.New("invalid data")
	}
	in := windows.DataBlob{Size: uint32(len(raw)), Data: &raw[0]}
	var out windows.DataBlob
	e := windows.CryptProtectData(&in, wide(name), nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	if e != nil {
		return nil, e
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, int(out.Size))...), nil
}
func manage() {
	switch os.Args[1] {
	case "--service":
		if svc.Run(brokerName, &broker{}) != nil {
			os.Exit(1)
		}
		return
	case "--install", "--remove":
		if install(os.Args[1] == "--remove") != nil {
			os.Exit(1)
		}
		return
	}
	r := bufio.NewReaderSize(os.Stdin, 8192)
	input, e := r.ReadSlice('\n')
	var p desktopProfile
	if e != nil || json.Unmarshal(input, &p) != nil {
		return
	}
	if _, e = p.config(); e != nil {
		fmt.Println("profile")
		return
	}
	program, e := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if e != nil {
		return
	}
	if _, e = os.Stat(filepath.Join(program, "WireGuard", "wireguard.exe")); e != nil {
		fmt.Println("missing")
		return
	}
	if hasAddress(p.IP) {
		fmt.Println("conflict")
		return
	}
	if p.Linked {
		link := profile{Address: p.Exit, Token: p.Token}
		go func() {
			if relay(link) != nil {
				os.Exit(1)
			}
		}()
	}
	p.Token = ""
	requestTunnel(p, r)
}
func hasAddress(ip string) bool {
	addrs, _ := net.InterfaceAddrs()
	for _, addr := range addrs {
		if n, ok := addr.(*net.IPNet); ok && n.IP.String() == ip {
			return true
		}
	}
	return false
}
func serveTunnel(c net.Conn, ip, config string, stop, end <-chan struct{}) string {
	program, e := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if e != nil {
		return "setup"
	}
	binary := filepath.Join(program, "WireGuard", "wireguard.exe")
	if _, e = os.Stat(binary); e != nil {
		return "setup"
	}
	nonce := make([]byte, 8)
	if _, err := rand.Read(nonce); err != nil {
		return "failed"
	}
	name := "LifeOSNet" + hex.EncodeToString(nonce)
	payload, e := protect([]byte(config), name)
	if e != nil {
		return "setup"
	}
	acl, e := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if e != nil {
		return "setup"
	}
	dir := filepath.Join(program, name)
	attr := windows.SecurityAttributes{SecurityDescriptor: acl}
	attr.Length = uint32(unsafe.Sizeof(attr))
	if windows.CreateDirectory(wide(dir), &attr) != nil {
		return "setup"
	}
	defer os.Remove(dir)
	path := filepath.Join(dir, name+".conf.dpapi")
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return "setup"
	}
	defer os.Remove(path)
	n, e := f.Write(payload)
	if f.Close() != nil || e != nil || n != len(payload) {
		return "setup"
	}
	m, e := mgr.Connect()
	if e != nil {
		return "setup"
	}
	defer m.Disconnect()
	service, e := m.CreateService("WireGuardTunnel$"+name, binary, mgr.Config{
		DisplayName: "LifeOS private network " + name, StartType: mgr.StartManual, ErrorControl: mgr.ErrorNormal,
		ServiceType: windows.SERVICE_WIN32_OWN_PROCESS, Dependencies: []string{"Nsi", "TcpIp"}, SidType: windows.SERVICE_SID_TYPE_UNRESTRICTED,
	}, "/tunnelservice", path)
	if e != nil {
		return "setup"
	}
	defer service.Close()
	defer service.Delete()
	if service.Start() != nil {
		return "driver"
	}
	defer func() {
		_, _ = service.Control(svc.Stop)
		for i := 0; i < 50; i++ {
			st, err := service.Query()
			if err != nil || st.State == svc.Stopped {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}()
	connected := false
	deadline := time.Now().Add(22 * time.Second)
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return ""
		case <-end:
			return ""
		case <-ticker.C:
			st, err := service.Query()
			if err != nil || st.State == svc.Stopped {
				return "driver"
			}
			if !connected {
				if time.Now().After(deadline) {
					return "adapter"
				}
				if st.State == svc.Running && hasAddress(ip) {
					if _, e = fmt.Fprintln(c, "connected"); e != nil {
						return ""
					}
					connected = true
					ticker.Reset(time.Second * 2)
				}
			}
		}
	}
}
