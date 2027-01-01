package model

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

type LearnCourse struct {
	Package   string          `json:"package_id"`
	Revision  int             `json:"revision"`
	Title     string          `json:"title"`
	Summary   string          `json:"summary"`
	Lessons   []LearnLesson   `json:"lessons"`
	Cards     []LearnCard     `json:"cards"`
	Questions []LearnQuestion `json:"questions"`
}

type LearnGuide struct {
	Kind      string   `json:"kind"`
	Evidence  string   `json:"evidence"`
	Milestone string   `json:"milestone"`
	Alt       string   `json:"alt,omitempty"`
	Rights    string   `json:"rights,omitempty"`
	Feedback  string   `json:"feedback"`
	Review    string   `json:"review,omitempty"`
	Blueprint []string `json:"blueprint"`
	Start     int      `json:"start"`
}

type LearnLesson struct {
	Guide    *LearnGuide    `json:"guide,omitempty"`
	Activity *LearnActivity `json:"activity,omitempty"`
	Subject  string         `json:"subject,omitempty"`
	Module   string         `json:"module,omitempty"`
	ID       string         `json:"id"`
	Section  string         `json:"section"`
	Title    string         `json:"title"`
	Text     string         `json:"text"`
	File     string         `json:"file"`
	Requires []string       `json:"requires"`
}

type LearnCard struct {
	ID      string   `json:"id"`
	Lesson  string   `json:"lesson"`
	Deck    string   `json:"deck"`
	Topic   string   `json:"topic"`
	Tags    []string `json:"tags"`
	Front   string   `json:"front"`
	Back    string   `json:"back"`
	Reverse bool     `json:"reverse"`
	Image   string   `json:"image"`
	Audio   string   `json:"audio"`
}

type LearnQuestion struct {
	Diagram     string                 `json:"diagram,omitempty"`
	After       string                 `json:"after,omitempty"`
	Unit        string                 `json:"unit,omitempty"`
	Variants    []LearnQuestionVariant `json:"variants,omitempty"`
	ID          string                 `json:"id"`
	Lesson      string                 `json:"lesson"`
	Topic       string                 `json:"topic"`
	Kind        string                 `json:"kind"`
	Prompt      string                 `json:"prompt"`
	Options     []string               `json:"options"`
	Left        []string               `json:"left"`
	Answers     []string               `json:"answers,omitempty"`
	Tolerance   float64                `json:"tolerance,omitempty"`
	Explanation string                 `json:"explanation,omitempty"`
}

type LearnHeader struct {
	Enhanced     bool              `json:"enhanced,omitempty"`
	EvidenceFrom int               `json:"evidenceFrom,omitempty"`
	Sources      map[string]string `json:"assetSources,omitempty"`
	InitialDue   *int              `json:"initialDue,omitempty"`
	Reminder     int64             `json:"reminder,omitempty"`
	Title        string            `json:"title"`
	Summary      string            `json:"summary"`
	Package      string            `json:"package_id"`
	Revision     int               `json:"revision"`
	Lessons      int               `json:"lessons"`
	Cards        int               `json:"cards"`
	Questions    int               `json:"questions"`
	Media        string            `json:"media"`
	Snapshot     string            `json:"snapshot"`
	Checksum     string            `json:"checksum"`
	Bytes        int64             `json:"bytes"`
	Mimes        map[string]string `json:"mimes"`
	Previous     string            `json:"previous"`
}

type LearningReference struct {
	Relation string `json:"relation"`
	App      string `json:"app"`
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Archive  string `json:"archive,omitempty"`
}

func (r *LearningReference) Valid() bool {
	if r == nil {
		return true
	}
	if !slices.Contains([]string{"Supports", "Contradicts", "Definition", "Related"}, r.Relation) || !LearnText(r.ID, 220) || strings.ContainsAny(r.ID, "/\\\r\n\x00") {
		return false
	}
	switch r.App {
	case "learning":
		return (r.Kind == "lesson" || r.Kind == "flashcards") && r.Archive == ""
	case "research":
		return r.Kind == "Paper" && LearnID.MatchString(r.Archive)
	}
	return false
}

type LearnNote struct {
	Reference *LearningReference `json:"reference,omitempty"`
	ID        string             `json:"id"`
	Lesson    string             `json:"lesson"`
	Page      int                `json:"page"`
	Second    int                `json:"second"`
	Quote     string             `json:"quote"`
	Text      string             `json:"text"`
}

