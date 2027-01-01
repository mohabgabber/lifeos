package research

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"golang.org/x/text/unicode/norm"
	"lifeos/backend/internal/platform"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

func ResearchNormalize(s string) string {
	var b strings.Builder
	space := false
	for _, c := range norm.NFKD.String(strings.ToLower(s)) {
		if unicode.Is(unicode.Mn, c) || c == 'ـ' {
			continue
		}
		switch c {
		case 'ى', 'ی', 'ئ':
			c = 'ي'
		case 'ک':
			c = 'ك'
		case 'ؤ':
			c = 'و'
		case 'أ', 'آ', 'إ', 'ٱ':
			c = 'ا'
		}
		if c >= '٠' && c <= '٩' {
			c = '0' + c - '٠'
		}
		if !unicode.IsLetter(c) && !unicode.IsNumber(c) {
			space = b.Len() > 0
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(c)
	}
	return b.String()
}

func researchTokens(a platform.AppRequest) (func(string) string, error) {
	key, e := platform.SecurityKey("apps/research/" + a.ID + "/lexemes")
	if e != nil {
		return nil, e
	}
	h := hmac.New(sha256.New, key)
	return func(s string) string {
		h.Reset()
		h.Write([]byte(s))
		return "t" + hex.EncodeToString(h.Sum(nil)[:14])
	}, nil
}

type researchProjection struct {
	Paper ResearchPaper `json:"paper"`
	Text  string        `json:"text"`
}

func researchProject(p *ResearchPaper) string {
	d := p.Doc
	s := d.Analysis
	parts := []string{d.Title, d.Publication, d.Language, d.DOI, fmt.Sprint(d.Year), d.Type, strings.Join(d.Topics, " "), s.Method, s.Overview, s.Technical, s.Results, s.Critique, s.Sample, s.Assumptions, s.Dates, s.Questions, s.Limitations, s.Replication, s.Intervention, s.Measures}
	for _, v := range p.Authors {
		parts = append(parts, v.Name, v.Affiliation, v.Identifier)
	}
	for _, v := range p.Passages {
		parts = append(parts, v.Section, v.Text)
	}
	for _, v := range p.Terms {
		parts = append(parts, v.Name, v.Simple, v.Technical, strings.Join(v.Aliases, "\n"))
	}
	for _, v := range p.Claims {
		parts = append(parts, v.Text, v.Rationale)
	}
	for _, v := range p.References {
		parts = append(parts, v.Citation, v.DOI)
	}
	for _, v := range p.Exhibits {
		parts = append(parts, v.Title, v.Text, v.LaTeX, v.Variables, v.Units)
	}
	for i, v := range parts {
		parts[i] = ResearchNormalize(v)
	}
	return " " + strings.Join(parts, " \n ") + " "
}

func researchStem(s string) string {
	if utf8.RuneCountInString(s) < 3 {
		return ""
	}
	return "prefix/" + string([]rune(s)[:3])
}

func researchIndex(a platform.AppRequest, batch string, b *researchBundle) error {
	key, e := researchTokens(a)
	if e != nil {
		return e
	}
	if _, e = a.Tx.ExecContext(a.Ctx, "DELETE FROM research_index WHERE owner=$1 AND batch=$2", a.ID, batch); e != nil {
		return e
	}
	save := func(id string, v any, words []string) error {
		raw, e := json.Marshal(v)
		if e != nil {
			return e
		}
		enc, e := platform.AppSeal(a.App, a.ID, "search/"+batch+"/"+id, raw, true)
		if e != nil {
			return e
		}
		_, e = a.Tx.ExecContext(a.Ctx, `INSERT INTO research_index(owner,batch,item,terms,payload)
   VALUES($1,$2,$3,array_to_tsvector($4::text[]),$5)`, a.ID, batch, id, words, enc)
		return e
	}
	aliases := map[string][]string{}
	count, total := 0, 0
	for _, r := range b.Rows {
		if r.Exclude != "" {
			continue
		}
		count++
		p := b.papers[r.ID]
		projection := researchProject(p)
		words := map[string]bool{}
		for w := range strings.FieldsSeq(projection) {
			words[w] = true
			if prefix := researchStem(w); prefix != "" {
				words[prefix] = true
			}
		}
		total += len(words)
		if len(words) > 23500 || total > 850000 {
			return platform.Bad("Split this collection into smaller batches or shorter documents")
		}
		hashes := make([]string, 0, len(words))
		for w := range words {
			hashes = append(hashes, key(w))
		}
		for _, t := range p.Terms {
			if aliases[t.ID] == nil {
				for _, name := range append([]string{t.Name}, t.Aliases...) {
					if value := ResearchNormalize(name); value != "" {
						aliases[t.ID] = append(aliases[t.ID], value)
					}
				}
			}
		}
		if e = save(platform.Digest(batch+"/"+r.ID), researchProjection{*p, projection}, hashes); e != nil {
			return e
		}
	}
	if count == 0 {
		return platform.Bad("No valid papers to publish")
	}
	if e = save("aliases", aliases, []string{}); e != nil {
		return e
	}
	var rows int
	if e = a.Tx.QueryRowContext(a.Ctx, "SELECT count(*) FROM research_index WHERE owner=$1 AND batch=$2", a.ID, batch).Scan(&rows); e != nil {
		return e
	}
	if rows != count+1 {
		return platform.Bad("Index verification failed")
	}
	return nil
}

func researchIndexed(a platform.AppRequest, batch, id string, v any) error {
	var sealed []byte
	if e := a.Tx.QueryRowContext(a.Ctx, "SELECT payload FROM research_index WHERE owner=$1 AND batch=$2 AND item=$3", a.ID, batch, id).Scan(&sealed); e != nil {
		return e
	}
	data, e := platform.AppSeal(a.App, a.ID, "search/"+batch+"/"+id, sealed, false)
	if e != nil {
		return e
	}
	return json.Unmarshal(data, v)
}

func ResearchPaperFor(a platform.AppRequest, batch, id string) (ResearchPaper, error) {
	var x researchProjection
	e := researchIndexed(a, batch, platform.Digest(batch+"/"+id), &x)
	return x.Paper, e
}

type researchMatch struct {
	value           string
	prefix, exclude bool
}

var researchQueryPart = regexp.MustCompile(`-?"[^"]+"|\S+`)

func ResearchParse(s string) ([]researchMatch, error) {
	if len(s) > 320 {
		return nil, platform.Bad("Shorten the query")
	}
	var v []researchMatch
	for _, part := range researchQueryPart.FindAllString(s, -1) {
		t := researchMatch{ResearchNormalize(part), strings.HasSuffix(part, "*"), strings.HasPrefix(part, "-")}
		if t.value == "" {
			continue
		}
		if t.prefix && utf8.RuneCountInString(strings.Fields(t.value)[0]) < 3 {
			return nil, platform.Bad("Type at least three characters before *")
		}
		v = append(v, t)
	}
	if len(v) > 16 || len(s) > 0 && len(v) == 0 {
		return nil, platform.Bad("Enter up to sixteen search terms")
	}
	return v, nil
}

func researchNear(a, b string) bool {
	if a == b {
		return true
	}
	if len(a) > 150 || len(b) > 150 {
		return false
	}
	x, y := []rune(a), []rune(b)
	if len(x) > len(y) {
		x, y = y, x
	}
	if len(x) < 4 || len(y)-len(x) > 1 {
		return false
	}
	for i := 0; i < len(x); i++ {
		if x[i] != y[i] {
			if len(x) != len(y) {
				return slices.Equal(x[i:], y[i+1:])
			}
			return slices.Equal(x[i+1:], y[i+1:]) || i+1 < len(x) && x[i] == y[i+1] && x[i+1] == y[i] && slices.Equal(x[i+2:], y[i+2:])
		}
	}
	return true
}

func (m researchMatch) found(text string) bool {
	end := " "
	if m.prefix {
		end = ""
	}
	return strings.Contains(text, " "+m.value+end)
}

func researchFilter(p ResearchPaper, q ResearchQuery) bool {
	d := p.Doc
	if q.Year > 0 && q.Year != d.Year {
		return false
	}
	author := ""
	for _, a := range p.Authors {
		author += " " + a.Name
	}
	for _, v := range [][2]string{{q.Author, author}, {q.Publication, d.Publication}, {q.Title, d.Title}, {q.DOI, d.DOI}, {q.Topic, strings.Join(d.Topics, " ")}, {q.Method, d.Analysis.Method}, {q.Type, d.Type}} {
		if v[0] != "" && !strings.Contains(ResearchNormalize(v[1]), ResearchNormalize(v[0])) {
			return false
		}
	}
	return q.Status == "" || slices.ContainsFunc(p.Claims, func(c ResearchClaim) bool { return c.Status == q.Status })
}

type ResearchHit struct {
	Runs        []string `json:"runs,omitempty"`
	Batch       string   `json:"batch"`
	Package     string   `json:"package_id"`
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	By          string   `json:"by"`
	Year        int      `json:"year"`
	Publication string   `json:"publication"`
	DOI         string   `json:"doi"`
	Method      string   `json:"method"`
	Topics      []string `json:"topics"`
	Page        int      `json:"page"`
	Anchor      string   `json:"anchor"`
	Snippet     string   `json:"snippet"`
	Status      []string `json:"status"`
	Terms       []string `json:"terms"`
	Score       int      `json:"score"`
}

func ResearchClip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

func researchResult(p ResearchPaper, batch, pkg string, matches []researchMatch) ResearchHit {
	d := p.Doc
	v := ResearchHit{Batch: batch, Package: pkg, ID: d.ID, Title: d.Title, Publication: ResearchClip(d.Publication, 200), Year: d.Year, DOI: d.DOI, Method: ResearchClip(d.Analysis.Method, 180), Topics: d.Topics, Status: []string{}, Terms: []string{}}
	var names []string
	for _, x := range p.Authors {
		names = append(names, x.Name)
	}
	v.By = ResearchClip(strings.Join(names, ", "), 320)
	for _, c := range p.Claims {
		if !slices.Contains(v.Status, c.Status) {
			v.Status = append(v.Status, c.Status)
		}
	}
	for _, t := range p.Terms {
		if len(v.Terms) < 10 {
			v.Terms = append(v.Terms, t.Name)
		}
	}
	for _, x := range p.Passages {
		if v.Page == 0 {
			v.Page = x.Page
			v.Anchor = x.ID
			v.Snippet = ResearchClip(x.Text, 280)
		}
		if len(matches) == 0 {
			break
		}
		text := " " + ResearchNormalize(x.Text) + " "
		for _, m := range matches {
			if m.exclude || !m.found(text) {
				continue
			}
			if v.Score == 0 {
				v.Anchor = x.ID
				v.Page = x.Page
				v.Snippet, v.Runs = ResearchExcerpt(x.Text, matches)
			}
			v.Score++
		}
	}
	for _, m := range matches {
		if !m.exclude && m.found(" "+ResearchNormalize(d.Title)+" ") {
			v.Score += 10
		}
	}
	return v
}

func ResearchSearch(a platform.AppRequest, s researchState, in ResearchInput) (any, error) {
	q := in.Query
	if raw, _ := json.Marshal(q); len(raw) > 3000 {
		return nil, platform.Bad("Shorten the search filters")
	}
	parts, e := ResearchParse(strings.TrimSpace(q.Text))
	if e != nil {
		return nil, e
	}
	key, e := researchTokens(a)
	if e != nil {
		return nil, e
	}
	hits := []ResearchHit{}
	expanded := []string{}
	concepts := conceptList{groups: []*conceptOverview{}}
	if in.Style == "" && !slices.ContainsFunc(parts, func(m researchMatch) bool { return m.prefix || m.exclude }) {
		concepts.query = ResearchNormalize(q.Text)
	}
	for _, pkg := range slices.Sorted(maps.Keys(s.Active)) {
		batch := s.Active[pkg]
		if in.ID != "" && in.ID != batch {
			continue
		}
		matches := slices.Clone(parts)
		if len(matches) == 1 && !matches[0].prefix && !matches[0].exclude && !strings.Contains(q.Text, "\"") {
			var dict map[string][]string
			if e = researchIndexed(a, batch, "aliases", &dict); e != nil {
				return nil, e
			}
			for _, list := range dict {
				for _, alias := range list {
					if alias != matches[0].value && researchNear(matches[0].value, alias) && len(matches) < 20 {
						matches = append(matches, researchMatch{value: alias})
						if !slices.Contains(expanded, alias) {
							expanded = append(expanded, alias)
						}
					}
				}
			}
		}
		var expr []string
		for _, m := range matches {
			if m.exclude {
				continue
			}
			phrase := []string{}
			for word := range strings.FieldsSeq(m.value) {
				if m.prefix {
					word = researchStem(word)
				}
				phrase = append(phrase, key(word))
			}
			expr = append(expr, "("+strings.Join(phrase, " & ")+")")
		}
		query := "SELECT item,payload FROM research_index WHERE owner=$1 AND batch=$2 AND item<>'aliases'"
		args := []any{a.ID, batch}
		if len(expr) > 0 {
			join := " & "
			if len(parts) == 1 {
				join = " | "
			}
			args = append(args, strings.Join(expr, join))
			query += " AND terms @@ $3::tsquery"
		}
		if concepts.query != "" {
			query += " ORDER BY item"
		}
		rows, e := a.Tx.QueryContext(a.Ctx, query, args...)
		if e != nil {
			return nil, e
		}
		for rows.Next() {
			var id string
			var sealed []byte
			if e = rows.Scan(&id, &sealed); e != nil {
				rows.Close()
				return nil, e
			}
			raw, e := platform.AppSeal(a.App, a.ID, "search/"+batch+"/"+id, sealed, false)
			if e != nil {
				rows.Close()
				return nil, e
			}
			var v researchProjection
			if e = json.Unmarshal(raw, &v); e != nil {
				rows.Close()
				return nil, e
			}
			if !researchFilter(v.Paper, q) {
				continue
			}
			match := func(m researchMatch) bool { return m.found(v.Text) != m.exclude }
			if len(parts) == 1 {
				if !slices.ContainsFunc(matches, match) {
					continue
				}
			} else if slices.ContainsFunc(matches, func(m researchMatch) bool { return !match(m) }) {
				continue
			}
			hit := researchResult(v.Paper, batch, pkg, matches)
			concepts.collect(hit, v.Paper, q.Status)
			hits = append(hits, hit)
		}
		rows.Close()
		if e = rows.Err(); e != nil {
			return nil, e
		}
	}
	slices.SortFunc(hits, func(x, y ResearchHit) int {
		if q.Sort == "timeline" && x.Year != y.Year {
			return x.Year - y.Year
		}
		if q.Sort == "newest" && x.Year != y.Year {
			return y.Year - x.Year
		}
		if x.Score != y.Score {
			return y.Score - x.Score
		}
		return strings.Compare(x.Title+x.Batch+x.ID, y.Title+y.Batch+y.ID)
	})
	if in.Style != "" {
		return researchExport(a, hits, in)
	}
	start := min(len(hits), max(0, in.Offset))
	slices.Sort(expanded)
	concepts.timeline()
	return platform.Fields{"concepts": concepts.groups, "moreConcepts": concepts.truncated, "total": len(hits), "items": hits[start:min(start+40, len(hits))], "expanded": expanded}, nil
}
