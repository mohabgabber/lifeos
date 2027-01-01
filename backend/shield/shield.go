package shield

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"lifeos/backend/internal/platform"
	"lifeos/backend/internal/shield"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

type shieldInput struct {
	Services                                     *int
	Trace                                        string
	ID, Name, Key, Profile, Token, Domain        string
	Hours, Delay, Days                           int
	Modules                                      *int
	WebOnly, Managed, Enabled, FamilyDNS, TorTCP *bool
	Upstream, Address                            string
	Allow, Remove                                bool
}

func shieldHost() string {
	raw := os.Getenv("LIFEOS_SHIELD_ENDPOINT")
	h, p, e := net.SplitHostPort(raw)
	if e != nil || p != "51820" || (!shield.Domain(h) && net.ParseIP(h) == nil) {
		return ""
	}
	return raw
}

var ShieldControl = "/run/shield/control/peers.json"

var ShieldChanged = make(chan struct{}, 1)

var ShieldStatus = "/run/shield/report/status.json"

func ShieldReport() shield.Report {
	var report shield.Report
	if shieldHost() == "" {
		return report
	}
	raw, e := os.ReadFile(ShieldStatus)
	if e != nil || json.Unmarshal(raw, &report) != nil || report.Gateway != os.Getenv("LIFEOS_SHIELD_PUBLIC_KEY") {
		return shield.Report{}
	}
	return report
}

func shieldName(a platform.AppRequest, id, name string) ([]byte, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 || strings.ContainsAny(name, "\n\r\x00") {
		return nil, platform.Bad("Choose a short device name")
	}
	return platform.AppSeal("shield", a.ID, "name/"+id, []byte(name), true)
}