type LearnProgress struct {
	Credited  map[string]bool  `json:"credited,omitempty"`
	Retention int              `json:"retention,omitempty"`
	Done      map[string]bool  `json:"done"`
	Notes     []LearnNote      `json:"notes"`
	Remind    map[string]int64 `json:"remind"`
	Limit     int              `json:"limit"`
}

type LearnInput struct {
	Paragraph      int                 `json:"paragraph,omitempty"`
	Response       string              `json:"response,omitempty"`
	Retention      int                 `json:"retention,omitempty"`
	Sources        []string            `json:"sources"`
	Difficulty     string              `json:"difficulty"`
	RetainReviews  bool                `json:"retainReviews"`
	CourseRevision int                 `json:"courseRevision"`
	ID             string              `json:"id"`
	Cursor         string              `json:"cursor"`
	Name           string              `json:"name"`
	Size           int64               `json:"size"`
	Fingerprint    string              `json:"fingerprint"`
	Checksum       string              `json:"checksum"`
	Version        int                 `json:"version"`
	Slot           string              `json:"slot"`
	Offline        bool                `json:"offline"`
	URL            string              `json:"url"`
	Action         string              `json:"action"`
	Key            string              `json:"key"`
	Lesson         string              `json:"lesson"`
	At             int64               `json:"at"`
	Limit          int                 `json:"limit"`
	Offset         int                 `json:"offset"`
	Note           LearnNote           `json:"note"`
	Course         *LearnCourse        `json:"course"`
	Card           string              `json:"card"`
	Grade          string              `json:"grade"`
	Day            string              `json:"day"`
	Event          string              `json:"event"`
	Seed           int64               `json:"seed"`
	Topic          string              `json:"topic"`
	Minutes        int                 `json:"minutes"`
	Answers        map[string][]string `json:"answers"`
}

type LearnSnapshot struct {
	Header LearnHeader `json:"header"`
	Course LearnCourse `json:"course"`
}

