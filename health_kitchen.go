package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// A batch and a serving each retain the original ingredient list. The balance
// is derived from surviving diary entries and inventory adjustments so an
// offline retry, edit or deletion never needs a second write to update stock.
type kitchenInfo struct {
	Kind    string  `json:"kind,omitempty"`
	Ref     string  `json:"ref,omitempty"`
	Cooked  float64 `json:"cooked,omitempty"`
	Minutes float64 `json:"minutes,omitempty"`
	Link    string  `json:"link,omitempty"`
	Method  string  `json:"method,omitempty"`
}

func validateKitchen(v *healthEntry) error {
	k := v.Kitchen
	if k == nil {
		if v.Type == "pantry" {
			return bad("Choose a pantry action")
		}
		return nil
	}
	if k.Cooked < 0 || k.Cooked > 1e6 || k.Minutes < 0 || k.Minutes > 10080 || len(k.Ref) > 160 || len(k.Method) > 16000 || len(k.Link) > 4096 {
		return bad("Check the cooked yield, preparation time and directions")
	}
	if k.Link != "" {
		if _, err := podcastURL(k.Link); err != nil {
			return bad("Use a public HTTPS recipe address")
		}
	}
	switch v.Type {
	case "pantry":
		if k.Kind == "batch" {
			return nil
		}
		if k.Kind == "product" && validKitchenCode(v.Barcode) && len(v.Meal) == 1 {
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
	return bad("Check the kitchen entry and batch reference")
}

func validKitchenCode(code string) bool {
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

func productCodes(code string) []string {
	values := []string{code}
	if len(code) == 12 {
		values = append(values, "0"+code)
	}
	if len(code) == 13 && code[0] == '0' {
		values = append(values, code[1:])
	}
	return values
}

var kitchenRequests = make(chan struct{}, 4)

func kitchenBarcode(ctx context.Context, code string, remote bool) (fields, error) {
	if !validKitchenCode(code) {
		return nil, bad("Check the digits below the barcode")
	}
	idx := catalog()
	for _, c := range productCodes(code) {
		if p, ok := idx.codes["off-"+c]; ok {
			return fields{"product": p}, nil
		}
	}
	if !remote {
		return fields{"missing": true}, nil
	}
	// Only an explicit lookup sends these digits to the public catalog.
	select {
	case kitchenRequests <- struct{}{}:
		defer func() { <-kitchenRequests }()
	default:
		return nil, problem{429, "Product lookup busy. Try again shortly."}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var item productRow
	err := podcastRead(ctx, podcastOrigin{URL: "https://world.openfoodfacts.org/api/v2/product/" + code + ".json?fields=code,brands,product_name,product_name_en,product_name_ar,quantity,nutriments,packaging,ingredients_text,allergens_tags,traces_tags"}, http.Header{"User-Agent": {"LifeOS Nutrition/2.8.0"}, "Accept": {"application/json"}}, func(r *http.Response) error {
		var result struct{ Product productRow }
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&result); err != nil {
			return err
		}
		item = result.Product
		return nil
	})
	if err == nil && slices.Contains(productCodes(code), item.Code) {
		if p, ok := item.label("Check market"); ok {
			return fields{"product": p}, nil
		}
	}
	return fields{"missing": true}, nil
}

// Import explicitly requested public recipe metadata only. Embedded markup,
// remote scripts, widgets and image URLs are never executed or rendered.
func importRecipe(ctx context.Context, link string) (fields, error) {
	if _, err := podcastURL(link); err != nil {
		return nil, bad("Use a public HTTPS recipe link without credentials or fragments")
	}
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	var out fields
	err := podcastRead(ctx, podcastOrigin{URL: link}, http.Header{"User-Agent": {"LifeOS Recipe Reader"}, "Accept": {"text/html"}}, func(r *http.Response) error {
		out = readRecipe(io.LimitReader(r.Body, 3<<20))
		return nil
	})
	if err != nil || len(out) == 0 {
		return nil, bad("Could not find a structured recipe. Paste the ingredients or enter them manually.")
	}
	return out, nil
}

func readRecipe(r io.Reader) fields {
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

func recipeGraph(v any, depth int) fields {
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
			return fields{"name": kitchenLine(node["name"], 245), "ingredients": ingredients, "method": kitchenLine(strings.Join(recipeStrings(node["recipeInstructions"], 0), "\n"), 15000), "yield": kitchenLine(strings.Join(recipeStrings(node["recipeYield"], 0), ", "), 128)}
		}
		for _, key := range []string{"@graph", "mainEntity", "itemListElement", "item"} {
			if result := recipeGraph(node[key], depth+1); result != nil {
				return result
			}
		}
	}
	return nil
}

func kitchenLine(v any, maxLen int) string {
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
		if s := kitchenLine(item, 1800); s != "" {
			return []string{s}
		}
	}
	return nil
}
