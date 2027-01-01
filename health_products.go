package main

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"sort"
	"strings"
	"sync"
)

//go:embed internal/foods/products.json.gz
var labelArchive []byte

type catalogLabel struct {
	foodPart
	Aliases string `json:"aliases"`
}

var packagedFoods = sync.OnceValue(func() []foodPart {
	// Keep manufacturer label variants separate by market and package, even
	// when the brand matches a generic historical USDA record.
	out := []foodPart{
		{ID: "label-264556669", Name: "Monster Energy Original", Portion: "500 ml · UK", ML: 500, Kcal: 48, Carbs: 12, Source: "Tesco UK · 264556669"},
		{ID: "label-290328463", Name: "Monster Energy Ultra", Portion: "500 ml · UK", ML: 500, Kcal: 2.2, Carbs: .88, Source: "Tesco UK · 290328463"},
		{ID: "label-317553436", Name: "Doritos Tangy Cheese", Portion: "180 g · UK", Grams: 180, Kcal: 480, Carbs: 61, Fat: 22, Protein: 6.8, Source: "Tesco UK · 317553436"},
		{ID: "label-317556669", Name: "Doritos Chilli Heatwave", Portion: "180 g · UK", Grams: 180, Kcal: 478, Carbs: 60, Fat: 22, Protein: 6.4, Source: "Tesco UK · 317556669"},
	}
	if z, e := gzip.NewReader(bytes.NewReader(labelArchive)); e == nil {
		defer z.Close()
		var rows []catalogLabel
		if json.NewDecoder(z).Decode(&rows) == nil {
			for _, row := range rows {
				if row.valid() {
					p := row.foodPart
					p.Search = row.Aliases
					out = append(out, p)
				}
			}
		}
	}
	for i, p := range out {
		key := normalizeFood(p.Name + " " + p.Portion + " " + p.ID + " " + p.Search)
		if strings.Contains(key, "monster") {
			key += " مونستر مشروب طاقة"
		}
		if strings.Contains(key, "doritos") {
			key += " دوريتوس دوريتوز"
		}
		out[i].Search = key
	}
	return out
})

func (p foodPart) amount() float64 { return p.Grams + p.ML }
func brandFromLabel(words []string) []foodPart {
	for _, key := range words {
		switch key {
		case "doritos", "دوريتوس", "دوريتوز", "monster", "مونستر":
			return packageMatches(key, words)
		}
	}
	return nil
}

func packageMatches(key string, words []string) []foodPart {
	choices := findFoods(key)
	out := []foodPart{}
	for _, p := range choices {
		if strings.HasPrefix(p.ID, "label-") || strings.HasPrefix(p.ID, "off-") {
			out = append(out, p)
		}
	}
	score := func(p foodPart) int {
		n := 0
		fields := " " + p.Search + " "
		for _, w := range words {
			if len(w) > 1 && strings.Contains(fields, " "+w+" ") {
				n++
			}
		}
		return n
	}
	sort.SliceStable(out, func(i, j int) bool { return score(out[i]) > score(out[j]) })
	return out[:min(len(out), 6)]
}
