package model

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	dailymodel "lifeos/backend/daily/model"
	fooddata "lifeos/backend/internal/foods"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

type FoodPart struct {
	Basis           string             `json:"basis,omitempty"`
	IngredientsText string             `json:"ingredientsText,omitempty"`
	Allergens       string             `json:"allergens,omitempty"`
	Brand           string             `json:"brand,omitempty"`
	Market          string             `json:"market,omitempty"`
	Variant         string             `json:"variant,omitempty"`
	Net             float64            `json:"net,omitempty"`
	Pack            string             `json:"pack,omitempty"`
	Picture         string             `json:"picture,omitempty"`
	ML              float64            `json:"ml,omitempty"`
	Minerals        map[string]float64 `json:"minerals,omitempty"`
	ID              string             `json:"id"`
	Name            string             `json:"name"`
	Portion         string             `json:"portion"`
	Source          string             `json:"source"`
	Grams           float64            `json:"grams"`
	Kcal            float64            `json:"kcal"`
	Protein         float64            `json:"protein"`
	Fat             float64            `json:"fat"`
	Carbs           float64            `json:"carbs"`
	Search          string             `json:"-"`
}

func (v FoodPart) Valid() bool {
	if v.Basis != "" && v.Basis != "raw" && v.Basis != "cooked" && v.Basis != "packaged" {
		return false
	}
	if len(v.IngredientsText) > 2500 || len(v.Allergens) > 800 {
		return false
	}
	if len(v.Brand) > 180 || len(v.Market) > 64 || len(v.Variant) > 512 || v.Net < 0 || v.Net > 100000 || len(v.Pack) > 80 || len(v.Picture) > 64 {
		return false
	}
	for key, n := range v.Minerals {
		switch key {
		case "iron", "potassium", "calcium", "sodium", "caffeine", "sugars", "fiber":
			if n < 0 || n > 100000 {
				return false
			}
		default:
			return false
		}
	}
	return v.ML >= 0 && v.Grams >= 0 && (v.ML == 0 || v.Grams == 0) && v.Amount() > 0 && v.Amount() <= 1e5 && strings.TrimSpace(v.Name) != "" && len(v.Name) < 512 && len(v.Source) > 0 && len(v.Source) < 512 && v.Kcal >= 0 && v.Kcal <= 2000 && v.Protein >= 0 && v.Protein <= 105 && v.Carbs >= 0 && v.Carbs <= 105 && v.Fat >= 0 && v.Fat <= 105
}

var foodAliases = map[string]string{
	"167746": "ليمون", "168191": "بلح تمر مجدول", "168409": "خيار", "168420": "ملوخية molokhia mulukhiyah", "168878": "ارز رز ابيض", "168928": "مكرونة معكرونة", "169230": "ثوم", "169261": "بامية bamya", "169700": "كسكسي", "170001": "بصل", "170054": "صلصة طماطم", "170189": "طحينة", "170438": "بطاطس مسلوقة", "170457": "طماطم", "171265": "لبن حليب", "171284": "زبادي", "171413": "زيت زيتون", "171477": "فراخ دجاج صدور مشوية", "171688": "تفاح", "171705": "افوكادو", "172421": "عدس", "172455": "طعمية فلافل taameya tameya", "172816": "خبز عيش شامي", "173420": "جبنة بيضاء فيتا", "173424": "بيض مسلوق", "173753": "فول مدمس ful medames foul", "173757": "حمص", "173944": "موز", "174032": "لحم مفروم كفتة kofta", "174916": "عيش بلدي خبز baladi pita", "175177": "سمك بلطي مشوي",
}

func NormalizeFood(q string) string {
	s := strings.ToLower(q)
	s = strings.NewReplacer("أ", "ا", "إ", "ا", "آ", "ا", "ى", "ي", "ة", "ه").Replace(s)
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) || r == 'ـ' {
			return -1
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return ' '
	}, s)
}

