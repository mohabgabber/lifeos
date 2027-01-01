package main

import (
	"context"
	"database/sql"
	"lifeos/internal/shield"
	"net/http"
	"os"
	"time"
)

const meshPairs = ` FROM mesh_link l JOIN mesh_eligible a ON a.id=l.src JOIN mesh_eligible b ON b.id=l.dst WHERE l.expires>now() `

func (s *server) meshRoutes(ctx context.Context) ([]shield.MeshRoute, error) {
	rows, e := s.db.QueryContext(ctx, "SELECT l.src,l.dst,l.protocol,l.port,extract(epoch from l.expires)::bigint"+meshPairs+" AND l.accepted")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var routes []shield.MeshRoute
	for rows.Next() {
		var rule shield.MeshRoute
		if e = rows.Scan(&rule.From, &rule.To, &rule.Protocol, &rule.Port, &rule.Expires); e != nil {
			return nil, e
		}
		routes = append(routes, rule)
	}
	return routes, rows.Err()
}

func meshAPI(a appRequest, op string, r *http.Request) (any, error) {
	var in struct {
		ID, Peer, Other, Key, Protocol, Public, Name string
		Port, Hours                                  int
	}
	if e := decode(r, &in); e != nil {
		return nil, e
	}
	if a.Restricted {
		return nil, forbidden
	}
	if op == "status" {
		return meshStatus(a, nativeClient(r))
	}
	// A member can always remove their own enrollment, even after a policy change.
	var res sql.Result
	var e error
	switch op {
	case "network":
		if !nativeClient(r) || !shield.Public(in.Public) || !shield.Public(in.Key) || in.Key == in.Public {
			return nil, bad("Use separate device and chat identities")
		}
		report := shieldReport()
		if !report.Ready(time.Now()) || shieldHost() == "" || report.Gateway == in.Public || report.Gateway == in.Key {
			return nil, bad("The household network is offline")
		}
		if _, e = a.tx.ExecContext(a.ctx, "SELECT pg_advisory_xact_lock(430961)"); e != nil {
			return nil, e
		}
		id := randomID()
		sealed, e := shieldName(a, id, in.Name)
		if e != nil {
			return nil, e
		}
		var slot int
		e = a.tx.QueryRowContext(a.ctx, `SELECT s FROM generate_series(2,254) s WHERE NOT EXISTS(SELECT FROM shield_peer WHERE slot=s)
 AND NOT EXISTS(SELECT FROM shield_peer WHERE pub IN ($1,$2)) AND NOT EXISTS(SELECT FROM mesh_device WHERE chat_key IN ($1,$2))
 AND (SELECT count(*) FROM shield_peer WHERE owner=$3 AND mesh_only)<16 ORDER BY s LIMIT 1`, in.Public, in.Key, a.ID).Scan(&slot)
		if e == sql.ErrNoRows {
			return nil, bad("Remove an old network device before joining again")
		}
		if e != nil {
			return nil, e
		}
		if _, e = a.tx.ExecContext(a.ctx, "INSERT INTO shield_peer(id,owner,slot,pub,name,mesh_only) VALUES ($1,$2,$3,$4,$5,true)", id, a.ID, slot, in.Public, sealed); e != nil {
			return nil, e
		}
		if _, e = a.tx.ExecContext(a.ctx, "INSERT INTO mesh_device(peer,chat_key) VALUES ($1,$2)", id, in.Key); e != nil {
			return nil, e
		}
		p := shield.Peer{Slot: slot}
		result := fields{"id": id, "ip": p.IP(), "ipv6": p.IPv6(), "gateway": report.Gateway, "endpoint": shieldHost(), "exit": report.Exit4}
		if os.Getenv("LIFEOS_SHIELD_LINK") == "yes" {
			token, e := appProof("shield", id, "https-link", in.Public)
			if e != nil {
				return nil, e
			}
			result["linkToken"] = token
		}
		return result, nil
	case "depart":
		res, e = a.tx.ExecContext(a.ctx, "DELETE FROM shield_peer WHERE id=$1 AND owner=$2 AND mesh_only", in.Peer, a.ID)

	case "join":
		if !nativeClient(r) || !shield.Public(in.Key) {
			return nil, bad("Use a native device key")
		}
		res, e = a.tx.ExecContext(a.ctx, `INSERT INTO mesh_device(peer,chat_key)
 SELECT id,$3 FROM mesh_eligible WHERE id=$1 AND owner=$2 AND NOT mesh_only AND chat_key IS NULL AND pub<>$3
 AND NOT EXISTS(SELECT FROM shield_peer WHERE pub=$3) ON CONFLICT DO NOTHING`, in.Peer, a.ID, in.Key)
	case "leave":
		res, e = a.tx.ExecContext(a.ctx, "DELETE FROM mesh_device WHERE peer=$1 AND EXISTS(SELECT FROM shield_peer WHERE id=$1 AND owner=$2 AND NOT mesh_only)", in.Peer, a.ID)
	case "request":
		if in.Peer == in.Other || (in.Protocol != "tcp" && in.Protocol != "udp") || in.Port < 1024 || in.Port > 65535 || (in.Hours != 1 && in.Hours != 24 && in.Hours != 720) {
			return nil, bad("Choose a port above 1023 and a valid duration")
		}
		if _, e = a.tx.ExecContext(a.ctx, "DELETE FROM mesh_link WHERE expires<=now() AND (src=$1 OR dst=$1)", in.Peer); e != nil {
			return nil, e
		}
		res, e = a.tx.ExecContext(a.ctx, `INSERT INTO mesh_link(id,src,dst,protocol,port,expires)
 SELECT $1,a.id,b.id,$5,$6,now()+$7::integer*interval '1 hour' FROM mesh_eligible a,mesh_eligible b
 WHERE NOT a.mesh_only AND NOT b.mesh_only AND a.owner=$2 AND a.id=$3 AND b.id=$4 AND a.chat_key IS NOT NULL AND b.chat_key IS NOT NULL
 AND (SELECT count(*) FROM mesh_link WHERE src=$3 AND expires>now())<64
 AND (SELECT count(*) FROM mesh_link WHERE src=$3 AND dst=$4 AND NOT accepted AND expires>now())<5
 ON CONFLICT DO NOTHING`, randomID(), a.ID, in.Peer, in.Other, in.Protocol, in.Port, in.Hours)
	case "accept":
		res, e = a.tx.ExecContext(a.ctx, `UPDATE mesh_link l SET accepted=true WHERE id=$1 AND NOT accepted AND expires>now()
 AND EXISTS(SELECT FROM mesh_eligible WHERE id=l.dst AND owner=$2) AND EXISTS(SELECT FROM mesh_eligible WHERE id=l.src)`, in.ID, a.ID)
	case "remove":
		res, e = a.tx.ExecContext(a.ctx, `DELETE FROM mesh_link l WHERE id=$1 AND EXISTS(SELECT FROM shield_peer WHERE owner=$2 AND id IN (l.src,l.dst))`, in.ID, a.ID)
	default:
		return nil, forbidden
	}
	if e != nil {
		return nil, e
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil, bad("Access changed or a request already exists. Refresh Mesh.")
	}
	return fields{"ok": true}, nil
}

