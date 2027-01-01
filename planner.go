package main

import (
	"encoding/json"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Both native clients and the web render the same commands. Every mutation
// rechecks access and revision server-side; clients never post whole records.
type planValues = map[string]string
type planCommand struct {
	EditToken                    string `json:"editToken,omitempty"`
	Zone                         string
	Op, ID, Item, Tab, View, Key string
	Version                      int
	Values                       planValues
}
type planAction struct {
	Label   string `json:"label"`
	Op      string `json:"op"`
	ID      string `json:"id,omitempty"`
	Item    string `json:"item,omitempty"`
	Key     string `json:"key,omitempty"`
	Version int    `json:"version,omitempty"`
}
type planCard struct {
	TaskKey   string       `json:"taskKey,omitempty"`
	Private   bool         `json:"private,omitempty"`
	Due       string       `json:"due,omitempty"`
	DueTime   string       `json:"dueTime,omitempty"`
	DueZone   string       `json:"dueZone,omitempty"`
	Priority  string       `json:"priority,omitempty"`
	Children  []fields     `json:"children,omitempty"`
	Rename    *planAction  `json:"rename,omitempty"`
	Stage     string       `json:"stage,omitempty"`
	NextStage string       `json:"nextStage,omitempty"`
	Title     string       `json:"title"`
	Detail    string       `json:"detail,omitempty"`
	Tag       string       `json:"tag,omitempty"`
	Tone      string       `json:"tone,omitempty"`
	Progress  *float64     `json:"progress,omitempty"`
	Offset    float64      `json:"offset,omitempty"`
	Actions   []planAction `json:"actions,omitempty"`
	Drag      bool         `json:"drag,omitempty"`
}
type planGroup struct {
	Name string     `json:"name"`
	Drop string     `json:"drop,omitempty"`
	Rows []planCard `json:"rows"`
}
type planPage struct {
	Targets   []planAction `json:"targets,omitempty"`
	Cacheable bool         `json:"cacheable,omitempty"`
	Tab       string       `json:"tab"`
	ID        string       `json:"id"`
	View      string       `json:"view"`
	Title     string       `json:"title"`
	Sub       string       `json:"sub"`
	Layout    string       `json:"layout"`
	Views     []string     `json:"views,omitempty"`
	Stats     []planCard   `json:"stats,omitempty"`
	Actions   []planAction `json:"actions,omitempty"`
	Groups    []planGroup  `json:"groups"`
	Empty     string       `json:"empty"`
}

func (p *planPage) add(name string, row planCard) {
	for i := range p.Groups {
		if p.Groups[i].Name == name {
			p.Groups[i].Rows = append(p.Groups[i].Rows, row)
			return
		}
	}
	p.Groups = append(p.Groups, planGroup{Name: name, Rows: []planCard{row}})
}
func planStat(label string, n any) planCard { return planCard{Title: fmtPlan(n), Detail: label} }
func fmtPlan(n any) string {
	if s, ok := n.(string); ok {
		return s
	}
	b, _ := json.Marshal(n)
	return string(b)
}
func planInput(key, label, kind, value string, options ...string) fields {
	return fields{"key": key, "label": label, "kind": kind, "value": value, "options": options}
}
func planSelect(key, label, value string, names planValues, blank string) fields {
	keys := make([]string, 0, len(names)+1)
	for id := range names {
		keys = append(keys, id)
	}
	sort.Slice(keys, func(i, j int) bool { return names[keys[i]] < names[keys[j]] })
	if blank != "" {
		keys = append([]string{""}, keys...)
	}
	return fields{"key": key, "label": label, "kind": "select", "value": value, "options": keys, "names": names, "blank": blank}
}
func planEditor(title string, controls ...fields) fields {
	return fields{"form": controls, "title": title}
}
func planNum(v string, maxValue int) (int, bool) {
	if v == "" {
		return 0, true
	}
	n, e := strconv.Atoi(v)
	return n, e == nil && n >= 0 && n <= maxValue
}
func planDate(day string) bool {
	if day == "" {
		return true
	}
	_, err := time.Parse(time.DateOnly, day)
	return err == nil && day >= "1900-01-01" && day <= "2200-01-01"
}
func planLink(v string) bool {
	if v == "" {
		return true
	}
	u, e := url.Parse(v)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && len(v) <= 2048
}
func planBar(n, d int) *float64 {
	if d <= 0 {
		return nil
	}
	v := math.Min(1, math.Max(0, float64(n)/float64(d)))
	return &v
}
func planDateStr(t time.Time) string { return t.UTC().Format(time.DateOnly) }
func planBrief(t string, n int) string {
	t = strings.TrimSpace(t)
	if len([]rune(t)) > n {
		return string([]rune(t)[:n]) + "…"
	}
	return t
}
func planItems(a appRequest, kind string, fn func(appItem) error) error {
	rows, err := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.kind=$3 ORDER BY i.changed DESC", a.App, a.ID, kind)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		x, e := a.readItem(rows)
		if e != nil {
			return e
		}
		if e = fn(x); e != nil {
			return e
		}
	}
	return rows.Err()
}
func planMembers(a appRequest) (planValues, error) {
	people := planValues{}
	rows, e := a.tx.QueryContext(a.ctx, "SELECT id,name FROM members WHERE active")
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
func planCheck(c planCommand) error {
	if len(c.Values) > 35 || len(c.Op)+len(c.Item)+len(c.ID)+len(c.Tab)+len(c.View)+len(c.Key) > 640 {
		return bad("Check the requested action")
	}
	for k, v := range c.Values {
		if len(v) > 18000 || len(k) > 60 || strings.ContainsRune(v, 0) {
			return bad("Shorten this entry")
		}
		c.Values[k] = strings.TrimSpace(v)
	}
	return nil
}

var planConflict = problem{409, "This changed on another device. Refresh and review it before saving."}