var Foods = sync.OnceValue(func() []FoodPart {
	zip, e := gzip.NewReader(bytes.NewReader(fooddata.SR2018))
	if e != nil {
		return nil
	}
	defer zip.Close()
	var table []FoodPart
	if json.NewDecoder(zip).Decode(&table) != nil {
		return nil
	}
	byID := map[string]FoodPart{}
	for i, row := range table {
		if row.Grams <= 0 {
			row.Grams = 100
			row.Portion = "100 g"
		}
		row.Source = "USDA SR Legacy · " + row.ID
		if alias := foodAliases[row.ID]; alias != "" {
			row.Name = strings.Split(alias, " ")[0] + " · " + row.Name
		}
		row.Search = NormalizeFood(row.Name + " " + foodAliases[row.ID] + " " + row.ID)
		switch row.ID {
		case "174852", "175099":
			row.Search += " pepsi بيبسي ببسي coke cola كولا كوكا soda soft drink"
			row.Name = "Cola · regular"
			if row.ID == "175099" {
				row.Search += " zero diet max light sugar free زيرو دايت ماكس"
				row.Name = "Cola · low calorie"
			}
			row.Portion = "1 small can (estimate)"
			row.Grams, row.ML = 0, 330
			row.Source = "Generic estimate · USDA SR Legacy · " + row.ID
		}
		table[i] = row
		byID[row.ID] = row
	}
	// Sample serving compositions in grams of cooked ingredients. Store the
	// weights alongside the estimate so the recipe can be inspected and edited.
	for _, recipe := range egyptianSamples {
		f := FoodPart{ID: recipe.ID, Name: recipe.Name, Portion: "1 sample serving", Source: "Recipe estimate · USDA SR Legacy", Search: NormalizeFood(recipe.Name)}
		for id, amount := range recipe.Grams {
			p := byID[id]
			f.Grams += amount
			f.Kcal += p.Kcal * amount
			f.Carbs += p.Carbs * amount
			f.Fat += p.Fat * amount
			f.Protein += p.Protein * amount
		}
		f.Kcal /= f.Grams
		f.Carbs /= f.Grams
		f.Fat /= f.Grams
		f.Protein /= f.Grams
		table = append(table, f)
	}
	return table
})

var egyptianSamples = []struct {
	ID, Name string
	Grams    map[string]float64
}{
	{"eg-koshari", "كشري · Koshari / Koshary", map[string]float64{"168878": 95, "168928": 65, "172421": 65, "173757": 30, "170054": 50, "170001": 16, "171413": 9}},
	{"eg-ful", "فول بالزيت · Ful medames", map[string]float64{"173753": 170, "171413": 8, "167746": 10, "169230": 2}},
	{"eg-salad", "سلطة بلدي · Egyptian baladi salad", map[string]float64{"170457": 85, "168409": 78, "170001": 15, "167746": 13, "171413": 4}},
	{"eg-molokhia", "ملوخية بالأرز · Molokhia with rice", map[string]float64{"168420": 125, "169230": 3, "171413": 6, "168878": 100}},
	{"eg-bamya", "بامية بالصلصة · Bamya in tomato sauce", map[string]float64{"169261": 130, "170054": 80, "170001": 20, "171413": 5}},
	{"eg-taameya", "ساندوتش طعمية · Taameya sandwich", map[string]float64{"172455": 65, "174916": 62, "170457": 20, "168409": 20, "170189": 12}},
}

func Ingredients(id string) []FoodPart {
	out := []FoodPart{}
	for _, v := range egyptianSamples {
		if v.ID != id {
			continue
		}
		for _, f := range Foods() {
			if grams, ok := v.Grams[f.ID]; ok {
				f.Grams = grams
				f.Portion = "Sample recipe"
				out = append(out, f)
			}
		}
	}
	return out
}

func FindFoods(query string) []FoodPart {
	terms := strings.Fields(NormalizeFood(query))
	if len(terms) > 12 || len(query) > 200 {
		return []FoodPart{}
	}
	type hit struct {
		v    FoodPart
		rank int
	}
	list := []hit{}
	idx := Catalog()
	if exact, ok := idx.Codes["off-"+strings.TrimSpace(query)]; ok {
		return []FoodPart{exact}
	}
	for _, f := range idx.candidates(terms) {
		branded := strings.HasPrefix(f.ID, "off-") || strings.HasPrefix(f.ID, "label-")
		if len(terms) == 0 && branded {
			continue
		}
		known := foodAliases[f.ID] != "" || strings.HasPrefix(f.ID, "eg-")
		if !known && len(terms) == 0 {
			continue
		}
		score := 0
		for _, q := range terms {
			if !strings.Contains(f.Search, q) {
				score = -100
				break
			}
			if strings.HasPrefix(f.Search, q) {
				score += 3
			}
			if strings.Contains(" "+f.Search+" ", " "+q+" ") {
				score += 2
			}
		}
		if score < 0 {
			continue
		}
		if branded {
			score += 8
			if strings.HasSuffix(f.Portion, "Egypt") {
				score += 4
			}
		}
		if strings.HasPrefix(f.ID, "label-") {
			score += 3
		}
		if known {
			score += 2
		}
		if strings.HasPrefix(f.ID, "eg-") {
			score += 4
		}
		list = append(list, hit{f, score})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].rank > list[j].rank })
	out := []FoodPart{}
	for _, x := range list[:min(30, len(list))] {
		out = append(out, x.v)
	}
	return out
}