func ShieldAPI(a platform.AppRequest, op string, r *http.Request) (any, error) {
	var in shieldInput
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	if a.Restricted {
		return nil, platform.Forbidden
	}
	now := time.Now()
	report := ShieldReport()
	online := report.Ready(now)
	if op == "status" {
		// Compare against the atomically published policy, not just the desired DB state.
		var cfg shield.Config
		published := map[string]shield.Peer{}
		if raw, er := os.ReadFile(ShieldControl); er == nil && json.Unmarshal(raw, &cfg) == nil && cfg.Gateway == report.Gateway && now.Sub(cfg.Stamp) < 60*time.Second && !cfg.Stamp.After(now) {
			for _, p := range cfg.Peers {
				if !p.MeshOnly {
					published[p.ID] = p
				}
			}
		}
		rows, e := a.Tx.QueryContext(a.Ctx, "SELECT id,owner,slot,name,pub,profile,modules,upstream,web_only,managed,services,family_dns,tor_tcp FROM shield_peer WHERE NOT mesh_only AND (owner=$1 OR $2) ORDER BY created", a.ID, a.Role == "owner")
		if e != nil {
			return nil, e
		}
		devices := []platform.Fields{}
		for rows.Next() {
			var id, owner, pub, profile string
			var slot, modules, services int
			var upstream string
			var webOnly, managed, familyDNS, torTCP bool
			var sealed []byte
			if e = rows.Scan(&id, &owner, &slot, &sealed, &pub, &profile, &modules, &upstream, &webOnly, &managed, &services, &familyDNS, &torTCP); e != nil {
				rows.Close()
				return nil, e
			}
			name, e := platform.AppSeal("shield", owner, "name/"+id, sealed, false)
			if e != nil {
				rows.Close()
				return nil, e
			}
			p := shield.Peer{Slot: slot, Modules: uint8(modules), Profile: profile}
			var active uint8
			for i, s := range report.Sources {
				if !s.Disabled && s.Count > 0 {
					active |= 1 << i
				}
			}
			item := platform.Fields{"id": id, "mine": owner == a.ID, "name": string(name), "profile": profile, "modules": modules, "services": services, "familyDNS": familyDNS, "torTCP": torTCP, "torListener": online && report.TorListener, "selectedFilters": p.Filters(), "filters": p.Filters() & active, "upstream": upstream, "webOnly": webOnly, "managed": managed, "ip": p.IP(), "ipv6": p.IPv6()}
			if owner == a.ID {
				item["key"] = pub
				p, ok := published[id]
				item["routePublished"] = ok && p.Key == pub && p.TorTCP == torTCP
			}
			if online {
				if session, ok := report.Traffic[id]; ok {
					if desired, exists := published[id]; owner == a.ID && exists && session.AppliedPolicy != "" {
						item["routeApplied"] = online && desired.Key == pub && desired.TorTCP == torTCP && session.AppliedPolicy == desired.Revision(cfg.Gateway, cfg.Disabled)
					}
					session.AppliedPolicy = ""
					item["traffic"] = session
					if session.Hardened {
						item["filters"] = (p.Filters() | 7) & active
					}
				}
			}
			devices = append(devices, item)
		}
		rows.Close()
		if rows.Err() != nil {
			return nil, rows.Err()
		}
		rules := []platform.AppItem{}
		cursor := ""
		for {
			page, next, err := a.Items([]string{"rule"}, cursor)
			if err != nil {
				return nil, err
			}
			rules = append(rules, page...)
			if next == "" {
				break
			}
			cursor = next
		}
		var days, summary int
		if err := a.Tx.QueryRowContext(a.Ctx, "SELECT coalesce(max(days),31),coalesce(max(summary_days),0) FROM shield_retention WHERE member=$1", a.ID).Scan(&days, &summary); err != nil {
			return nil, err
		}
		stats, err := a.Tx.QueryContext(a.Ctx, `SELECT bucket,sum(rx),sum(tx),sum(queries),sum(blocked),sum(threats),sum(advertising),sum(extended),sum(family),sum(active_seconds),max(peak_rate)
    FROM shield_usage u JOIN shield_peer p ON p.id=u.peer
    WHERE NOT p.mesh_only AND p.owner=$1 AND ($2='' OR p.id=$2) AND bucket>=now()-$3::int*interval '1 day' GROUP BY bucket ORDER BY bucket`, a.ID, in.ID, days)
		if err != nil {
			return nil, err
		}
		series := [][11]int64{}
		for stats.Next() {
			var stamp time.Time
			var v [11]int64
			if err = stats.Scan(&stamp, &v[1], &v[2], &v[3], &v[4], &v[5], &v[6], &v[7], &v[8], &v[9], &v[10]); err != nil {
				stats.Close()
				return nil, err
			}
			v[0] = stamp.Unix()
			series = append(series, v)
		}
		stats.Close()
		report.Traffic = nil
		if err = stats.Err(); err != nil {
			return nil, err
		}
		recent, e := a.Tx.QueryContext(a.Ctx, `SELECT e.peer,e.event,e.stamp FROM shield_event e JOIN shield_peer d ON d.id=e.peer
    WHERE d.owner=$1 AND ($2='' OR d.id=$2) AND e.stamp>now()-$3::int*interval '1 day' ORDER BY e.stamp DESC LIMIT 64`, a.ID, in.ID, days)
		if e != nil {
			return nil, e
		}
		defer recent.Close()
		events := []platform.Fields{}
		for recent.Next() {
			var peer, event string
			var at time.Time
			if e = recent.Scan(&peer, &event, &at); e != nil {
				return nil, e
			}
			events = append(events, platform.Fields{"name": event, "peer": peer, "at": at.Unix()})
		}
		return platform.Fields{"summary": summary, "events": events, "online": online, "configured": shieldHost() != "", "endpoint": shieldHost(), "report": report, "devices": devices, "rules": rules, "series": series, "days": days, "owner": a.Role == "owner"}, recent.Err()
	}
	if _, e := a.Tx.ExecContext(a.Ctx, "SELECT pg_advisory_xact_lock(430961)"); e != nil {
		return nil, e
	}
	var attempts int
	if e := a.Tx.QueryRowContext(a.Ctx, "SELECT count(*) FROM shield_audit WHERE actor=$1 AND stamp>now()-interval '1 minute'", a.ID).Scan(&attempts); e != nil {
		return nil, e
	}
	if attempts >= 20 {
		return nil, platform.Problem{Code: 429, Text: "Wait a minute before making more changes"}
	}
	out := platform.Fields{"ok": true}
	owner := a.ID
	var err error
	switch op {
	case "source":
		if a.Role != "owner" {
			return nil, platform.Forbidden
		}
		index := slices.Index(shield.Sources[:], in.ID)
		if index < 0 || in.Enabled == nil {
			return nil, platform.Bad("Select a protection source")
		}
		var mask int
		if err = a.Tx.QueryRowContext(a.Ctx, "SELECT disabled FROM shield_sources WHERE singleton FOR UPDATE").Scan(&mask); err != nil {
			return nil, err
		}
		if *in.Enabled {
			mask &^= 1 << index
		} else {
			mask |= 1 << index
		}
		if mask == 15 {
			return nil, platform.Bad("Keep at least one verified source enabled")
		}
		_, err = a.Tx.ExecContext(a.Ctx, "UPDATE shield_sources SET disabled=$1 WHERE singleton", mask)
		out["disabled"] = mask
	case "summary":
		if in.Days != 0 && in.Days != 1 && in.Days != 7 {
			return nil, platform.Bad("Choose daily, weekly or off")
		}
		_, err = a.Tx.ExecContext(a.Ctx, `INSERT INTO shield_retention(member,days,summary_days,next_summary) VALUES($1,31,$2::smallint,now()+$2::smallint*interval '1 day')
 ON CONFLICT(member) DO UPDATE SET summary_days=excluded.summary_days,next_summary=excluded.next_summary`, a.ID, in.Days)
		in.ID = ""
	case "retention":
		if in.Days < 0 || in.Days > 31 {
			return nil, platform.Bad("Choose up to 31 days")
		}
		_, err = a.Tx.ExecContext(a.Ctx, "INSERT INTO shield_retention(member,days) VALUES($1,$2) ON CONFLICT(member) DO UPDATE SET days=excluded.days", a.ID, in.Days)
		if err == nil {
			_, err = a.Tx.ExecContext(a.Ctx, `DELETE FROM shield_usage u USING shield_peer p WHERE u.peer=p.id AND p.owner=$1 AND bucket<now()-$2::int*interval '1 day'`, a.ID, in.Days)
		}
		if err == nil {
			_, err = a.Tx.ExecContext(a.Ctx, `DELETE FROM shield_event e USING shield_peer p WHERE e.peer=p.id AND p.owner=$1 AND stamp<now()-$2::int*interval '1 day'`, a.ID, in.Days)
		}
		in.ID = ""
	case "invite":
		in.ID = ""
		if !online {
			return nil, platform.Bad("The VPN gateway is not available")
		}
		token := platform.RandomID()
		_, err = a.Tx.ExecContext(a.Ctx, "INSERT INTO shield_invite VALUES($1,$2,now()+interval '10 minutes')", platform.Digest(token), a.ID)
		out["token"] = token
	case "enroll":
		if !online || !report.Resolver || !report.Filter {
			return nil, platform.Bad("Wait for a healthy gateway and DNS filters before enrolling")
		}
		if !shield.Public(in.Key) || in.Key == report.Gateway {
			return nil, platform.Bad("Invalid device public key")
		}
		if in.Token != "" {
			var used string
			if e := a.Tx.QueryRowContext(a.Ctx, "DELETE FROM shield_invite WHERE proof=$1 AND owner=$2 AND expires>now() RETURNING owner", platform.Digest(in.Token), a.ID).Scan(&used); e != nil {
				return nil, platform.Forbidden
			}
		}
		if in.TorTCP != nil && *in.TorTCP && !report.TorListener {
			return nil, platform.Bad("Tor is unavailable on the gateway")
		}
		in.ID = platform.RandomID()
		name, e := shieldName(a, in.ID, in.Name)
		if e != nil {
			return nil, e
		}
		var slot int
		e = a.Tx.QueryRowContext(a.Ctx, "SELECT s FROM generate_series(2,254) s WHERE NOT EXISTS(SELECT FROM shield_peer WHERE slot=s) ORDER BY s LIMIT 1").Scan(&slot)
		if errors.Is(e, sql.ErrNoRows) {
			return nil, platform.Bad("No free device addresses")
		}
		if e != nil {
			return nil, e
		}
		_, err = a.Tx.ExecContext(a.Ctx, "INSERT INTO shield_peer(id,owner,slot,pub,name,tor_tcp) VALUES($1,$2,$3,$4,$5,$6)", in.ID, a.ID, slot, in.Key, name, in.TorTCP != nil && *in.TorTCP)
		p := shield.Peer{Slot: slot}
		out = platform.Fields{"id": in.ID, "ip": p.IP(), "ipv6": p.IPv6(), "gateway": report.Gateway, "endpoint": shieldHost()}
	case "revoke", "rename", "profile", "rotate":
		var managed bool
		if err = a.Tx.QueryRowContext(a.Ctx, "SELECT owner,managed FROM shield_peer WHERE id=$1 AND NOT mesh_only AND (owner=$2 OR $3) FOR UPDATE", in.ID, a.ID, a.Role == "owner").Scan(&owner, &managed); err != nil {
			return nil, err
		}
		if op == "rotate" {
			if owner != a.ID {
				return nil, platform.Forbidden
			}
			if !online || !shield.Public(in.Key) || in.Key == report.Gateway {
				return nil, platform.Bad("Check gateway and public key")
			}
			var slot int
			if _, err = a.Tx.ExecContext(a.Ctx, "DELETE FROM mesh_device WHERE peer=$1", in.ID); err != nil {
				return nil, err
			}
			err = a.Tx.QueryRowContext(a.Ctx, "UPDATE shield_peer SET pub=$1 WHERE id=$2 RETURNING slot", in.Key, in.ID).Scan(&slot)
			p := shield.Peer{Slot: slot}
			out = platform.Fields{"id": in.ID, "ip": p.IP(), "ipv6": p.IPv6(), "gateway": report.Gateway, "endpoint": shieldHost()}
		} else if op == "revoke" {
			_, err = a.Tx.ExecContext(a.Ctx, "DELETE FROM shield_peer WHERE id=$1", in.ID)
		} else if op == "profile" {
			if !slices.Contains([]string{"Balanced", "Family", "Performance", "Maximum privacy", "Custom"}, in.Profile) {
				return nil, platform.Bad("Choose a profile")
			}
			if (managed || in.Managed != nil) && a.Role != "owner" {
				return nil, platform.Forbidden
			}
			if !slices.Contains([]string{"", "Automatic", "AdGuard", "Cloudflare"}, in.Upstream) {
				return nil, platform.Bad("Unknown DNS provider")
			}
			if in.Modules != nil && (*in.Modules < 0 || *in.Modules > 15) {
				return nil, platform.Bad("Choose valid protection modules")
			}
			if in.Services != nil && (*in.Services < 0 || *in.Services > 15) {
				return nil, platform.Bad("Unknown service selection")
			}
			if in.TorTCP != nil && *in.TorTCP && (!online || !report.TorListener) {
				return nil, platform.Bad("Tor is unavailable on the gateway")
			}
			_, err = a.Tx.ExecContext(a.Ctx, "UPDATE shield_peer SET profile=$1,modules=coalesce($3::smallint,modules),web_only=coalesce($4::boolean,web_only),upstream=coalesce(nullif($5,''),upstream),managed=coalesce($6::boolean,managed),services=coalesce($7::smallint,services),family_dns=coalesce($8::boolean,family_dns),tor_tcp=coalesce($9::boolean,tor_tcp) WHERE id=$2", in.Profile, in.ID, in.Modules, in.WebOnly, in.Upstream, in.Managed, in.Services, in.FamilyDNS, in.TorTCP)
		} else {
			if owner != a.ID {
				return nil, platform.Forbidden
			}
			name, e := shieldName(a, in.ID, in.Name)
			if e != nil {
				return nil, e
			}
			_, err = a.Tx.ExecContext(a.Ctx, "UPDATE shield_peer SET name=$1 WHERE id=$2", name, in.ID)
		}
	case "rule", "lookup", "trace":
		if in.ID == "household" {
			if op != "rule" || a.Role != "owner" {
				return nil, platform.Forbidden
			}
		} else {
			var mine bool
			if e := a.Tx.QueryRowContext(a.Ctx, "SELECT true FROM shield_peer WHERE id=$1 AND NOT mesh_only AND owner=$2 AND (NOT managed OR $3)", in.ID, a.ID, op != "rule" || a.Role == "owner").Scan(&mine); e != nil {
				return nil, platform.Forbidden
			}
		}
		d := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(in.Domain), "*."))
		if op == "trace" {
			if !slices.Contains([]string{"start", "read", "stop"}, in.Trace) {
				return nil, platform.Bad("Choose a diagnostic action")
			}
		} else if !shield.Domain(d) || in.Hours < 0 || in.Hours > 8760 || in.Delay < 0 || in.Delay > 8760 {
			return nil, platform.Bad("Check the domain and schedule")
		}
		if op == "lookup" || op == "trace" {
			if !online {
				return nil, platform.Bad("Gateway offline")
			}
			c, e := net.DialTimeout("unix", "/run/shield/report/lookup.sock", time.Second)
			if e != nil {
				return nil, platform.Bad("Policy lookup unavailable")
			}
			defer c.Close()
			_ = c.SetDeadline(time.Now().Add(time.Second))
			var result shield.Decision
			req := shield.Lookup{ID: in.ID, Domain: d}
			if op == "trace" {
				req.Domain = ""
				req.Trace = in.Trace
				req.Scope = platform.Digest("shield/" + a.Session)
			}
			if json.NewEncoder(c).Encode(req) != nil || json.NewDecoder(c).Decode(&result) != nil {
				return nil, platform.Bad("Device is not active yet")
			}
			if op == "trace" {
				if result.Trace == nil {
					return nil, platform.Bad("Diagnostics unavailable")
				}
				return platform.Fields{"until": result.Trace.Until, "events": result.Trace.Events}, nil
			}
			out["decision"] = result
			break
		}
		x, e := a.Personal("rule", in.ID+"/"+platform.Digest(d))
		if e != nil {
			return nil, e
		}
		x.Parent = in.ID
		if in.Remove {
			err = a.Erase(x.ID, x.Version)
		} else {
			if in.Address != "" {
				ip := net.ParseIP(in.Address)
				if !in.Allow || ip == nil || ip.IsPrivate() || !ip.IsGlobalUnicast() || ip.Equal(net.IPv4(168, 63, 129, 16)) {
					return nil, platform.Bad("For a DNS record choose Allow and use a public IP")
				}
				in.Address = ip.String()
			}
			rule := shield.Rule{Domain: d, Address: in.Address, Allow: in.Allow, Start: now.Unix() + int64(in.Delay)*3600}
			if in.Hours != 0 {
				rule.Until = rule.Start + int64(in.Hours)*3600
			}
			_, err = a.Save(x, rule)
		}
	default:
		return nil, platform.Missing
	}
	if err != nil {
		return nil, err
	}
	if (op == "enroll" || op == "rotate") && os.Getenv("LIFEOS_SHIELD_LINK") == "yes" {
		token, e := platform.AppProof("shield", in.ID, "https-link", in.Key)
		if e != nil {
			return nil, e
		}
		out["linkToken"] = token
	}
	if op == "revoke" {
		if _, err = a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_item WHERE app='shield' AND kind='rule' AND parent=$1", in.ID); err != nil {
			return nil, err
		}
	}
	if _, err = a.Tx.ExecContext(a.Ctx, "INSERT INTO shield_audit VALUES($1,$2,$3,now())", a.ID, op, in.ID); err != nil {
		return nil, err
	}
	if op == "enroll" || op == "revoke" || op == "rotate" {
		_, err = a.Tx.ExecContext(a.Ctx, "INSERT INTO lifeos_notice(member,app,event,subject) VALUES($1,'shield',$2,$3) ON CONFLICT DO NOTHING", owner, "shield-"+op, in.ID)
	}
	return out, err
}

