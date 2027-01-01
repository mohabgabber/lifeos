package model

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	fooddata "lifeos/backend/internal/foods"
	"sort"
	"strings"
	"sync"
)

type catalogLabel struct {
	FoodPart
	Aliases string `json:"aliases"`
}

var PackagedFoods = sync.OnceValue(func() []FoodPart {
	// Keep manufacturer label variants separate by market and package, even
	// when the brand matches a generic historical USDA record.
	out := []FoodPart{
		{ID: "label-264556669", Name: "Monster Energy Original", Portion: "500 ml · UK", ML: 500, Kcal: 48, Carbs: 12, Source: "Tesco UK · 264556669"},
		{ID: "label-290328463", Name: "Monster Energy Ultra", Portion: "500 ml · UK", ML: 500, Kcal: 2.2, Carbs: .88, Source: "Tesco UK · 290328463"},
		{ID: "label-317553436", Name: "Doritos Tangy Cheese", Portion: "180 g · UK", Grams: 180, Kcal: 480, Carbs: 61, Fat: 22, Protein: 6.8, Source: "Tesco UK · 317553436"},
		{ID: "label-317556669", Name: "Doritos Chilli Heatwave", Portion: "180 g · UK", Grams: 180, Kcal: 478, Carbs: 60, Fat: 22, Protein: 6.4, Source: "Tesco UK · 317556669"},
	}
	if z, e := gzip.NewReader(bytes.NewReader(fooddata.Products)); e == nil {
		defer z.Close()
		var rows []catalogLabel
		if json.NewDecoder(z).Decode(&rows) == nil {
			for _, row := range rows {
				if row.Valid() {
					p := row.FoodPart
					p.Search = row.Aliases
					out = append(out, p)
				}
			}
		}
	}
	for i, p := range out {
		key := NormalizeFood(p.Name + " " + p.Portion + " " + p.ID + " " + p.Search)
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

func (p FoodPart) Amount() float64 { return p.Grams + p.ML }

func brandFromLabel(words []string) []FoodPart {
	for _, key := range words {
		switch key {
		case "doritos", "دوريتوس", "دوريتوز", "monster", "مونستر":
			return packageMatches(key, words)
		}
	}
	return nil
}

func packageMatches(key string, words []string) []FoodPart {
	choices := FindFoods(key)
	out := []FoodPart{}
	for _, p := range choices {
		if strings.HasPrefix(p.ID, "label-") || strings.HasPrefix(p.ID, "off-") {
			out = append(out, p)
		}
	}
	score := func(p FoodPart) int {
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