var MealScanSlot = make(chan struct{}, 1)

func ReadMealLabel(ctx context.Context, picture image.Image, data []byte) []FoodPart {
	text := ScanLabelText(ctx, picture, data)
	words := strings.Fields(NormalizeFood(text))
	if slices.Contains(words, "pepsi") || slices.Contains(words, "بيبسي") || slices.Contains(words, "ببسي") {
		if options := packageMatches("pepsi", words); len(options) > 0 {
			return options
		}
	}
	return LabelFoods(text)
}

func ScanLabelText(ctx context.Context, picture image.Image, data []byte) string {
	if max(picture.Bounds().Dx(), picture.Bounds().Dy()) > 1536 {
		var dst bytes.Buffer
		if jpeg.Encode(&dst, dailymodel.ResizeMeal(picture, 1440), &jpeg.Options{Quality: 85}) != nil {
			return ""
		}
		data = dst.Bytes()
	}
	cmd := exec.CommandContext(ctx, "tesseract", "stdin", "stdout", "-l", "eng+ara", "--psm", "11")
	cmd.Stdin = bytes.NewReader(data)
	raw, _ := cmd.Output()
	return string(raw)
}

var drinkSize = regexp.MustCompile(`(?:^|[^0-9])([1-9][0-9]{1,3})\s*(ml|cl|مل|ملل|ملي)(?:[^a-z]|$)`)

func LabelFoods(raw string) []FoodPart {
	raw = strings.Map(func(r rune) rune {
		switch {
		case r >= '٠' && r <= '٩':
			return '0' + r - '٠'
		case r >= '۰' && r <= '۹':
			return '0' + r - '۰'
		}
		return r
	}, raw)
	clean := NormalizeFood(raw)
	words := strings.Fields(clean)
	if branded := brandFromLabel(words); len(branded) > 0 {
		return branded
	}
	if slices.Contains(words, "pepsi") || slices.Contains(words, "بيبسي") || slices.Contains(words, "ببسي") || slices.Contains(words, "كولا") || slices.Contains(words, "cola") || slices.Contains(words, "coke") {
		// An unreadable label does not establish sugar content. Offer
		// alternatives to review, never combine these as one meal.
		low := false
		for _, w := range words {
			if slices.Contains([]string{"zero", "max", "light", "diet", "زيرو", "دايت", "ماكس"}, w) {
				low = true
			}
		}
		ml := 0
		if m := drinkSize.FindStringSubmatch(strings.ToLower(raw)); len(m) > 0 {
			ml, _ = strconv.Atoi(m[1])
			if m[2] == "cl" {
				ml *= 10
			}
		}
		var choices []FoodPart
		for _, p := range Foods() {
			if p.ID != "174852" && p.ID != "175099" {
				continue
			}
			if ml >= 100 && ml <= 3000 {
				p.ML = float64(ml)
				p.Portion = strconv.Itoa(ml) + " ml · estimated serving"
			}
			choices = append(choices, p)
		}
		sort.SliceStable(choices, func(i, j int) bool { return (choices[i].ID == "175099") == low && (choices[j].ID == "175099") != low })
		return choices
	}
	candidates := []FoodPart{}
	included := map[string]bool{}
	for _, word := range words[:min(24, len(words))] {
		if len([]rune(word)) < 3 {
			continue
		}
		choices := FindFoods(word)
		if len(choices) > 0 && !included[choices[0].ID] {
			f := choices[0]
			included[f.ID] = true
			candidates = append(candidates, f)
		}
		if len(candidates) >= 6 {
			break
		}
	}
	return candidates
}
