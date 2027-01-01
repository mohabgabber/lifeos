package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAtlasPacks(t *testing.T) {
	packs, e := atlasLoad()
	if e != nil || len(packs) != 6 {
		t.Fatalf("build packs: %v, %d", e, len(packs))
	}
	for name, p := range packs {
		if p.meta.Size != len(p.text) || p.meta.Hash != fmt.Sprintf("%x", sha256.Sum256([]byte(p.text))) {
			t.Fatal("bad pack fingerprint", name)
		}
		var data atlasGeometry
		if e = json.Unmarshal([]byte(p.text), &data); e != nil || len(data.Maps) != 15 {
			t.Fatal(name, e)
		}
		for _, y := range atlasYears {
			if _, ok := data.Maps[y]; !ok {
				t.Fatal(name, y)
			}
		}
	}
	for _, invalid := range []string{"M0,0 10,4 7,6", "M0,0 360,188 7,6Z", "M0,0 4,1Z"} {
		if _, err := atlasBounds(invalid); err == nil {
			t.Fatal(invalid)
		}
	}
}
func TestAtlasMemberViews(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	s := server{db: financeTestDatabase(t), zone: time.UTC}
	api := s.handler()
	do := func(who, op string, body fields, want int) fields {
		t.Helper()
		b, _ := json.Marshal(body)
		req := httptest.NewRequest("POST", "/api/v1/atlas/"+op, bytes.NewReader(b))
		req.Header.Set("X-Ledger", "1")
		req.Header.Set("Authorization", "Bearer "+who)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s got %d %.140s", op, w.Code, w.Body.String())
		}
		var result fields
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	do("one", "pack", fields{"region": "unknown"}, 404)
	do("one", "pack", fields{"region": "med"}, 200)
	m := atlasBookmark{Title: "Nile", Year: -1, Other: 1, Region: "world", X: 209, Y: 66, Span: 18}
	list := do("one", "save", fields{"mark": m}, 200)["marks"].([]any)
	id := list[0].(map[string]any)["id"]
	if len(do("two", "catalog", fields{}, 200)["marks"].([]any)) != 0 {
		t.Fatal("cross-member views")
	}
	do("two", "remove", fields{"id": id}, 404)
	m.Year = 0
	do("one", "save", fields{"mark": m}, 400)
	if len(do("one", "remove", fields{"id": id}, 200)["marks"].([]any)) != 0 {
		t.Fatal("bookmark remained")
	}
}

func TestAtlasAfricaGuide(t *testing.T) {
	packs, err := atlasLoad()
	if err != nil {
		t.Fatal(err)
	}
	a := packs["africa"]
	var data struct {
		Version string
		Guide   struct {
			SourceNames map[string]string
			Places      []struct {
				ID     string
				Events []struct{ Source string }
			}
			Routes []struct {
				Name, Layer string
				From, To    int
			}
		}
	}
	if json.Unmarshal([]byte(a.text), &data) != nil || data.Version != atlasVersion || data.Version != a.meta.Version {
		t.Fatal("regional guide update")
	}
	dated := 0
	for _, p := range data.Guide.Places {
		for _, e := range p.Events {
			if e.Source != "" {
				if data.Guide.SourceNames[e.Source] == "" {
					t.Fatal("missing citation caption", e.Source)
				}
				dated++
			}
		}
	}
	if dated < 19 {
		t.Fatal("missing event citations")
	}
	for _, r := range data.Guide.Routes {
		if r.Layer == "Movement" && r.From == 1594 && r.To == 1608 {
			return
		}
	}
	t.Fatal("exile link missing")
}

func TestAtlasGuideHistory(t *testing.T) {
	packs, err := atlasLoad()
	if err != nil {
		t.Fatal(err)
	}
	var data struct{ Guide fields }
	if err = json.Unmarshal([]byte(packs["americas"].text), &data); err != nil {
		t.Fatal(err)
	}
	g := data.Guide
	places := g["places"].([]any)
	var city fields
	count := 0
	for _, row := range places {
		p := row.(fields)
		if p["x"].(float64) > 140 {
			continue
		}
		count++
		if p["id"] == "mexico-city" {
			city = p
		}
		for _, e := range p["events"].([]any) {
			if e.(fields)["source"] == nil {
				t.Fatalf("missing citation in %v", p["id"])
			}
		}
	}
	if count < 9 || city == nil || len(g["journeys"].([]any)) < 8 {
		t.Fatal("missing guide stops")
	}
	name := city["names"].([]any)[0].(fields)
	if name["name"] != "Tenochtitlán" || name["to"] != float64(1521) {
		t.Fatal(name)
	}
	check := func(key string, v any) {
		t.Helper()
		original := city[key]
		city[key] = v
		b, _ := json.Marshal(g)
		if validateAtlasGuide(b) == nil {
			t.Fatalf("accepted invalid %s", key)
		}
		city[key] = original
	}
	check("names", []any{name, name})
	check("names", []fields{{"from": 0, "to": 1420, "source": "templo", "name": "Invalid"}})
	check("names", []fields{{"from": 1420, "to": 1510, "source": "unknown", "name": "Invalid"}})
	e := city["events"].([]any)[0]
	check("events", []any{e, e})
	check("sources", []string{"mexico-city"})
}