var LearnID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}$`)

var learnCloze = regexp.MustCompile(`\{\{([^{}\n]+)\}\}`)

func LearnText(s string, n int) bool {
	return strings.TrimSpace(s) != "" && utf8.ValidString(s) && len(s) <= n && !strings.ContainsRune(s, 0)
}

func (c *LearnCourse) Validate(files map[string]string) error {
	if !LearnID.MatchString(c.Package) || c.Revision < 1 || c.Revision > 100000000 || !LearnText(c.Title, 280) || len(c.Summary) > 4096 || len(c.Lessons) > 500 || len(c.Cards) > 12000 || len(c.Questions) > 500 || len(c.Lessons)+len(c.Cards)+len(c.Questions) == 0 {
		return platform.Bad("Check course ID, revision, title and content counts")
	}
	lessons, used := map[string]bool{}, map[string]bool{}
	activities := map[string]bool{}
	for i, l := range c.Lessons {
		if l.Subject != "" || l.Module != "" {
			l.Section = strings.TrimSpace(strings.Trim(strings.TrimSpace(l.Subject+" › "+l.Module), "›"))
			if !LearnText(l.Section, 240) || len(l.Subject)+len(l.Module) > 240 {
				return platform.Bad("Choose shorter subject and module names")
			}
			c.Lessons[i].Section = l.Section
		}
		if !LearnID.MatchString(l.ID) || lessons[l.ID] || !LearnText(l.Title, 300) || len(l.Section) > 240 || !LearnText(l.Text, 400000) && l.File == "" || len(l.Text) > 400000 || l.File != "" && files[l.File] == "" {
			return platform.Bad("Check each lesson, its unique ID, text and attachment")
		}
		for _, id := range l.Requires {
			if !lessons[id] {
				return platform.Bad("Prerequisites must refer to earlier lessons")
			}
		}
		if l.Activity != nil && (activities[l.Activity.ID] || !l.Activity.Valid(l.Text)) {
			return platform.Bad("Check lesson activity version, anchor, limits, worked solution and retry")
		}
		if l.Activity != nil {
			activities[l.Activity.ID] = true
		}
		lessons[l.ID] = true
		used[l.File] = true
	}
	cardLesson, questionLesson := map[string]string{}, map[string]string{}
	seen := map[string]bool{}
	for _, v := range c.Cards {
		cardLesson[v.ID] = v.Lesson
		cloze := learnCloze.MatchString(v.Front)
		if !LearnID.MatchString(v.ID) || seen[v.ID] || v.Lesson != "" && !lessons[v.Lesson] || !LearnText(v.Deck, 160) || !LearnText(v.Front, 8192) || (!cloze && !LearnText(v.Back, 8192)) || len(v.Back) > 8192 || cloze && v.Reverse || len(v.Topic) > 256 || len(v.Tags) > 30 {
			return platform.Bad("Check card IDs, decks, fronts, backs, cloze fields and lesson references")
		}
		for _, tag := range v.Tags {
			if !LearnText(tag, 96) {
				return platform.Bad("Check card tags")
			}
		}
		if v.Image != "" && !strings.HasPrefix(files[v.Image], "image/") || v.Audio != "" && !strings.HasPrefix(files[v.Audio], "audio/") {
			return platform.Bad("Check flashcard attachments")
		}
		used[v.Image] = true
		used[v.Audio] = true
		seen[v.ID] = true
	}
	for k := range files {
		if !used[k] {
			return platform.Bad("Remove unreferenced files from the package")
		}
	}
	seen = map[string]bool{}
	for _, q := range c.Questions {
		if q.After != "" && !seen[q.After] || q.Unit != "" && (q.Kind != "numeric" || !LearnText(q.Unit, 48)) || !LearnID.MatchString(q.ID) || seen[q.ID] || q.Lesson != "" && !lessons[q.Lesson] || !q.Valid() {
			return platform.Bad("Check question types, options, keys, IDs and lesson references")
		}
		seen[q.ID] = true
		questionLesson[q.ID] = q.Lesson
	}
	for _, l := range c.Lessons {
		g := l.Guide
		if g == nil {
			continue
		}
		if l.Activity == nil || (g.Kind != "prediction" && g.Kind != "simulation" && g.Kind != "teach-back") || g.Kind == "simulation" && l.Activity.Model == "" || !LearnText(g.Milestone, 160) || !LearnText(g.Evidence, 400) || !LearnText(g.Feedback, 1024) || g.Start < 0 || g.Start > 30 || len(g.Alt) > 512 || len(g.Rights) > 400 || l.File != "" && (!LearnText(g.Alt, 512) || !LearnText(g.Rights, 400)) || g.Review != "" && cardLesson[g.Review] != l.ID || len(g.Blueprint) < 1 || len(g.Blueprint) > 40 {
			return platform.Bad("Check activity type, asset permission, alternative text, evidence, feedback, review and exam blueprint")
		}
		refs := map[string]bool{}
		for _, id := range g.Blueprint {
			if refs[id] || questionLesson[id] != l.ID {
				return platform.Bad("Each blueprint must link to distinct questions in the same lesson")
			}
			refs[id] = true
		}
	}
	data, e := json.Marshal(c)
	if e != nil || len(data) > 12<<20 {
		return platform.Bad("Course data exceeds 12 MiB. Move large files to assets or split the course.")
	}
	return nil
}

func LearnVersion(a platform.AppRequest, id string) (LearnSnapshot, error) {
	var snap LearnSnapshot
	x, e := a.Get(id, false)
	if e != nil {
		return snap, e
	}
	if x.Kind != "snapshot" || !x.Owned {
		return snap, platform.Missing
	}
	e = json.Unmarshal(x.Data, &snap)
	return snap, e
}

// The course archive size is compressed. List the actual media in the
// immutable source snapshot, including media reused by later text edits.
func CourseAssets(a platform.AppRequest, h LearnHeader) ([]platform.Fields, error) {
	assets := []platform.Fields{}
	if len(h.Mimes) == 0 {
		return assets, nil
	}
	var sources []string
	seen := map[string]bool{}
	for slot := range h.Mimes {
		id := h.AssetSource(slot)
		if !seen[id] {
			sources = append(sources, id)
			seen[id] = true
		}
	}
	q, err := a.Tx.QueryContext(a.Ctx, `SELECT slot,id,total,mime,checksum,item FROM lifeos_file WHERE app='learning' AND owner=$1 AND item=ANY($2) AND checksum<>'' ORDER BY slot`, a.ID, sources)
	if err != nil {
		return nil, err
	}
	defer q.Close()
	for q.Next() {
		var slot, id, mime, sum, source string
		var size int64
		if err = q.Scan(&slot, &id, &size, &mime, &sum, &source); err != nil {
			return nil, err
		}
		if source == h.AssetSource(slot) && h.Mimes[slot] == mime && mime != "" {
			assets = append(assets, platform.Fields{"slot": slot, "id": id, "size": size, "mime": mime, "checksum": sum})
		}
	}
	return assets, q.Err()
}
