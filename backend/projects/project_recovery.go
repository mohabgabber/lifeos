package projects

import (
	"database/sql"
	"encoding/json"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	projectsmodel "lifeos/backend/projects/model"
	"slices"
	"strconv"
	"time"
)

func (p *ProjectRecord) detachWork(id string) projectsmodel.RemovedWork {
	var entry projectsmodel.RemovedWork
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

func (p *ProjectRecord) reattachWork(bin projectsmodel.RemovedWork) error {
	t := bin.Item
	if !t.Work() || p.Task(t.ID) != nil {
		return dailymodel.PlanConflict
	}
	if p.Task(t.Parent) == nil {
		t.Parent = ""
	}
	if p.Task(t.Dependency) == nil {
		t.Dependency = ""
	}
	if p.Role(t.Assignee) == "" {
		t.Assignee = ""
	}
	if p.Role(t.Reviewer) == "" {
		t.Reviewer = ""
	}
	if t.Successor != "" && p.Task(t.Successor) == nil {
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
		if p.Role(f.Member) != "" && !slices.Contains(p.Focus, f) {
			p.Focus = append(p.Focus, f)
		}
	}
	return nil
}

func (p ProjectRecord) retention(a platform.AppRequest) (int, error) {
	var days int
	err := a.Tx.QueryRowContext(a.Ctx, "SELECT coalesce((SELECT days FROM lifeos_record_history_policy WHERE member=$1),30)", p.X.Owner).Scan(&days)
	return days, err
}

func (p ProjectRecord) recycleBin(a platform.AppRequest) (any, error) {
	days, err := p.retention(a)
	if err != nil {
		return nil, err
	}
	items := []platform.Fields{}
	if days > 0 {
		rows, e := a.Tx.QueryContext(a.Ctx, `SELECT id,created,body FROM lifeos_record_history
 WHERE app='projects' AND kind='project-work' AND removed AND member=$1 AND item=$2 AND created>now()-make_interval(days=>$3)
 ORDER BY created DESC LIMIT 200`, p.X.Owner, p.X.ID, days)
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
			raw, err := platform.AppSeal("projects", p.X.Owner, "recycle/"+id, body, false)
			if err != nil {
				return nil, err
			}
			var entry projectsmodel.RemovedWork
			if err = json.Unmarshal(raw, &entry); err != nil {
				return nil, err
			}
			items = append(items, platform.Fields{"id": id, "item": entry.Item.ID, "title": entry.Item.Title, "kind": entry.Item.Kind, "expires": at.UTC().AddDate(0, 0, days)})
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
	}
	return platform.Fields{"items": items, "days": days, "owner": p.X.Owned, "version": p.X.Version}, nil
}

func (p *ProjectRecord) recoverWork(a platform.AppRequest, c dailymodel.PlanCommand) error {
	restore := c.Op == "restoreWork"
	if !p.Edit(a.ID) || !restore && !p.X.Owned || c.Values["confirm"] != c.Op || !dailymodel.DailyKey.MatchString(c.Item) {
		return platform.Forbidden
	}
	days, e := p.retention(a)
	if e != nil {
		return e
	}
	var body []byte
	e = a.Tx.QueryRowContext(a.Ctx, `DELETE FROM lifeos_record_history WHERE app='projects' AND member=$1 AND item=$2 AND kind='project-work' AND id=$3 AND removed
 AND created>now()-make_interval(days=>$4) RETURNING body`, p.X.Owner, p.X.ID, c.Item, days).Scan(&body)
	if e == sql.ErrNoRows {
		return platform.Missing
	}
	if e != nil {
		return e
	}
	if restore {
		data, err := platform.AppSeal("projects", p.X.Owner, "recycle/"+c.Item, body, false)
		if err != nil {
			return err
		}
		var bin projectsmodel.RemovedWork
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
	return p.Persist(a)
}

// Older project versions must not offer a second recovery path after the
// owner's retention period or a permanent deletion. Retain unrelated edits.
func (p ProjectRecord) scrubWork(a platform.AppRequest, item string) error {
	rows, e := a.Tx.QueryContext(a.Ctx, `SELECT id,body FROM lifeos_record_history WHERE app='projects' AND member=$1 AND item=$2 AND kind='project' FOR UPDATE`, p.X.Owner, p.X.ID)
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
		data, err := platform.AppSeal("projects", p.X.Owner, "recycle/"+id, body, false)
		if err != nil {
			return err
		}
		var old ProjectRecord
		if e = json.Unmarshal(data, &old.ProjectData); e != nil {
			return e
		}
		if old.Task(item) == nil {
			continue
		}
		old.detachWork(item)
		raw, err := json.Marshal(old.ProjectData)
		if err != nil {
			return err
		}
		changes[id], err = platform.AppSeal("projects", p.X.Owner, "recycle/"+id, raw, true)
		if err != nil {
			return err
		}
	}
	if e = rows.Err(); e != nil {
		return e
	}
	for id, body := range changes {
		if _, e = a.Tx.ExecContext(a.Ctx, "UPDATE lifeos_record_history SET body=$2 WHERE id=$1", id, body); e != nil {
			return e
		}
	}
	return nil
}

func (p *ProjectRecord) discardWork(a platform.AppRequest, id string, permanent bool, expected string) (any, error) {
	days, err := p.retention(a)
	if err != nil {
		return nil, err
	}
	if expected != "" && expected != strconv.Itoa(days) {
		return nil, dailymodel.PlanConflict
	}
	if !permanent && days == 0 {
		return nil, dailymodel.PlanConflict
	}
	if permanent && !p.X.Owned && days > 0 {
		return nil, platform.Forbidden
	}
	old := p.X.Version
	bin := p.detachWork(id)
	p.log(a.Name, id, "Removed "+bin.Item.Kind, 0)
	if err := p.Persist(a); err != nil {
		return nil, err
	}
	if err := p.scrubWork(a, id); err != nil {
		return nil, err
	}
	if !permanent {
		if err := platform.SaveVersion(a.Ctx, a.Tx, p.X.Owner, "projects", p.X.ID, "project-work", old, bin, true); err != nil {
			return nil, err
		}
	}
	return nil, nil
}
