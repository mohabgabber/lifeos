package main

import (
	"database/sql"
	"encoding/json"
	"slices"
	"strconv"
	"time"
)

// Store only the deleted work item. Children and files remain live and can be
// edited while the parent is in the bin. Never roll back a whole project.
type removedWork struct {
	Item         projectTask
	Index        int
	Children     []string
	Dependencies []string
	Files        []string
	Focus        []projectFocus
	Events       []projectEvent
}

func (p *projectRecord) detachWork(id string) removedWork {
	var entry removedWork
	for i, t := range p.Tasks {
		if t.ID == id {
			entry.Item = t
			entry.Index = i
		}
		if t.Parent == id {
			entry.Children = append(entry.Children, t.ID)
		}
		if t.Dependency == id {
			entry.Dependencies = append(entry.Dependencies, t.ID)
		}
	}
	for _, attachment := range p.Attachments {
		if attachment.Task == id {
			entry.Files = append(entry.Files, attachment.ID)
		}
	}
	for _, link := range p.Focus {
		if link.Task == id {
			entry.Focus = append(entry.Focus, link)
		}
	}
	p.removeWork(id)
	// Keep time accounting, but not comments or searchable task names.
	for i, e := range p.Log {
		if e.Task == id {
			entry.Events = append(entry.Events, e)
			p.Log[i].Text = "Removed item"
		}
	}
	return entry
}

func (p *projectRecord) reattachWork(bin removedWork) error {
	t := bin.Item
	if !t.work() || p.task(t.ID) != nil {
		return planConflict
	}
	if p.task(t.Parent) == nil {
		t.Parent = ""
	}
	if p.task(t.Dependency) == nil {
		t.Dependency = ""
	}
	if p.role(t.Assignee) == "" {
		t.Assignee = ""
	}
	if p.role(t.Reviewer) == "" {
		t.Reviewer = ""
	}
	if t.Successor != "" && p.task(t.Successor) == nil {
		t.Successor = ""
		t.SuccessorHash = ""
	}
	p.Tasks = slices.Insert(p.Tasks, min(len(p.Tasks), max(0, bin.Index)), t)
	for i := range p.Tasks {
		if p.Tasks[i].Parent == "" && slices.Contains(bin.Children, p.Tasks[i].ID) {
			p.Tasks[i].Parent = t.ID
		}
		if p.Tasks[i].Dependency == "" && slices.Contains(bin.Dependencies, p.Tasks[i].ID) {
			p.Tasks[i].Dependency = t.ID
		}
	}
	for i := range p.Attachments {
		if p.Attachments[i].Task == "" && slices.Contains(bin.Files, p.Attachments[i].ID) {
			p.Attachments[i].Task = t.ID
		}
	}
	// Match retained log entries only, preserving more recent comments.
	for _, event := range bin.Events {
		if event.Task != t.ID {
			continue
		}
		redacted := event
		redacted.Text = "Removed item"
		if i := slices.Index(p.Log, redacted); i >= 0 {
			p.Log[i] = event
		}
	}
	for _, f := range bin.Focus {
		if p.role(f.Member) != "" && !slices.Contains(p.Focus, f) {
			p.Focus = append(p.Focus, f)
		}
	}
	return nil
}

func (p projectRecord) retention(a appRequest) (int, error) {
	var days int
	err := a.tx.QueryRowContext(a.ctx, "SELECT coalesce((SELECT days FROM lifeos_record_history_policy WHERE member=$1),30)", p.x.owner).Scan(&days)
	return days, err
}

func (p projectRecord) recycleBin(a appRequest) (any, error) {
	days, err := p.retention(a)
	if err != nil {
		return nil, err
	}
	items := []fields{}
	if days > 0 {
		rows, e := a.tx.QueryContext(a.ctx, `SELECT id,created,body FROM lifeos_record_history
 WHERE app='projects' AND kind='project-work' AND removed AND member=$1 AND item=$2 AND created>now()-make_interval(days=>$3)
 ORDER BY created DESC LIMIT 200`, p.x.owner, p.x.ID, days)
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var at time.Time
			var body []byte
			if e = rows.Scan(&id, &at, &body); e != nil {
				return nil, e
			}
			raw, err := appSeal("projects", p.x.owner, "recycle/"+id, body, false)
			if err != nil {
				return nil, err
			}
			var entry removedWork
			if err = json.Unmarshal(raw, &entry); err != nil {
				return nil, err
			}
			items = append(items, fields{"id": id, "item": entry.Item.ID, "title": entry.Item.Title, "kind": entry.Item.Kind, "expires": at.UTC().AddDate(0, 0, days)})
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
	}
	return fields{"items": items, "days": days, "owner": p.x.Owned, "version": p.x.Version}, nil
}

