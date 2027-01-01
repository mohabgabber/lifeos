package main

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"testing"
	"time"
)

func TestMeshGrants(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	s := server{db: financeTestDatabase(t), zone: time.UTC}
	call := settingsClient(t, &s)
	pub := func() string {
		k, e := ecdh.X25519().GenerateKey(rand.Reader)
		if e != nil {
			t.Fatal(e)
		}
		return base64.StdEncoding.EncodeToString(k.PublicKey().Bytes())
	}
	query := func(q string, p ...any) {
		if _, e := s.db.Exec(q, p...); e != nil {
			t.Fatal(e)
		}
	}
	for i, id := range []string{"one", "two"} {
		name, e := appSeal("shield", id, "name/"+id, []byte("private name"), true)
		if e != nil {
			t.Fatal(e)
		}
		query("INSERT INTO shield_peer(id,owner,slot,pub,name) VALUES ($1,$1,$2,$3,$4)", id, i+2, pub(), name)
		query("INSERT INTO mesh_device(peer,chat_key) VALUES ($1,$2)", id, pub())
	}
	routes := func(n int) {
		v, e := s.meshRoutes(context.Background())
		if e != nil || len(v) != n {
			t.Fatalf("expected %d routes, got %v, %v", n, v, e)
		}
	}
	request := fields{"peer": "one", "other": "two", "protocol": "udp", "port": 25000, "hours": 1}
	call("two", "v1/mesh/request", request, 400)
	call("one", "v1/mesh/request", request, 200)
	routes(0)
	status := call("two", "v1/mesh/status", fields{}, 200)
	for _, x := range status["devices"].([]any) {
		d := x.(fields)
		if d["key"] != nil || d["mine"] == false && d["name"] == "private name" {
			t.Fatal("private data in web response")
		}
	}
	id := status["links"].([]any)[0].(fields)["id"]
	call("one", "v1/mesh/accept", fields{"id": id}, 400)
	call("two", "v1/mesh/accept", fields{"id": id}, 200)
	routes(1)
	query("UPDATE shield_peer SET web_only=true WHERE owner='two'")
	routes(0)
	query("UPDATE shield_peer SET web_only=false WHERE owner='two'")
	routes(1)
	query("INSERT INTO lifeos_app_policy(app,member,enabled) VALUES ('mesh','two',false)")
	routes(0)
	call("two", "v1/mesh/status", fields{}, 403)
	query("UPDATE lifeos_app_policy SET enabled=true WHERE member='two' AND app='mesh'")
	query("UPDATE mesh_link SET expires=now()-interval '1 second'")
	routes(0)
	call("one", "v1/mesh/request", request, 200)
	call("two", "v1/mesh/leave", fields{"peer": "one"}, 400)
	call("one", "v1/mesh/leave", fields{"peer": "one"}, 200)
	if len(call("two", "v1/mesh/status", fields{}, 200)["links"].([]any)) != 0 {
		t.Fatal("grants survived revocation")
	}
}
