package main

import (
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

type projectAttachment struct {
	Name, ID, Owner, Task string
}

func projectFileName(name string) bool {
	if strings.TrimSpace(name) != name || name == "" || len(name) > 170 || strings.ContainsAny(name, "/\\:\"*?<>|") || strings.HasPrefix(name, ".") || strings.IndexFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) }) >= 0 {
		return false
	}
	return slices.Contains([]string{".png", ".jpg", ".jpeg", ".webp", ".pdf", ".md", ".txt", ".csv", ".docx", ".xlsx", ".pptx", ".odt"}, strings.ToLower(filepath.Ext(name)))
}

func projectAttach(a appRequest, r *http.Request) (any, error) {
	var c struct {
		ID, Item, Name string
		Version        int
		Bytes          []byte
	}
	if e := decode(r, &c); e != nil {
		return nil, e
	}
	p, e := projectLoad(a, c.ID, c.Version)
	if e != nil {
		return nil, e
	}
	if len(c.Bytes) == 0 || len(c.Bytes) > 5<<20 || !projectFileName(c.Name) {
		return nil, bad("Choose an image, document, PDF, CSV or text file up to 5 MiB")
	}
	if p.task(c.Item) == nil || !p.edit(a.ID) && p.role(a.ID) != "Contributor" {
		return nil, missing
	}
	// Bytes stay in a private encrypted file record under the uploader's quota.
	// The only route to them rechecks current project membership every time.
	anchor, e := a.save(appItem{Kind: "project-file", Audience: "private", Parent: p.x.ID}, fields{"task": c.Item})
	if e != nil {
		return nil, e
	}
	if e = storeAppAsset(a, anchor.ID, "original", "application/octet-stream", c.Bytes); e != nil {
		return nil, e
	}
	p.Attachments = append(p.Attachments, projectAttachment{c.Name, anchor.ID, a.ID, c.Item})
	p.log(a.Name, c.Item, "Attached "+c.Name+" · "+p.task(c.Item).Title, 0)
	if e = p.persist(a); e != nil {
		return nil, e
	}
	return done, nil
}

func (p *projectRecord) attachment(a appRequest, c planCommand) (any, error) {
	at := slices.IndexFunc(p.Attachments, func(f projectAttachment) bool { return f.Task == c.Item && f.ID == c.Key })
	if at < 0 || (c.Item != "" && p.task(c.Item) == nil) {
		return nil, missing
	}
	item := p.Attachments[at]
	if c.Op == "detach" {
		if !p.x.Owned && a.ID != item.Owner {
			return nil, missing
		}
		if c.Values == nil {
			return planEditor("Remove "+item.Name+"?", planInput("confirm", "Remove for every project member", "select", "Keep", "Keep", "Remove")), nil
		}
		if c.Values["confirm"] != "Remove" {
			return nil, nil
		}
		if _, e := a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_item WHERE app='projects' AND kind='project-file' AND owner=$1 AND id=$2 AND parent=$3", item.Owner, item.ID, p.x.ID); e != nil {
			return nil, e
		}
		p.Attachments = slices.Delete(p.Attachments, at, at+1)
		p.log(a.Name, c.Item, "Removed attachment · "+item.Name, 0)
		return nil, p.persist(a)
	}
	var f appFile
	e := a.tx.QueryRowContext(a.ctx, `SELECT f.id,f.total,f.checksum FROM lifeos_file f
 JOIN lifeos_item i ON i.id=f.item AND i.owner=f.owner AND i.app=f.app
 WHERE f.app='projects' AND f.owner=$1 AND f.item=$2 AND i.parent=$3 AND i.kind='project-file' AND f.total=f.received AND f.checksum<>'' AND f.slot='original'`, item.Owner, item.ID, p.x.ID).Scan(&f.ID, &f.Size, &f.Checksum)
	if e != nil || f.Size > 5<<20 || !projectFileName(item.Name) {
		return nil, missing
	}
	a.ID = item.Owner
	body, checksum, e := a.readSealedParts(f, 5<<20)
	if e != nil {
		return nil, e
	}
	if f.Checksum != checksum {
		return nil, errors.New("project attachment checksum mismatch")
	}
	return fields{"archive": body, "filename": item.Name}, nil
}