func (p *projectRecord) recoverWork(a appRequest, c planCommand) error {
	restore := c.Op == "restoreWork"
	if !p.edit(a.ID) || !restore && !p.x.Owned || c.Values["confirm"] != c.Op || !dailyKey.MatchString(c.Item) {
		return forbidden
	}
	days, e := p.retention(a)
	if e != nil {
		return e
	}
	var body []byte
	e = a.tx.QueryRowContext(a.ctx, `DELETE FROM lifeos_record_history WHERE app='projects' AND member=$1 AND item=$2 AND kind='project-work' AND id=$3 AND removed
 AND created>now()-make_interval(days=>$4) RETURNING body`, p.x.owner, p.x.ID, c.Item, days).Scan(&body)
	if e == sql.ErrNoRows {
		return missing
	}
	if e != nil {
		return e
	}
	if restore {
		data, err := appSeal("projects", p.x.owner, "recycle/"+c.Item, body, false)
		if err != nil {
			return err
		}
		var bin removedWork
		if err = json.Unmarshal(data, &bin); err != nil {
			return err
		}
		if err = p.reattachWork(bin); err != nil {
			return err
		}
		p.log(a.Name, bin.Item.ID, "Restored "+bin.Item.Kind, 0)
	} else {
		p.log(a.Name, "", "Permanently deleted an item", 0)
	}
	return p.persist(a)
}

// Older project versions must not offer a second recovery path after the
// owner's retention period or a permanent deletion. Retain unrelated edits.
func (p projectRecord) scrubWork(a appRequest, item string) error {
	rows, e := a.tx.QueryContext(a.ctx, `SELECT id,body FROM lifeos_record_history WHERE app='projects' AND member=$1 AND item=$2 AND kind='project' FOR UPDATE`, p.x.owner, p.x.ID)
	if e != nil {
		return e
	}
	defer rows.Close()
	changes := map[string][]byte{}
	for rows.Next() {
		var id string
		var body []byte
		if e = rows.Scan(&id, &body); e != nil {
			return e
		}
		data, err := appSeal("projects", p.x.owner, "recycle/"+id, body, false)
		if err != nil {
			return err
		}
		var old projectRecord
		if e = json.Unmarshal(data, &old.projectData); e != nil {
			return e
		}
		if old.task(item) == nil {
			continue
		}
		old.detachWork(item)
		raw, err := json.Marshal(old.projectData)
		if err != nil {
			return err
		}
		changes[id], err = appSeal("projects", p.x.owner, "recycle/"+id, raw, true)
		if err != nil {
			return err
		}
	}
	if e = rows.Err(); e != nil {
		return e
	}
	for id, body := range changes {
		if _, e = a.tx.ExecContext(a.ctx, "UPDATE lifeos_record_history SET body=$2 WHERE id=$1", id, body); e != nil {
			return e
		}
	}
	return nil
}

func (p *projectRecord) discardWork(a appRequest, id string, permanent bool, expected string) (any, error) {
	days, err := p.retention(a)
	if err != nil {
		return nil, err
	}
	if expected != "" && expected != strconv.Itoa(days) {
		return nil, planConflict
	}
	if !permanent && days == 0 {
		return nil, planConflict
	}
	if permanent && !p.x.Owned && days > 0 {
		return nil, forbidden
	}
	old := p.x.Version
	bin := p.detachWork(id)
	p.log(a.Name, id, "Removed "+bin.Item.Kind, 0)
	if err := p.persist(a); err != nil {
		return nil, err
	}
	if err := p.scrubWork(a, id); err != nil {
		return nil, err
	}
	if !permanent {
		if err := saveVersion(a.ctx, a.tx, p.x.owner, "projects", p.x.ID, "project-work", old, bin, true); err != nil {
			return nil, err
		}
	}
	return nil, nil
}
