package model

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Both native clients and the web render the same commands. Every mutation
// rechecks access and revision server-side; clients never post whole records.
type PlanValues = map[string]string

type PlanCommand struct {
	EditToken                    string `json:"editToken,omitempty"`
	Zone                         string
	Op, ID, Item, Tab, View, Key string
	Version                      int
	Values                       PlanValues
}

type PlanAction struct {
	Label   string `json:"label"`
	Op      string `json:"op"`
	ID      string `json:"id,omitempty"`
	Item    string `json:"item,omitempty"`
	Key     string `json:"key,omitempty"`
	Version int    `json:"version,omitempty"`
}

type PlanCard struct {
	TaskKey   string            `json:"taskKey,omitempty"`
	Private   bool              `json:"private,omitempty"`
	Due       string            `json:"due,omitempty"`
	DueTime   string            `json:"dueTime,omitempty"`
	DueZone   string            `json:"dueZone,omitempty"`
	Priority  string            `json:"priority,omitempty"`
	Children  []platform.Fields `json:"children,omitempty"`
	Rename    *PlanAction       `json:"rename,omitempty"`
	Stage     string            `json:"stage,omitempty"`
	NextStage string            `json:"nextStage,omitempty"`
	Title     string            `json:"title"`
	Detail    string            `json:"detail,omitempty"`
	Tag       string            `json:"tag,omitempty"`
	Tone      string            `json:"tone,omitempty"`
	Progress  *float64          `json:"progress,omitempty"`
	Offset    float64           `json:"offset,omitempty"`
	Actions   []PlanAction      `json:"actions,omitempty"`
	Drag      bool              `json:"drag,omitempty"`
}

type PlanGroup struct {
	Name string     `json:"name"`
	Drop string     `json:"drop,omitempty"`
	Rows []PlanCard `json:"rows"`
}

type PlanPage struct {
	Targets   []PlanAction `json:"targets,omitempty"`
	Cacheable bool         `json:"cacheable,omitempty"`
	Tab       string       `json:"tab"`
	ID        string       `json:"id"`
	View      string       `json:"view"`
	Title     string       `json:"title"`
	Sub       string       `json:"sub"`
	Layout    string       `json:"layout"`
	Views     []string     `json:"views,omitempty"`
	Stats     []PlanCard   `json:"stats,omitempty"`
	Actions   []PlanAction `json:"actions,omitempty"`
	Groups    []PlanGroup  `json:"groups"`
	Empty     string       `json:"empty"`
}

func (p *PlanPage) Add(name string, row PlanCard) {
	for i := range p.Groups {
		if p.Groups[i].Name == name {
			p.Groups[i].Rows = append(p.Groups[i].Rows, row)
			return
		}
	}
	p.Groups = append(p.Groups, PlanGroup{Name: name, Rows: []PlanCard{row}})
}

func PlanStat(label string, n any) PlanCard { return PlanCard{Title: fmtPlan(n), Detail: label} }

func fmtPlan(n any) string {
	if s, ok := n.(string); ok {
		return s
	}
	b, _ := json.Marshal(n)
	return string(b)
}

func PlanInput(key, label, kind, value string, options ...string) platform.Fields {
	return platform.Fields{"key": key, "label": label, "kind": kind, "value": value, "options": options}
}

func PlanSelect(key, label, value string, names PlanValues, blank string) platform.Fields {
	keys := make([]string, 0, len(names)+1)
	for id := range names {
		keys = append(keys, id)
	}
	sort.Slice(keys, func(i, j int) bool { return names[keys[i]] < names[keys[j]] })
	if blank != "" {
		keys = append([]string{""}, keys...)
	}
	return platform.Fields{"key": key, "label": label, "kind": "select", "value": value, "options": keys, "names": names, "blank": blank}
}

func PlanEditor(title string, controls ...platform.Fields) platform.Fields {
	return platform.Fields{"form": controls, "title": title}
}

func PlanNum(v string, maxValue int) (int, bool) {
	if v == "" {
		return 0, true
	}
	n, e := strconv.Atoi(v)
	return n, e == nil && n >= 0 && n <= maxValue
}

func PlanDate(day string) bool {
	if day == "" {
		return true
	}
	_, err := time.Parse(time.DateOnly, day)
	return err == nil && day >= "1900-01-01" && day <= "2200-01-01"
}

func PlanLink(v string) bool {
	if v == "" {
		return true
	}
	u, e := url.Parse(v)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && len(v) <= 2048
}

func PlanBar(n, d int) *float64 {
	if d <= 0 {
		return nil
	}
	v := math.Min(1, math.Max(0, float64(n)/float64(d)))
	return &v
}

func PlanDateStr(t time.Time) string { return t.UTC().Format(time.DateOnly) }

func PlanBrief(t string, n int) string {
	t = strings.TrimSpace(t)
	if len([]rune(t)) > n {
		return string([]rune(t)[:n]) + "…"
	}
	return t
}

func PlanItems(a platform.AppRequest, kind string, fn func(platform.AppItem) error) error {
	rows, err := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.kind=$3 ORDER BY i.changed DESC", a.App, a.ID, kind)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		x, e := a.ReadItem(rows)
		if e != nil {
			return e
		}
		if e = fn(x); e != nil {
			return e
		}
	}
	return rows.Err()
}

func PlanMembers(a platform.AppRequest) (PlanValues, error) {
	people := PlanValues{}
	rows, e := a.Tx.QueryContext(a.Ctx, "SELECT id,name FROM members WHERE active")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if e = rows.Scan(&id, &name); e != nil {
			return nil, e
		}
		people[id] = name
	}
	return people, rows.Err()
}

func PlanCheck(c PlanCommand) error {
	if len(c.Values) > 35 || len(c.Op)+len(c.Item)+len(c.ID)+len(c.Tab)+len(c.View)+len(c.Key) > 640 {
		return platform.Bad("Check the requested action")
	}
	for k, v := range c.Values {
		if len(v) > 18000 || len(k) > 60 || strings.ContainsRune(v, 0) {
			return platform.Bad("Shorten this entry")
		}
		c.Values[k] = strings.TrimSpace(v)
	}
	return nil
}

var PlanConflict = platform.Problem{Code: 409, Text: "This changed on another device. Refresh and review it before saving."}