func ShieldWorker(s *platform.Server, ctx context.Context) {
	if shieldHost() == "" || !shield.Public(os.Getenv("LIFEOS_SHIELD_PUBLIC_KEY")) {
		return
	}
	var last map[string]shield.Traffic
	var flushed, cleaned, unhealthy time.Time
	ticker := time.NewTicker(8 * time.Second)
	defer ticker.Stop()
	for {
		now := time.Now()
		e := WritePeers(s, ctx)
		report := ShieldReport()
		if e != nil || !report.Ready(now) || !report.Resolver || !report.Filter {
			if unhealthy.IsZero() {
				unhealthy = now
			}
			if now.Sub(unhealthy) > 2*time.Minute {
				shieldAlert(s, ctx, "shield-outage", now)
			}
		} else {
			unhealthy = time.Time{}
		}
		if report.Ready(now) && now.Sub(flushed) >= time.Minute {
			for id, t := range report.Traffic {
				t.Measured = report.Timestamp
				report.Traffic[id] = t
				if prev, ok := last[id]; ok {
					if err := StoreShieldUsage(s, ctx, id, t, prev); err != nil {
						report.Traffic[id] = prev
					}
				}
			}
			flushed = now
			last = report.Traffic
			for _, src := range report.Sources {
				if src.Disabled {
					continue
				}
				if (src.Failures >= 3 && now.Unix()-src.Checked > int64(src.Hours)*7200) || src.Changed > 0 && now.Unix()-src.Changed > 7*86400 {
					shieldAlert(s, ctx, "shield-stale", now)
					break
				}
			}
		}
		if now.Sub(cleaned) >= time.Hour {
			_, _ = s.Db.ExecContext(ctx, "DELETE FROM mesh_link WHERE expires<=now()")
			_, _ = s.Db.ExecContext(ctx, "DELETE FROM shield_invite WHERE expires<=now()")
			_, _ = s.Db.ExecContext(ctx, "DELETE FROM shield_audit WHERE stamp<now()-interval '90 days'")
			_, _ = s.Db.ExecContext(ctx, `DELETE FROM shield_usage u USING shield_peer p LEFT JOIN shield_retention r ON r.member=p.owner WHERE u.peer=p.id AND bucket<now()-coalesce(r.days,31)*interval '1 day'`)
			_, _ = s.Db.ExecContext(ctx, `DELETE FROM shield_event e USING shield_peer p LEFT JOIN shield_retention r ON r.member=p.owner WHERE e.peer=p.id AND stamp<now()-coalesce(r.days,31)*interval '1 day'`)
			_ = SendShieldSummaries(s, ctx)
			cleaned = now
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-ShieldChanged:
		}
	}
}

