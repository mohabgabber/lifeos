package activity

import (
	"encoding/json"
	academymodel "lifeos/backend/academy/model"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"strings"
	"unicode"
)

// Decorate only the search results that have passed the owning app's gate.
// Load progress in one bounded query rather than opening a player per match.
func SpotlightDetails(a platform.AppRequest, hits []platform.Fields) error {
	ids := []string{}
	targets := map[string]platform.Fields{}
	for _, h := range hits {
		if h["app"] != a.App {
			continue
		}
		id, _ := h["id"].(string)
		if id == "" {
			continue
		}
		ids = append(ids, id)
		targets[id] = h
	}
	if len(ids) == 0 {
		return nil
	}
	rs, err := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.kind='progress' AND i.parent=ANY($3) ORDER BY i.changed LIMIT 100", a.App, a.ID, ids)
	if err != nil {
		return err
	}
	defer rs.Close()
	for rs.Next() {
		item, err := a.ReadItem(rs)
		if err != nil {
			return err
		}
		h := targets[item.Parent]
		if h == nil {
			continue
		}
		if a.App == "music" {
			var p musicmodel.MusicPosition
			if json.Unmarshal(item.Data, &p) == nil && p.Position > 0 && !p.Played {
				h["position"] = p.Position
				h["unfinished"] = true
			}
		} else {
			var p academymodel.LearnProgress
			if json.Unmarshal(item.Data, &p) == nil {
				n := 0
				for _, done := range p.Done {
					if done {
						n++
					}
				}
				h["learned"] = n
				if total, ok := h["lessonCount"].(int); ok {
					h["unfinished"] = n > 0 && n < total
				}
			}
		}
	}
	if err = rs.Err(); err != nil || a.App != "music" {
		return err
	}
	images, err := a.Tx.QueryContext(a.Ctx, "SELECT item,id FROM lifeos_file WHERE app=$1 AND owner=$2 AND item=ANY($3) AND slot='art' AND checksum<>''", a.App, a.ID, ids)
	if err != nil {
		return err
	}
	defer images.Close()
	for images.Next() {
		var id, art string
		if err = images.Scan(&id, &art); err != nil {
			return err
		}
		if h := targets[id]; h != nil {
			h["art"] = art
		}
	}
	return images.Err()
}

func SpotlightTerms(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch r {
		case 'أ', 'إ', 'آ':
			return 'ا'
		case 'ة':
			return 'ه'
		case 'ى':
			return 'ي'
		case 'ـ':
			return -1
		}
		if r >= '٠' && r <= '٩' {
			return '0' + r - '٠'
		}
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		if unicode.IsDigit(r) || unicode.IsLetter(r) {
			return unicode.ToLower(r)
		}
		return ' '
	}, s)), " ")
}

// Bounded single-edit match for long title tokens only. Exact IDs and
// numeric strings never use fuzzy matching.
func nearTitle(a, b string) bool {
	x, y := []rune(a), []rune(b)
	if len(x) < 5 || len(x) > 48 || len(y) < len(x)-1 || len(y) > len(x)+1 {
		return false
	}
	for _, r := range x {
		if unicode.IsDigit(r) {
			return false
		}
	}
	if len(x) > len(y) {
		x, y = y, x
	}
	i := 0
	for i < len(x) && x[i] == y[i] {
		i++
	}
	if i == len(x) {
		return true
	}
	if len(x) < len(y) {
		return string(x[i:]) == string(y[i+1:])
	}
	if string(x[i+1:]) == string(y[i+1:]) {
		return true
	}
	return i+1 < len(x) && x[i+1] == y[i] && x[i] == y[i+1] && string(x[i+2:]) == string(y[i+2:])
}

func TitleMatches(title, term string) bool {
	if term == "" {
		return false
	}
	text := SpotlightTerms(title)
	if strings.Contains(text, term) {
		return true
	}
	words := strings.Fields(text)
	for _, q := range strings.Fields(term) {
		if strings.Contains(text, q) {
			continue
		}
		found := false
		for _, w := range words {
			if nearTitle(q, w) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
