package service

import (
	"context"
	"encoding/json"
	"io"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	musicservice "lifeos/backend/music/service"
	"net/http"
	"slices"
	"time"
)

func KitchenBarcode(ctx context.Context, code string, remote bool) (platform.Fields, error) {
	if !healthmodel.ValidKitchenCode(code) {
		return nil, platform.Bad("Check the digits below the barcode")
	}
	idx := healthmodel.Catalog()
	for _, c := range healthmodel.ProductCodes(code) {
		if p, ok := idx.Codes["off-"+c]; ok {
			return platform.Fields{"product": p}, nil
		}
	}
	if !remote {
		return platform.Fields{"missing": true}, nil
	}
	// Only an explicit lookup sends these digits to the public catalog.
	select {
	case healthmodel.KitchenRequests <- struct{}{}:
		defer func() { <-healthmodel.KitchenRequests }()
	default:
		return nil, platform.Problem{Code: 429, Text: "Product lookup busy. Try again shortly."}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var item healthmodel.ProductRow
	err := musicservice.PodcastRead(ctx, musicmodel.PodcastOrigin{URL: "https://world.openfoodfacts.org/api/v2/product/" + code + ".json?fields=code,brands,product_name,product_name_en,product_name_ar,quantity,nutriments,packaging,ingredients_text,allergens_tags,traces_tags"}, http.Header{"User-Agent": {"LifeOS Nutrition/2.8.0"}, "Accept": {"application/json"}}, func(r *http.Response) error {
		var result struct{ Product healthmodel.ProductRow }
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&result); err != nil {
			return err
		}
		item = result.Product
		return nil
	})
	if err == nil && slices.Contains(healthmodel.ProductCodes(code), item.Code) {
		if p, ok := item.Label("Check market"); ok {
			return platform.Fields{"product": p}, nil
		}
	}
	return platform.Fields{"missing": true}, nil
}

// Import explicitly requested public recipe metadata only. Embedded markup,
// remote scripts, widgets and image URLs are never executed or rendered.
func ImportRecipe(ctx context.Context, link string) (platform.Fields, error) {
	if _, err := musicmodel.PodcastURL(link); err != nil {
		return nil, platform.Bad("Use a public HTTPS recipe link without credentials or fragments")
	}
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	var out platform.Fields
	err := musicservice.PodcastRead(ctx, musicmodel.PodcastOrigin{URL: link}, http.Header{"User-Agent": {"LifeOS Recipe Reader"}, "Accept": {"text/html"}}, func(r *http.Response) error {
		out = healthmodel.ReadRecipe(io.LimitReader(r.Body, 3<<20))
		return nil
	})
	if err != nil || len(out) == 0 {
		return nil, platform.Bad("Could not find a structured recipe. Paste the ingredients or enter them manually.")
	}
	return out, nil
}