func WritePeers(s *platform.Server, ctx context.Context) error {
	c := shield.Config{Stamp: time.Now(), Gateway: os.Getenv("LIFEOS_SHIELD_PUBLIC_KEY")}
	if e := s.Db.QueryRowContext(ctx, "SELECT disabled FROM shield_sources WHERE singleton").Scan(&c.Disabled); e != nil {
		return e
	}
	rows, e := s.Db.QueryContext(ctx, `SELECT d.id,d.pub,d.slot,d.profile,d.modules,d.upstream,d.web_only,d.services,d.family_dns,d.tor_tcp,d.mesh_only,i.owner,i.id,i.payload
 FROM shield_peer d JOIN members m ON m.id=d.owner AND m.active
 LEFT JOIN lifeos_access l ON l.member=m.id LEFT JOIN lifeos_app_policy p ON p.app=CASE WHEN d.mesh_only THEN 'mesh' ELSE 'shield' END AND p.member=d.owner
 LEFT JOIN lifeos_item i ON i.app='shield' AND i.kind='rule' AND ((i.owner=d.owner AND i.parent=d.id AND (NOT d.managed OR m.role='owner')) OR (i.parent='household' AND EXISTS(SELECT FROM members admin WHERE admin.id=i.owner AND admin.role='owner' AND admin.active)))
 WHERE (NOT d.mesh_only OR EXISTS (SELECT FROM mesh_device WHERE peer=d.id)) AND NOT coalesce(l.restricted,false) AND (m.role='owner' OR coalesce(p.enabled,true)) ORDER BY d.id,(i.parent='household') DESC,i.id`)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var p shield.Peer
		var owner, id sql.NullString
		var data []byte
		if e = rows.Scan(&p.ID, &p.Key, &p.Slot, &p.Profile, &p.Modules, &p.Upstream, &p.WebOnly, &p.Services, &p.FamilyDNS, &p.TorTCP, &p.MeshOnly, &owner, &id, &data); e != nil {
			return e
		}
		if len(c.Peers) == 0 || c.Peers[len(c.Peers)-1].ID != p.ID {
			if os.Getenv("LIFEOS_SHIELD_LINK") == "yes" {
				token, err := platform.AppProof("shield", p.ID, "https-link", p.Key)
				if err != nil {
					return err
				}
				p.LinkHash = platform.Digest(token)
			}
			c.Peers = append(c.Peers, p)
		}
		if id.Valid {
			raw, e := platform.AppSeal("shield", owner.String, "item/"+id.String+"/rule", data, false)
			if e != nil {
				return e
			}
			var rule shield.Rule
			if e = json.Unmarshal(raw, &rule); e != nil {
				return e
			}
			peer := &c.Peers[len(c.Peers)-1]
			peer.Rules = append(peer.Rules, rule)
		}
	}
	if e = rows.Err(); e != nil {
		return e
	}
	if mesh, e := MeshRoutes(s, ctx); e == nil {
		c.Mesh = mesh
	}
	raw, e := json.Marshal(c)
	if e != nil {
		return e
	}
	file := ShieldControl
	if e = os.WriteFile(file+".tmp", raw, 0640); e != nil {
		return e
	}
	return os.Rename(file+".tmp", file)
}

