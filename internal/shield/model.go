package shield

import (
	"crypto/ecdh"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"time"
)

type Peer struct {
	LinkHash  string `json:",omitempty"`
	ID        string
	Key       string
	Slot      int
	Profile   string
	Modules   uint8
	Upstream  string
	WebOnly   bool
	MeshOnly  bool `json:",omitempty"`
	Services  uint8
	TorTCP    bool `json:",omitempty"`
	FamilyDNS bool `json:",omitempty"`
	Extra     uint8
	Rules     []Rule
}

func (p Peer) IP() string   { return fmt.Sprintf("10.73.0.%d", p.Slot) }
func (p Peer) IPv6() string { return fmt.Sprintf("fd73:4c69:6665::%x", p.Slot) }

type Rule struct {
	Domain  string
	Address string
	Allow   bool
	Until   int64
	Start   int64
}

var label = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func Domain(name string) bool {
	if len(name) > 253 || !strings.Contains(name, ".") {
		return false
	}
	if _, err := netip.ParseAddr(name); err == nil {
		return false
	}
	for _, part := range strings.Split(name, ".") {
		if !label.MatchString(part) {
			return false
		}
	}
	return true
}
func Public(key string) bool {
	raw, e := base64.StdEncoding.Strict().DecodeString(key)
	if e != nil || len(raw) != 32 || key != base64.StdEncoding.EncodeToString(raw) {
		return false
	}
	remote, e := ecdh.X25519().NewPublicKey(raw)
	if e != nil {
		return false
	}
	pair, _ := ecdh.X25519().NewPrivateKey(make([]byte, 32))
	_, e = pair.ECDH(remote)
	return e == nil
}

type Lookup struct {
	ID, Domain   string
	Trace, Scope string
}
type Observation struct {
	At             int64
	Domain, Result string
}
type Trace struct {
	Until  int64
	Events []Observation
}
type Decision struct {
	Trace      *Trace `json:",omitempty"`
	Blocked    bool
	Match      string
	Categories []string
	Sources    []string
}

// The source order is stable across database, gateway and client reports.
var Sources = [...]string{"light", "tif.medium", "pro.mini", "gambling"}

func (p Peer) Filters() uint8 { return p.baseFilters() | p.Extra }
func (p Peer) baseFilters() uint8 {
	switch p.Profile {
	case "Performance":
		return 2
	case "Family":
		return 11
	case "Maximum privacy":
		return 7
	case "Custom":
		return p.Modules & 15
	default:
		return 3
	}
}

type MeshRoute struct {
	From, To, Protocol string
	Port               int
	Expires            int64
}
type Config struct {
	Mesh     []MeshRoute `json:",omitempty"`
	Disabled uint8
	Peers    []Peer
	Gateway  string
	Stamp    time.Time
}
type Traffic struct {
	AppliedPolicy                                    string `json:",omitempty"`
	Hardened                                         bool
	Handshake, Sent, Received                        int64
	Queries, Blocked, Threats, Ads, Extended, Family int64
	DownRate, UpRate, Measured                       int64
}

func (p Peer) Revision(gateway string, disabled uint8) string {
	raw, _ := json.Marshal(struct {
		Gateway  string
		Disabled uint8
		Peer     Peer
	}{gateway, disabled, p})
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

type Source struct {
	Disabled               bool
	Name, Category         string
	Count, Failures, Hours int
	Checked, Changed, Next int64
	Hash, Error            string
}
type Report struct {
	TorListener                  bool
	Exit4, Exit6                 string
	Rules                        int
	Timestamp                    int64
	Gateway                      string
	Resolver, Filter, IPv4, IPv6 bool
	Latency                      int64
	Sources                      []Source
	History                      []string
	Traffic                      map[string]Traffic
}

func (r Report) Ready(now time.Time) bool {
	return Public(r.Gateway) && r.Timestamp > now.Unix()-35 && r.Timestamp <= now.Unix()+2
}
