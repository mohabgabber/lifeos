package projects

import (
	"errors"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	projectsmodel "lifeos/backend/projects/model"
	"net/http"
	"slices"
)

func projectAttach(a platform.AppRequest, r *http.Request) (any, error) {
	var c struct {
		ID, Item, Name string
		Version        int
		Bytes          []byte
	}
	if e := platform.Decode(r, &c); e != nil {
		return nil, e
	}
	p, e := projectLoad(a, c.ID, c.Version)
	if e != nil {
		return nil, e
	}
	if len(c.Bytes) == 0 || len(c.Bytes) > 5<<20 || !projectsmodel.ProjectFileName(c.Name) {
		return nil, platform.Bad("Choose an image, document, PDF, CSV or text file up to 5 MiB")
	}
	if p.Task(c.Item) == nil || !p.Edit(a.ID) && p.Role(a.ID) != "Contributor" {
		return nil, platform.Missing
	}
	// Bytes stay in a private encrypted file record under the uploader's quota.
	// The only route to them rechecks current project membership every time.
	anchor, e := a.Save(platform.AppItem{Kind: "project-file", Audience: "private", Parent: p.X.ID}, platform.Fields{"task": c.Item})
	if e != nil {
		return nil, e
	}
	if e = platform.StoreAppAsset(a, anchor.ID, "original", "application/octet-stream", c.Bytes); e != nil {
		return nil, e
	}
	p.Attachments = append(p.Attachments, projectsmodel.ProjectAttachment{Name: c.Name, ID: anchor.ID, Owner: a.ID, Task: c.Item})
	p.log(a.Name, c.Item, "Attached "+c.Name+" · "+p.Task(c.Item).Title, 0)
	if e = p.Persist(a); e != nil {
		return nil, e
	}
	return platform.Done, nil
}

func (p *ProjectRecord) attachment(a platform.AppRequest, c dailymodel.PlanCommand) (any, error) {
	at := slices.IndexFunc(p.Attachments, func(f projectsmodel.ProjectAttachment) bool { return f.Task == c.Item && f.ID == c.Key })
	if at < 0 || (c.Item != "" && p.Task(c.Item) == nil) {
		return nil, platform.Missing
	}
	item := p.Attachments[at]
	if c.Op == "detach" {
		if !p.X.Owned && a.ID != item.Owner {
			return nil, platform.Missing
		}
		if c.Values == nil {
			return dailymodel.PlanEditor("Remove "+item.Name+"?", dailymodel.PlanInput("confirm", "Remove for every project member", "select", "Keep", "Keep", "Remove")), nil
		}
		if c.Values["confirm"] != "Remove" {
			return nil, nil
		}
		if _, e := a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_item WHERE app='projects' AND kind='project-file' AND owner=$1 AND id=$2 AND parent=$3", item.Owner, item.ID, p.X.ID); e != nil {
			return nil, e
		}
		p.Attachments = slices.Delete(p.Attachments, at, at+1)
		p.log(a.Name, c.Item, "Removed attachment · "+item.Name, 0)
		return nil, p.Persist(a)
	}
	var f platform.AppFile
	e := a.Tx.QueryRowContext(a.Ctx, `SELECT f.id,f.total,f.checksum FROM lifeos_file f
 JOIN lifeos_item i ON i.id=f.item AND i.owner=f.owner AND i.app=f.app
 WHERE f.app='projects' AND f.owner=$1 AND f.item=$2 AND i.parent=$3 AND i.kind='project-file' AND f.total=f.received AND f.checksum<>'' AND f.slot='original'`, item.Owner, item.ID, p.X.ID).Scan(&f.ID, &f.Size, &f.Checksum)
	if e != nil || f.Size > 5<<20 || !projectsmodel.ProjectFileName(item.Name) {
		return nil, platform.Missing
	}
	a.ID = item.Owner
	body, checksum, e := a.ReadSealedParts(f, 5<<20)
	if e != nil {
		return nil, e
	}
	if f.Checksum != checksum {
		return nil, errors.New("project attachment checksum mismatch")
	}
	return platform.Fields{"archive": body, "filename": item.Name}, nil
}
