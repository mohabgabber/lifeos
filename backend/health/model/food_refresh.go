package model

import (
	"context"
	"encoding/json"
	"io"
	"lifeos/backend/internal/platform"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Background requests use a fixed regional schedule. Only a separate explicit product lookup
// can send a barcode to the catalog. Photos and personal searches stay private.
type labelSet struct {
	rows  []FoodPart
	grams map[string][]int
	Codes map[string]FoodPart `json:"-"`
}

var MissedBarcodes atomic.Uint64

var LiveCatalog atomic.Pointer[labelSet]

var validGTIN = regexp.MustCompile("^[0-9]{8,14}$")

var netQuantity = regexp.MustCompile("(?i)^\\s*([0-9]+(?:[.,][0-9]+)?)\\s*(ml|g|kg|cl|l)\\s*$")

type ProductRow struct {
	Ingredients            string   `json:"ingredients_text"`
	Allergens              []string `json:"allergens_tags"`
	Traces                 []string `json:"traces_tags"`
	Image                  string   `json:"image_front_thumb_url"`
	Pack                   string   `json:"packaging"`
	Code, Brands, Quantity string
	Name                   string         `json:"product_name"`
	English                string         `json:"product_name_en"`
	Arabic                 string         `json:"product_name_ar"`
	Nutrition              map[string]any `json:"nutriments"`
}

func (r ProductRow) Label(region string) (FoodPart, bool) {
	p := FoodPart{}
	m := netQuantity.FindStringSubmatch(r.Quantity)
	if !validGTIN.MatchString(r.Code) || m == nil {
		return p, false
	}
	qty, _ := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
	qty *= map[string]float64{"kg": 1000, "l": 1000, "cl": 10, "g": 1, "ml": 1}[strings.ToLower(m[2])]
	if qty <= 0 || qty > 20000 {
		return p, false
	}
	name := strings.TrimSpace(r.English)
	if name == "" {
		name = strings.TrimSpace(r.Name)
	}
	if name == "" {
		name = strings.TrimSpace(r.Arabic)
	}
	if name == "" {
		return p, false
	}
	brand := strings.TrimSpace(strings.SplitN(r.Brands, ",", 2)[0])
	if brand != "" && !strings.Contains(strings.ToLower(name), strings.ToLower(brand)) {
		name = brand + " " + name
	}
	p.Name = name
	p.Variant = strings.TrimSpace(strings.TrimPrefix(name, brand))
	p.Brand, p.Market, p.Net = brand, region, qty
	if tags := strings.Join(append(r.Allergens, r.Traces...), ", "); len(tags) <= 800 {
		p.Allergens = tags
		if len(r.Ingredients) <= 2500 {
			p.IngredientsText = strings.TrimSpace(r.Ingredients)
		}
	}
	if len(r.Pack) <= 80 {
		p.Pack = r.Pack
	}
	if productArtURL.MatchString(r.Image) {
		p.Picture = platform.Digest(r.Image)
	}
	p.ID = "off-" + r.Code
	p.Source = "Open Food Facts · ODbL · " + r.Code
	p.Portion = strings.TrimSpace(r.Quantity) + " · " + region
	if strings.HasSuffix(strings.ToLower(m[2]), "l") {
		p.ML = qty
	} else {
		p.Grams = qty
	}
	for k, dest := range map[string]*float64{"energy-kcal": &p.Kcal, "proteins": &p.Protein, "carbohydrates": &p.Carbs, "fat": &p.Fat} {
		value, ok := r.Nutrition[k+"_100g"].(float64)
		if !ok {
			return p, false
		}
		*dest = value
	}
	if !p.Valid() || len(p.Portion) > 90 || p.Kcal > 950 || p.Protein+p.Carbs+p.Fat > 105 || math.Abs(p.Kcal-(p.Protein+p.Carbs)*4-p.Fat*9) > math.Max(25, p.Kcal*.35) {
		return p, false
	}
	for k, factor := range map[string]float64{"sodium": 1000, "iron": 1000, "calcium": 1000, "potassium": 1000, "caffeine": 1000, "sugars": 1, "fiber": 1} {
		if n, ok := r.Nutrition[k+"_100g"].(float64); ok && n >= 0 && n <= 100 {
			if p.Minerals == nil {
				p.Minerals = map[string]float64{}
			}
			p.Minerals[k] = n * factor
		}
	}
	p.Search = NormalizeFood(strings.Join([]string{name, r.Arabic, r.Name, p.ID, p.Portion}, " "))
	if len(p.Search) > 1800 {
		return p, false
	}
	if strings.Contains(p.Search, "monster") {
		p.Search += " مونستر"
	}
	if strings.Contains(p.Search, "doritos") {
		p.Search += " دوريتوس دوريتوز"
	}
	return p, true
}

func MergeLabels(remote []FoodPart) *labelSet {
	codes := map[string]FoodPart{}
	for _, p := range PackagedFoods() {
		codes[p.ID] = p
	}
	for _, p := range remote {
		if p.Valid() {
			codes[p.ID] = p
		}
	}
	sorted := make([]FoodPart, 0, len(codes))
	for _, v := range codes {
		sorted = append(sorted, v)
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	rows := append(sorted, Foods()...)
	idx := &labelSet{rows: rows, Codes: codes, grams: map[string][]int{}}
	for i := range rows {
		p := &rows[i]
		if strings.Contains(p.Search, "pepsi") {
			p.Search += " بيبسي ببسي"
		}
		r := []rune(p.Search)
		for j := 2; j < len(r); j++ {
			key := string(r[j-2 : j+1])
			ids := idx.grams[key]
			if len(ids) == 0 || ids[len(ids)-1] != i {
				idx.grams[key] = append(ids, i)
			}
		}
	}
	return idx
}

func (idx *labelSet) candidates(terms []string) []FoodPart {
	var ids []int
	for _, term := range terms {
		r := []rune(term)
		for j := 2; j < len(r); j++ {
			postings := idx.grams[string(r[j-2:j+1])]
			if len(postings) == 0 {
				return nil
			}
			if ids == nil || len(postings) < len(ids) {
				ids = postings
			}
		}
	}
	if ids == nil {
		return idx.rows
	}
	out := make([]FoodPart, 0, len(ids))
	for _, i := range ids {
		out = append(out, idx.rows[i])
	}
	return out
}

func Catalog() *labelSet {
	if current := LiveCatalog.Load(); current != nil {
		return current
	}
	fresh := MergeLabels(nil)
	LiveCatalog.CompareAndSwap(nil, fresh)
	return LiveCatalog.Load()
}

func FoodWorker(s *platform.Server, ctx context.Context) {
	// The durable table contains public product information only.
	syncCatalog := func() {
		rows, err := s.Db.QueryContext(ctx, "SELECT item, search FROM food_label_catalog ORDER BY checked DESC,code LIMIT 15000")
		if err != nil {
			return
		}
		defer rows.Close()
		var result []FoodPart
		for rows.Next() {
			var data []byte
			var search string
			var row FoodPart
			if rows.Scan(&data, &search) != nil {
				return
			}
			if json.Unmarshal(data, &row) == nil {
				row.Search = search
				result = append(result, row)
			}
		}
		if rows.Err() == nil {
			LiveCatalog.Store(MergeLabels(result))
		}
	}
	syncCatalog()
	client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	timer := time.NewTimer(90 * time.Second)
	defer timer.Stop()
	// Resume the catalogue rotation after a restart instead of repeatedly
	// fetching the same first page and leaving less common labels stale.
	page := int(time.Now().Unix()/1200) % 1200
	regions := []string{"Egypt", "Saudi Arabia", "Egypt", "United Arab Emirates", "Kuwait", "Jordan", "Egypt", "Qatar", "Oman", "Lebanon", "Egypt", "Bahrain"}
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		region := regions[page%len(regions)]
		q := url.Values{}
		q.Set("countries_tags", "en:"+strings.ReplaceAll(strings.ToLower(region), " ", "-"))
		q.Set("fields", "code,brands,product_name,product_name_ar,product_name_en,quantity,nutriments,image_front_thumb_url,packaging,ingredients_text,allergens_tags,traces_tags")
		q.Set("page_size", "50")
		number := page/len(regions)%40 + 1
		if region == "Egypt" {
			number = (number-1+((page%len(regions))/3)*10)%40 + 1
		}
		q.Set("page", strconv.Itoa(number))
		q.Set("sort_by", "unique_scans_n")
		req, _ := http.NewRequestWithContext(ctx, "GET", "https://world.openfoodfacts.org/api/v2/search?"+q.Encode(), nil)
		req.Header.Set("User-Agent", "LifeOS/2.8.0")
		resp, err := client.Do(req)
		page++
		if err != nil {
			timer.Reset(time.Hour)
			continue
		}
		var batch struct{ Products []ProductRow }
		err = json.NewDecoder(io.LimitReader(resp.Body, 10<<20)).Decode(&batch)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 || len(batch.Products) > 50 {
			timer.Reset(time.Hour)
			continue
		}
		tx, err := s.Db.BeginTx(ctx, nil)
		if err == nil {
			for _, row := range batch.Products {
				if p, ok := row.Label(region); ok {
					data, _ := json.Marshal(p)
					_, err = tx.ExecContext(ctx, `INSERT INTO food_label_catalog(code,item,search) VALUES($1,$2,$3)
 ON CONFLICT(code) DO UPDATE SET item=excluded.item,search=excluded.search,checked=now()
 WHERE food_label_catalog.item->>'portion' NOT LIKE '%Egypt' OR excluded.item->>'portion' LIKE '%Egypt'`, p.ID, string(data), p.Search)
					if err != nil {
						break
					}
				}
			}
			if err == nil {
				_, err = tx.ExecContext(ctx, "DELETE FROM food_label_catalog WHERE code IN (SELECT code FROM food_label_catalog ORDER BY checked DESC,code OFFSET 15000)")
			}
			if err != nil {
				_ = tx.Rollback()
			} else if tx.Commit() == nil {
				syncCatalog()
				refreshProductArt(s, ctx, &client, batch.Products)
			}
		}
		timer.Reset(20 * time.Minute)
	}
}

func LabelExtract(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	// Public derivative available under the original database licence.
	var list []FoodPart
	for _, p := range Catalog().rows {
		if strings.HasPrefix(p.ID, "off-") {
			list = append(list, p)
		}
	}
	w.Header().Set("Cache-Control", "public,max-age=86400")
	return platform.Fields{"source": "Open Food Facts", "license": "https://opendatacommons.org/licenses/odbl/1-0/", "products": list}, nil
}
