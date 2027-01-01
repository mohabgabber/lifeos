package model

import (
	"encoding/json"
	"golang.org/x/net/html"
	"io"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"slices"
	"strings"
	"unicode/utf8"
)

// A batch and a serving each retain the original ingredient list. The balance
// is derived from surviving diary entries and inventory adjustments so an
// offline retry, edit or deletion never needs a second write to update stock.
type KitchenInfo struct {
	Kind    string  `json:"kind,omitempty"`
	Ref     string  `json:"ref,omitempty"`
	Cooked  float64 `json:"cooked,omitempty"`
	Minutes float64 `json:"minutes,omitempty"`
	Link    string  `json:"link,omitempty"`
	Method  string  `json:"method,omitempty"`
}

func validateKitchen(v *HealthEntry) error {
	k := v.Kitchen
	if k == nil {
		if v.Type == "pantry" {
			return platform.Bad("Choose a pantry action")
		}
		return nil
	}
	if k.Cooked < 0 || k.Cooked > 1e6 || k.Minutes < 0 || k.Minutes > 10080 || len(k.Ref) > 160 || len(k.Method) > 16000 || len(k.Link) > 4096 {
		return platform.Bad("Check the cooked yield, preparation time and directions")
	}
	if k.Link != "" {
		if _, err := musicmodel.PodcastURL(k.Link); err != nil {
			return platform.Bad("Use a public HTTPS recipe address")
		}
	}
	switch v.Type {
	case "pantry":
		if k.Kind == "batch" {
			return nil
		}
		if k.Kind == "product" && ValidKitchenCode(v.Barcode) && len(v.Meal) == 1 {
			return nil
		}
		if k.Ref != "" && slices.Contains([]string{"share", "discard", "restore", "pin", "unpin", "stock", "out"}, k.Kind) && v.Servings > 0 && v.Servings <= 100000 {
			return nil
		}
	case "meal":
		if k.Kind == "" || k.Kind == "portion" && k.Ref != "" {
			return nil
		}
	case "recipe":
		if k.Kind == "" {
			return nil
		}
	}
	return platform.Bad("Check the kitchen entry and batch reference")
}

func ValidKitchenCode(code string) bool {
	if !slices.Contains([]int{8, 12, 13, 14}, len(code)) || !validGTIN.MatchString(code) {
		return false
	}
	total, factor := 0, 1
	for i := len(code) - 1; i >= 0; i-- {
		total += int(code[i]-'0') * factor
		factor = 4 - factor
	}
	return total%10 == 0
}

func ProductCodes(code string) []string {
	values := []string{code}
	if len(code) == 12 {
		values = append(values, "0"+code)
	}
	if len(code) == 13 && code[0] == '0' {
		values = append(values, code[1:])
	}
	return values
}

var KitchenRequests = make(chan struct{}, 4)

func ReadRecipe(r io.Reader) platform.Fields {
	z := html.NewTokenizer(r)
	z.SetMaxBuf(1 << 20)
	for {
		switch z.Next() {
		case html.ErrorToken:
			return nil
		case html.StartTagToken:
			token := z.Token()
			if token.Data != "script" {
				continue
			}
			for _, a := range token.Attr {
				if a.Key != "type" || !strings.EqualFold(strings.TrimSpace(strings.SplitN(a.Val, ";", 2)[0]), "application/ld+json") {
					continue
				}
				if z.Next() != html.TextToken {
					break
				}
				var v any
				if err := json.Unmarshal(z.Text(), &v); err == nil {
					if recipe := recipeGraph(v, 0); recipe != nil {
						return recipe
					}
				}
				break
			}
		}
	}
}

func recipeGraph(v any, depth int) platform.Fields {
	if depth > 8 {
		return nil
	}
	switch node := v.(type) {
	case []any:
		for _, x := range node {
			if result := recipeGraph(x, depth+1); result != nil {
				return result
			}
		}
	case map[string]any:
		if node["@type"] == "Recipe" || slices.ContainsFunc(recipeStrings(node["@type"], 0), func(s string) bool { return s == "Recipe" }) {
			ingredients := recipeStrings(node["recipeIngredient"], 0)
			if len(ingredients) == 0 || len(ingredients) > 100 {
				return nil
			}
			return platform.Fields{"name": KitchenLine(node["name"], 245), "ingredients": ingredients, "method": KitchenLine(strings.Join(recipeStrings(node["recipeInstructions"], 0), "\n"), 15000), "yield": KitchenLine(strings.Join(recipeStrings(node["recipeYield"], 0), ", "), 128)}
		}
		for _, key := range []string{"@graph", "mainEntity", "itemListElement", "item"} {
			if result := recipeGraph(node[key], depth+1); result != nil {
				return result
			}
		}
	}
	return nil
}

func KitchenLine(v any, maxLen int) string {
	s, _ := v.(string)
	s = strings.TrimSpace(s)
	if !utf8.ValidString(s) || len(s) > maxLen {
		return ""
	}
	return s
}

func recipeStrings(v any, depth int) []string {
	if depth > 8 {
		return nil
	}
	switch item := v.(type) {
	case []any:
		var result []string
		for _, x := range item {
			result = append(result, recipeStrings(x, depth+1)...)
			if len(result) > 150 {
				return nil
			}
		}
		return result
	case map[string]any:
		if item["itemListElement"] != nil {
			return recipeStrings(item["itemListElement"], depth+1)
		}
		return recipeStrings(item["text"], depth+1)
	case string:
		if s := KitchenLine(item, 1800); s != "" {
			return []string{s}
		}
	}
	return nil
}