func meshStatus(a appRequest, native bool) (any, error) {
	rows, e := a.tx.QueryContext(a.ctx, `SELECT id,owner,slot,name,person,coalesce(chat_key,''),mesh_only FROM mesh_eligible
 WHERE owner=$1 OR chat_key IS NOT NULL ORDER BY person,slot`, a.ID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	devices, links := []fields{}, []fields{}
	report := shieldReport()
	now := time.Now()
	for rows.Next() {
		var id, owner, person, key string
		var slot int
		var sealed []byte
		var network bool
		if e = rows.Scan(&id, &owner, &slot, &sealed, &person, &key, &network); e != nil {
			return nil, e
		}
		p := shield.Peer{Slot: slot}
		d := fields{"id": id, "name": person, "mine": owner == a.ID, "joined": key != "", "network": network, "ip": p.IP(), "ipv6": p.IPv6()}
		if owner == a.ID {
			name, err := appSeal("shield", owner, "name/"+id, sealed, false)
			if err != nil {
				return nil, err
			}
			d["name"] = string(name)
		}
		if native {
			d["key"] = key
		}
		if t, ok := report.Traffic[id]; ok && report.Ready(now) && (owner == a.ID || network) {
			d["connected"] = t.Handshake > 0 && now.Unix()-t.Handshake < 180
			if owner == a.ID {
				d["handshake"] = t.Handshake
			}
		}
		devices = append(devices, d)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	rows, e = a.tx.QueryContext(a.ctx, "SELECT l.id,l.src,l.dst,l.protocol,l.port,l.accepted,l.expires,b.owner=$1"+meshPairs+" AND (a.owner=$1 OR b.owner=$1) ORDER BY l.accepted,l.expires", a.ID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var id, src, dst, protocol string
		var port int
		var accepted, incoming bool
		var expires time.Time
		if e = rows.Scan(&id, &src, &dst, &protocol, &port, &accepted, &expires, &incoming); e != nil {
			return nil, e
		}
		links = append(links, fields{"id": id, "src": src, "dst": dst, "port": port, "protocol": protocol, "accepted": accepted, "incoming": incoming, "expires": expires.Unix()})
	}
	return fields{"devices": devices, "links": links, "online": report.Ready(now)}, rows.Err()
}
