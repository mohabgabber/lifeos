package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const brokerName = "LifeOSNetwork"
const pipePath = "\\\\.\\pipe\\LifeOSNetwork-v1"

// These are public deployment coordinates. Never accept arbitrary routes,
// filenames, endpoints or program arguments across the privilege boundary.
var gatewayPublic, gatewayEndpoint, gatewayExit string

func allowed(p desktopProfile) bool {
	return gatewayPublic != "" && gatewayEndpoint != "" && p.Public == gatewayPublic && p.Endpoint == gatewayEndpoint && (!p.Linked || (gatewayExit != "" && p.Exit == gatewayExit)) && p.Token == ""
}

func brokerPath() string {
	root, e := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if e != nil {
		return ""
	}
	return filepath.Join(root, "LifeOS Network", "ShieldVPN.exe")
}
func install(remove bool) error {
	exe, e := os.Executable()
	if e != nil || !strings.EqualFold(exe, brokerPath()) || !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("setup required")
	}
	m, e := mgr.Connect()
	if e != nil {
		return e
	}
	defer m.Disconnect()
	s, e := m.OpenService(brokerName)
	if e == nil {
		defer s.Close()
		if remove {
			_, _ = s.Control(svc.Stop)
			for i := 0; i < 120; i++ {
				st, err := s.Query()
				if err != nil {
					return err
				}
				if st.State == svc.Stopped {
					return s.Delete()
				}
				time.Sleep(100 * time.Millisecond)
			}
			return errors.New("service busy")
		}
		cfg, err := s.Config()
		if err != nil {
			return err
		}
		if cfg.BinaryPathName != "\""+exe+"\" --service" {
			return errors.New("unexpected service path")
		}
		st, err := s.Query()
		if err != nil {
			return err
		}
		if st.State == svc.Running {
			return nil
		}
	} else if !errors.Is(e, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return e
	} else {
		if remove {
			return nil
		}
		s, e = m.CreateService(brokerName, exe, mgr.Config{DisplayName: "LifeOS Network", Description: "Connects Shield and Mesh on request from the LifeOS desktop app.", StartType: mgr.StartAutomatic, ErrorControl: mgr.ErrorNormal, ServiceType: windows.SERVICE_WIN32_OWN_PROCESS, Dependencies: []string{"Nsi", "TcpIp"}}, "--service")
		if e != nil {
			return e
		}
		defer s.Close()
	}
	if err := s.Start(); err != nil {
		return err
	}
	for i := 0; i < 80; i++ {
		st, err := s.Query()
		if err != nil {
			return err
		}
		if st.State == svc.Running {
			return nil
		}
		if st.State == svc.Stopped {
			break
		}
		time.Sleep(time.Millisecond * 100)
	}
	return errors.New("service unavailable")
}

// Confirm the identity of the service with SCM before sending credentials.
// A different local process must not be able to impersonate this pipe.
func trustedPipe(c net.Conn, server bool) bool {
	f, ok := c.(interface{ Fd() uintptr })
	if !ok {
		return false
	}
	h := windows.Handle(f.Fd())
	var pid uint32
	if server {
		if windows.GetNamedPipeServerProcessId(h, &pid) != nil || pid == 0 {
			return false
		}
		m, e := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
		if e != nil {
			return false
		}
		defer windows.CloseServiceHandle(m)
		s, e := windows.OpenService(m, wide(brokerName), windows.SERVICE_QUERY_STATUS)
		if e != nil {
			return false
		}
		defer windows.CloseServiceHandle(s)
		st, e := (&mgr.Service{Handle: s}).Query()
		return e == nil && st.State == svc.Running && st.ProcessId == pid
	}
	if windows.GetNamedPipeClientProcessId(h, &pid) != nil || pid == 0 {
		return false
	}
	proc, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if e != nil {
		return false
	}
	defer windows.CloseHandle(proc)
	var name [32768]uint16
	n := uint32(len(name))
	return windows.QueryFullProcessImageName(proc, 0, &name[0], &n) == nil && strings.EqualFold(windows.UTF16ToString(name[:n]), brokerPath())
}

func requestTunnel(p desktopProfile, r *bufio.Reader) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	c, e := winio.DialPipeAccess(ctx, pipePath, windows.FILE_READ_DATA|windows.FILE_WRITE_DATA|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE)
	if e != nil {
		fmt.Println("service")
		return
	}
	defer c.Close()
	if !trustedPipe(c, true) {
		fmt.Println("service")
		return
	}
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	if json.NewEncoder(c).Encode(p) != nil {
		return
	}
	go func() { _, _ = r.ReadByte(); _ = c.Close() }()
	result := bufio.NewReaderSize(c, 256)
	msg, e := result.ReadSlice('\n')
	if e != nil {
		fmt.Println("failed")
		return
	}
	fmt.Print(string(msg))
	if string(msg) == "connected\n" {
		_ = c.SetDeadline(time.Time{})
		_, _ = result.ReadByte()
	}
}

type broker struct{ tunnel sync.Mutex }

func (b *broker) Execute(_ []string, requests <-chan svc.ChangeRequest, updates chan<- svc.Status) (bool, uint32) {
	updates <- svc.Status{State: svc.StartPending}
	// Interactive logons have read/write data, never create-instance. go-winio
	// rejects remote clients. Handles are checked against the installed helper.
	l, e := winio.ListenPipe(pipePath, &winio.PipeConfig{SecurityDescriptor: "D:P(A;;GA;;;SY)(A;;0x00100083;;;IU)", InputBufferSize: 8192, OutputBufferSize: 512})
	if e != nil {
		return false, 1
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		var wg sync.WaitGroup
		defer wg.Wait()
		pool := make(chan struct{}, 4)
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			select {
			case pool <- struct{}{}:
				wg.Add(1)
				go func() { defer wg.Done(); defer func() { <-pool }(); defer c.Close(); b.handle(c, stop) }()
			default:
				_ = c.Close()
			}
		}
	}()
	status := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	updates <- status
	for req := range requests {
		if req.Cmd == svc.Interrogate {
			updates <- status
		}
		if req.Cmd == svc.Stop || req.Cmd == svc.Shutdown {
			break
		}
	}
	updates <- svc.Status{State: svc.StopPending}
	close(stop)
	_ = l.Close()
	<-done
	return false, 0
}
func (b *broker) handle(c net.Conn, stop <-chan struct{}) {
	if !trustedPipe(c, false) {
		return
	}
	_ = c.SetDeadline(time.Now().Add(4 * time.Second))
	r := bufio.NewReaderSize(c, 8192)
	raw, e := r.ReadSlice('\n')
	var p desktopProfile
	if e != nil || json.Unmarshal(raw, &p) != nil || !allowed(p) {
		fmt.Fprintln(c, "profile")
		return
	}
	config, e := p.config()
	if e != nil {
		fmt.Fprintln(c, "profile")
		return
	}
	if !b.tunnel.TryLock() {
		fmt.Fprintln(c, "conflict")
		return
	}
	defer b.tunnel.Unlock()
	_ = c.SetDeadline(time.Time{})
	end := make(chan struct{})
	go func() { _, _ = r.ReadByte(); close(end) }()
	if reason := serveTunnel(c, p.IP, config, stop, end); reason != "" {
		fmt.Fprintln(c, reason)
	}
}