func shieldAlert(s *platform.Server, ctx context.Context, event string, now time.Time) {
	_, _ = s.Db.ExecContext(ctx, "INSERT INTO lifeos_notice(member,app,event,subject) SELECT id,'shield',$1,$2 FROM members WHERE role='owner' AND active ON CONFLICT DO NOTHING", event, strconv.FormatInt(now.Unix()/86400, 10))
}

func StoreShieldUsage(s *platform.Server, ctx context.Context, id string, t, p shield.Traffic) error {
	delta := func(v, last int64) int64 {
		if v < last {
			return max(0, v)
		}
		return v - last
	}
	now := time.Now().Unix()
	connected := t.Handshake > now-180
	wasConnected := p.Handshake > now-240
	event := ""
	if p.Handshake != t.Handshake && connected && !wasConnected {
		event = "Handshake established"
	}
	if t.Handshake > 0 && !connected && wasConnected {
		event = "Handshake expired"
	}
	if event != "" {
		_, _ = s.Db.ExecContext(ctx, `INSERT INTO shield_event(peer,event) SELECT d.id,$2 FROM shield_peer d LEFT JOIN shield_retention r ON d.owner=r.member WHERE d.id=$1 AND NOT d.mesh_only AND coalesce(r.days,31)>0 ON CONFLICT DO NOTHING`, id, event)
	}
	if t.Sent == p.Sent && t.Received == p.Received && t.Queries == p.Queries {
		return nil
	}
	threats := delta(t.Threats, p.Threats)
	seconds := max(0, t.Measured-p.Measured)
	if p.Measured == 0 {
		seconds = 0
	}
	rate := int64(0)
	if seconds > 0 {
		rate = (delta(t.Sent, p.Sent) + delta(t.Received, p.Received)) / seconds
	}
	_, err := s.Db.ExecContext(ctx, `INSERT INTO shield_usage(peer,bucket,rx,tx,queries,blocked,threats,advertising,extended,family,active_seconds,peak_rate)
 SELECT d.id,date_trunc('hour',now()),$2::bigint,$3::bigint,$4::bigint,$5::bigint,$6::bigint,$7::bigint,$8::bigint,$9::bigint,$10::bigint,$11::bigint
 FROM shield_peer d LEFT JOIN shield_retention r ON d.owner=r.member WHERE d.id=$1 AND NOT d.mesh_only AND coalesce(r.days,31)>0
 ON CONFLICT(peer,bucket) DO UPDATE SET rx=shield_usage.rx+excluded.rx,tx=shield_usage.tx+excluded.tx,
 queries=shield_usage.queries+excluded.queries,blocked=shield_usage.blocked+excluded.blocked,threats=shield_usage.threats+excluded.threats,
 advertising=shield_usage.advertising+excluded.advertising,extended=shield_usage.extended+excluded.extended,family=shield_usage.family+excluded.family,active_seconds=shield_usage.active_seconds+excluded.active_seconds,peak_rate=greatest(shield_usage.peak_rate,excluded.peak_rate)`,
		id, delta(t.Sent, p.Sent), delta(t.Received, p.Received), delta(t.Queries, p.Queries), delta(t.Blocked, p.Blocked), threats, delta(t.Ads, p.Ads), delta(t.Extended, p.Extended), delta(t.Family, p.Family), seconds, rate)
	if err == nil && threats >= 10 {
		_, _ = s.Db.ExecContext(ctx, `INSERT INTO shield_event(peer,event) SELECT d.id,'Threat spike blocked' FROM shield_peer d LEFT JOIN shield_retention r ON d.owner=r.member WHERE d.id=$1 AND NOT d.mesh_only AND coalesce(r.days,31)>0 ON CONFLICT DO NOTHING`, id)
		_, _ = s.Db.ExecContext(ctx, "INSERT INTO lifeos_notice(member,app,event,subject) SELECT owner,'shield','shield-threats',$1 FROM shield_peer WHERE id=$2 ON CONFLICT DO NOTHING", strconv.FormatInt(time.Now().Unix()/86400, 10), id)
	}
	return err
}

func SendShieldSummaries(s *platform.Server, ctx context.Context) error {
	_, e := s.Db.ExecContext(ctx, `WITH due AS (
 UPDATE shield_retention SET next_summary=now()+summary_days*interval '1 day'
 WHERE summary_days>0 AND next_summary<=now() AND days>0 RETURNING member,summary_days)
 INSERT INTO lifeos_notice(member,app,event,subject)
 SELECT due.member,'shield','shield-summary',to_char(now() AT TIME ZONE 'UTC','YYYY-MM-DD') FROM due
 JOIN members m ON due.member=m.id AND m.active
 WHERE EXISTS(SELECT FROM shield_usage u JOIN shield_peer p ON u.peer=p.id
 WHERE p.owner=due.member AND u.bucket>=now()-due.summary_days*interval '1 day')
 ON CONFLICT DO NOTHING`)
	return e
}
