package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type learnCourse struct {
	Package   string          `json:"package_id"`
	Revision  int             `json:"revision"`
	Title     string          `json:"title"`
	Summary   string          `json:"summary"`
	Lessons   []learnLesson   `json:"lessons"`
	Cards     []learnCard     `json:"cards"`
	Questions []learnQuestion `json:"questions"`
}
type learnGuide struct {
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
type learnLesson struct {
	Guide    *learnGuide    `json:"guide,omitempty"`
	Activity *learnActivity `json:"activity,omitempty"`
	Subject  string         `json:"subject,omitempty"`
	Module   string         `json:"module,omitempty"`
	ID       string         `json:"id"`
	Section  string         `json:"section"`
	Title    string         `json:"title"`
	Text     string         `json:"text"`
	File     string         `json:"file"`
	Requires []string       `json:"requires"`
}
type learnCard struct {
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
type learnQuestion struct {
	Diagram     string                 `json:"diagram,omitempty"`
	After       string                 `json:"after,omitempty"`
	Unit        string                 `json:"unit,omitempty"`
	Variants    []learnQuestionVariant `json:"variants,omitempty"`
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
type learnHeader struct {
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
type learningReference struct {
	Relation string `json:"relation"`
	App      string `json:"app"`
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Archive  string `json:"archive,omitempty"`
}

func (r *learningReference) valid() bool {
	if r == nil {
		return true
	}
	if !slices.Contains([]string{"Supports", "Contradicts", "Definition", "Related"}, r.Relation) || !learnText(r.ID, 220) || strings.ContainsAny(r.ID, "/\\\r\n\x00") {
		return false
	}
	switch r.App {
	case "learning":
		return (r.Kind == "lesson" || r.Kind == "flashcards") && r.Archive == ""
	case "research":
		return r.Kind == "Paper" && learnID.MatchString(r.Archive)
	}
	return false
}

type learnNote struct {
	Reference *learningReference `json:"reference,omitempty"`
	ID        string             `json:"id"`
	Lesson    string             `json:"lesson"`
	Page      int                `json:"page"`
	Second    int                `json:"second"`
	Quote     string             `json:"quote"`
	Text      string             `json:"text"`
}
type learnProgress struct {
	Credited  map[string]bool  `json:"credited,omitempty"`
	Retention int              `json:"retention,omitempty"`
	Done      map[string]bool  `json:"done"`
	Notes     []learnNote      `json:"notes"`
	Remind    map[string]int64 `json:"remind"`
	Limit     int              `json:"limit"`
}
type learnInput struct {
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
	Note           learnNote           `json:"note"`
	Course         *learnCourse        `json:"course"`
	Card           string              `json:"card"`
	Grade          string              `json:"grade"`
	Day            string              `json:"day"`
	Event          string              `json:"event"`
	Seed           int64               `json:"seed"`
	Topic          string              `json:"topic"`
	Minutes        int                 `json:"minutes"`
	Answers        map[string][]string `json:"answers"`
}
type learnSnapshot struct {
	Header learnHeader `json:"header"`
	Course learnCourse `json:"course"`
}

var learnID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}$`)
var learnCloze = regexp.MustCompile(`\{\{([^{}\n]+)\}\}`)

func learnText(s string, n int) bool {
	return strings.TrimSpace(s) != "" && utf8.ValidString(s) && len(s) <= n && !strings.ContainsRune(s, 0)
}

func (c *learnCourse) validate(files map[string]string) error {
	if !learnID.MatchString(c.Package) || c.Revision < 1 || c.Revision > 100000000 || !learnText(c.Title, 280) || len(c.Summary) > 4096 || len(c.Lessons) > 500 || len(c.Cards) > 12000 || len(c.Questions) > 500 || len(c.Lessons)+len(c.Cards)+len(c.Questions) == 0 {
		return bad("Check course ID, revision, title and content counts")
	}
	lessons, used := map[string]bool{}, map[string]bool{}
	activities := map[string]bool{}
	for i, l := range c.Lessons {
		if l.Subject != "" || l.Module != "" {
			l.Section = strings.TrimSpace(strings.Trim(strings.TrimSpace(l.Subject+" › "+l.Module), "›"))
			if !learnText(l.Section, 240) || len(l.Subject)+len(l.Module) > 240 {
				return bad("Choose shorter subject and module names")
			}
			c.Lessons[i].Section = l.Section
		}
		if !learnID.MatchString(l.ID) || lessons[l.ID] || !learnText(l.Title, 300) || len(l.Section) > 240 || !learnText(l.Text, 400000) && l.File == "" || len(l.Text) > 400000 || l.File != "" && files[l.File] == "" {
			return bad("Check each lesson, its unique ID, text and attachment")
		}
		for _, id := range l.Requires {
			if !lessons[id] {
				return bad("Prerequisites must refer to earlier lessons")
			}
		}
		if l.Activity != nil && (activities[l.Activity.ID] || !l.Activity.valid(l.Text)) {
			return bad("Check lesson activity version, anchor, limits, worked solution and retry")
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
		if !learnID.MatchString(v.ID) || seen[v.ID] || v.Lesson != "" && !lessons[v.Lesson] || !learnText(v.Deck, 160) || !learnText(v.Front, 8192) || (!cloze && !learnText(v.Back, 8192)) || len(v.Back) > 8192 || cloze && v.Reverse || len(v.Topic) > 256 || len(v.Tags) > 30 {
			return bad("Check card IDs, decks, fronts, backs, cloze fields and lesson references")
		}
		for _, tag := range v.Tags {
			if !learnText(tag, 96) {
				return bad("Check card tags")
			}
		}
		if v.Image != "" && !strings.HasPrefix(files[v.Image], "image/") || v.Audio != "" && !strings.HasPrefix(files[v.Audio], "audio/") {
			return bad("Check flashcard attachments")
		}
		used[v.Image] = true
		used[v.Audio] = true
		seen[v.ID] = true
	}
	for k := range files {
		if !used[k] {
			return bad("Remove unreferenced files from the package")
		}
	}
	seen = map[string]bool{}
	for _, q := range c.Questions {
		if q.After != "" && !seen[q.After] || q.Unit != "" && (q.Kind != "numeric" || !learnText(q.Unit, 48)) || !learnID.MatchString(q.ID) || seen[q.ID] || q.Lesson != "" && !lessons[q.Lesson] || !q.valid() {
			return bad("Check question types, options, keys, IDs and lesson references")
		}
		seen[q.ID] = true
		questionLesson[q.ID] = q.Lesson
	}
	for _, l := range c.Lessons {
		g := l.Guide
		if g == nil {
			continue
		}
		if l.Activity == nil || (g.Kind != "prediction" && g.Kind != "simulation" && g.Kind != "teach-back") || g.Kind == "simulation" && l.Activity.Model == "" || !learnText(g.Milestone, 160) || !learnText(g.Evidence, 400) || !learnText(g.Feedback, 1024) || g.Start < 0 || g.Start > 30 || len(g.Alt) > 512 || len(g.Rights) > 400 || l.File != "" && (!learnText(g.Alt, 512) || !learnText(g.Rights, 400)) || g.Review != "" && cardLesson[g.Review] != l.ID || len(g.Blueprint) < 1 || len(g.Blueprint) > 40 {
			return bad("Check activity type, asset permission, alternative text, evidence, feedback, review and exam blueprint")
		}
		refs := map[string]bool{}
		for _, id := range g.Blueprint {
			if refs[id] || questionLesson[id] != l.ID {
				return bad("Each blueprint must link to distinct questions in the same lesson")
			}
			refs[id] = true
		}
	}
	data, e := json.Marshal(c)
	if e != nil || len(data) > 12<<20 {
		return bad("Course data exceeds 12 MiB. Move large files to assets or split the course.")
	}
	return nil
}
func (s *server) learningRoutes(register func(string, endpoint)) {
	s.registerApp(register, "learning", strings.Fields("academy checkpoint assemble study-links catalog open resume progress stream begin chunk finish cancel fetch publish save enhance history archive review events exam tutor evidence"), func(a appRequest, op string, r *http.Request) (any, error) {
		if op == "tutor" {
			return s.courseTutor(a, r)
		}
		return learningAPI(a, op, r)
	})
}
func learningAPI(a appRequest, op string, r *http.Request) (any, error) {
	if op == "checkpoint" {
		return experienceCheckpoints(a, r)
	}
	if op == "academy" {
		return academyAPI(a, r)
	}
	if op == "study-links" {
		return a.studyLinks(r)
	}
	if op == "chunk" {
		return a.chunk(r)
	}
	var in learnInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	switch op {
	case "assemble":
		return assembleLearnExam(a, in)
	case "catalog":
		list, next, e := a.items([]string{"course", "upload", "preview"}, in.Cursor)
		if e != nil {
			return nil, e
		}
		if e = a.studyCatalog(list); e != nil {
			return nil, e
		}
		used, e := a.usage()
		if e != nil {
			return nil, e
		}
		return fields{"items": list, "next": next, "used": used, "quotaMB": a.Quota}, e
	case "begin", "finish", "cancel", "fetch", "publish", "save", "enhance":
		return learnImport(a, op, in)
	}
	item, e := a.get(in.ID, op != "open" && op != "stream")
	if e != nil {
		return nil, e
	}
	if item.Kind != "course" || !item.Owned {
		return nil, missing
	}
	var head learnHeader
	if e = json.Unmarshal(item.Data, &head); e != nil {
		return nil, e
	}
	if op == "history" {
		out := []learnHeader{}
		for head.Snapshot != "" && len(out) < 100 {
			out = append(out, head)
			if head.Previous == "" {
				break
			}
			prior, e := learnVersion(a, head.Previous)
			if e != nil {
				return nil, e
			}
			head = prior.Header
		}
		return fields{"history": out}, nil
	}
	if op == "stream" {
		if in.Version != 0 && in.Version != item.Version {
			return nil, problem{409, "Course changed. Reopen it before saving media."}
		}
		if head.Mimes[in.Slot] == "" {
			return nil, missing
		}
		return a.ticket(head.assetSource(in.Slot), in.Slot, in.Offline)
	}
	if op == "archive" {
		if in.Version != item.Version {
			return nil, problem{409, "Reload the course first"}
		}
		if _, e = a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_item WHERE app=$1 AND owner=$2 AND parent=$3 AND kind IN ('snapshot','attempt','reviews','progress','exam','study-position','study-goal','coach-memo')", a.App, a.ID, item.ID); e != nil {
			return nil, e
		}
		return done, a.erase(item.ID, item.Version)
	}
	snap, e := learnVersion(a, head.Snapshot)
	if e != nil {
		return nil, e
	}
	c := snap.Course
	if op == "evidence" {
		return academyEvidence(a, item, c, in.Offset)
	}
	if op == "exam" {
		return learnExam(a, item, c, in)
	}
	if op == "review" || op == "events" {
		return learnReview(a, item, c, in, op)
	}
	state, e := a.personal("progress", item.ID)
	if e != nil {
		return nil, e
	}
	p := learnProgress{Done: map[string]bool{}, Notes: []learnNote{}, Remind: map[string]int64{}, Limit: 40}
	if state.Version > 0 {
		if e = json.Unmarshal(state.Data, &p); e != nil {
			return nil, e
		}
	}
	if op == "resume" {
		return courseCursor(a, in, c, p, true)
	}
	if op == "progress" {
		earned := ""
		if in.Version != state.Version {
			return nil, problem{409, "Progress changed on another screen. Reopen the course before saving."}
		}
		var lesson *learnLesson
		for i, l := range c.Lessons {
			if l.ID == in.Lesson {
				lesson = &c.Lessons[i]
			}
		}
		if lesson == nil && in.Action != "limit" && in.Action != "remove" {
			return nil, missing
		}
		if p.Credited == nil {
			p.Credited = map[string]bool{}
			for id, done := range p.Done {
				if done {
					p.Credited[id] = true
				}
			}
		}
		switch in.Action {
		case "complete":
			for _, key := range lesson.Requires {
				if !p.Done[key] {
					return nil, bad("Complete the earlier lessons first")
				}
			}
			if !p.Done[lesson.ID] && !p.Credited[lesson.ID] {
				earned = "lesson"
				p.Credited[lesson.ID] = true
			}
			p.Done[lesson.ID] = true
			delete(p.Remind, lesson.ID)
		case "reset":
			delete(p.Done, lesson.ID)
			for _, l := range c.Lessons {
				for _, id := range l.Requires {
					if !p.Done[id] {
						delete(p.Done, l.ID)
					}
				}
			}
		case "note":
			n := in.Note
			if !n.Reference.valid() || !learnText(n.Text, 8192) || len(n.Quote) > 4096 || n.Page < 0 || n.Page > 100000 || n.Second < 0 || n.Second > 604800 || len(p.Notes) >= 1000 {
				return nil, bad("Check the note and its location")
			}
			n.ID = randomID()
			n.Lesson = in.Lesson
			p.Notes = append(p.Notes, n)
			earned = "note"
		case "remove":
			p.Notes = slices.DeleteFunc(p.Notes, func(n learnNote) bool { return n.ID == in.Key })
		case "limit":
			if in.Limit < 1 || in.Limit > 500 {
				return nil, bad("Set a daily limit between 1 and 500")
			}
			if in.Retention != 0 {
				if !validLearnRetention(in.Retention) {
					return nil, bad("Choose a recall target between 80% and 97%")
				}
				p.Retention = in.Retention
			}
			p.Limit = in.Limit
		case "schedule":
			if in.At == 0 {
				delete(p.Remind, in.Lesson)
			} else if p.Done[in.Lesson] {
				return nil, bad("Mark the lesson incomplete before scheduling it")
			} else if in.At <= time.Now().UnixMilli() || in.At > time.Now().AddDate(5, 0, 0).UnixMilli() {
				return nil, bad("Choose a future time within five years")
			} else {
				p.Remind[in.Lesson] = in.At
			}
		default:
			return nil, bad("Choose a progress action")
		}
		if in.Action == "schedule" || in.Action == "complete" {
			if e = a.studyTimes(item.ID, c, p); e != nil {
				return nil, e
			}
		}
		saved, err := a.save(state, p)
		if err == nil {
			saved.Award, err = a.studyReward(earned, item.ID+"/"+in.Lesson, 1)
			if reward := saved.Award; reward != nil && earned == "lesson" {
				chapter, graduated := true, true
				for _, l := range c.Lessons {
					if !p.Done[l.ID] {
						graduated = false
						if l.Section == lesson.Section {
							chapter = false
						}
					}
				}
				switch {
				case graduated:
					reward.Title = "Course completed"
					reward.Event = "graduation"
					reward.Major = true
				case chapter:
					reward.Title = "Chapter completed"
					reward.Event = "chapter"
					reward.Major = true
				case !reward.Major:
					reward.Title = "Lesson completed"
				}
			}
		}
		return saved, err
	}
	if op != "open" {
		return nil, missing
	}
	// Existing courses may have reminders from before the shared wall.
	if len(p.Remind) > 0 {
		if e = a.studyTimes(item.ID, c, p); e != nil {
			return nil, e
		}
	}
	if c.Questions == nil {
		c.Questions = []learnQuestion{}
	}
	if c.Cards == nil {
		c.Cards = []learnCard{}
	}
	if c.Lessons == nil {
		c.Lessons = []learnLesson{}
	}
	for i := range c.Questions {
		c.Questions[i].Variants = nil
		c.Questions[i].Answers = nil
		c.Questions[i].Explanation = ""
		c.Questions[i].Tolerance = 0
	}
	review, e := learnDecks(a, item.ID, p.Retention)
	if e != nil {
		return nil, e
	}
	review.hideDuplicates(c.Cards)
	exam, e := learnCurrent(a, item.ID, c.Revision)
	if e != nil {
		return nil, e
	}
	queueKey, err := appProof("learning", a.ID, "review queue", item.ID)
	if err != nil {
		return nil, err
	}
	assets, err := courseAssets(a, head)
	if err != nil {
		return nil, err
	}
	position, err := courseCursor(a, in, c, p, false)
	if err != nil {
		return nil, err
	}
	return fields{"cursor": position, "assets": assets, "reviewKey": queueKey, "id": item.ID, "version": item.Version, "course": c, "header": head, "progress": p, "progressVersion": state.Version, "deck": review, "exam": exam}, nil
}
func learnVersion(a appRequest, id string) (learnSnapshot, error) {
	var snap learnSnapshot
	x, e := a.get(id, false)
	if e != nil {
		return snap, e
	}
	if x.Kind != "snapshot" || !x.Owned {
		return snap, missing
	}
	e = json.Unmarshal(x.Data, &snap)
	return snap, e
}

// The course archive size is compressed. List the actual media in the
// immutable source snapshot, including media reused by later text edits.
func courseAssets(a appRequest, h learnHeader) ([]fields, error) {
	assets := []fields{}
	if len(h.Mimes) == 0 {
		return assets, nil
	}
	var sources []string
	seen := map[string]bool{}
	for slot := range h.Mimes {
		id := h.assetSource(slot)
		if !seen[id] {
			sources = append(sources, id)
			seen[id] = true
		}
	}
	q, err := a.tx.QueryContext(a.ctx, `SELECT slot,id,total,mime,checksum,item FROM lifeos_file WHERE app='learning' AND owner=$1 AND item=ANY($2) AND checksum<>'' ORDER BY slot`, a.ID, sources)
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
		if source == h.assetSource(slot) && h.Mimes[slot] == mime && mime != "" {
			assets = append(assets, fields{"slot": slot, "id": id, "size": size, "mime": mime, "checksum": sum})
		}
	}
	return assets, q.Err()
}
