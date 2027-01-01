package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

type appItem struct {
	Award    *studyAward        `json:"studyAward,omitempty"`
	ID       string             `json:"id"`
	Kind     string             `json:"kind"`
	Parent   string             `json:"parent,omitempty"`
	Audience string             `json:"audience"`
	Version  int                `json:"version"`
	Owned    bool               `json:"owned"`
	Created  time.Time          `json:"created"`
	Changed  time.Time          `json:"changed"`
	Data     json.RawMessage    `json:"data"`
	Files    map[string]appFile `json:"files,omitempty"`
	owner    string
}

const appItemQuery = `SELECT i.id,i.kind,i.parent,i.audience,i.revision,i.owner,i.created,i.changed,i.payload
 FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active
 WHERE i.app=$1 AND (i.owner=$2 OR i.audience<>'private')`

func (a appRequest) readItem(row interface{ Scan(...any) error }) (appItem, error) {
	var x appItem
	var raw []byte
	err := row.Scan(&x.ID, &x.Kind, &x.Parent, &x.Audience, &x.Version, &x.owner, &x.Created, &x.Changed, &raw)
	if err != nil {
		return x, err
	}
	x.Owned = x.owner == a.ID
	x.Data, err = appSeal(a.App, x.owner, "item/"+x.ID+"/"+x.Kind, raw, false)
	return x, err
}

func (a appRequest) get(id string, lock bool) (appItem, error) {
	suffix := " AND i.id=$3"
	if lock {
		suffix += " FOR UPDATE OF i"
	}
	return a.readItem(a.tx.QueryRowContext(a.ctx, appItemQuery+suffix, a.App, a.ID, id))
}
func (a appRequest) items(kinds []string, cursor string) ([]appItem, string, error) {
	return a.itemPage(kinds, cursor, 100)
}

// Large catalogs can amortize follow-up round trips without delaying the first page.
func (a appRequest) itemPage(kinds []string, cursor string, size int) ([]appItem, string, error) {
	rows, err := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.id>$3 AND i.kind=ANY($4) ORDER BY i.id LIMIT $5", a.App, a.ID, cursor, kinds, size+1)
	if err != nil {
		return nil, "", err
	}
	return a.scanPage(rows, size)
}
func (a appRequest) scanPage(rows *sql.Rows, size int) ([]appItem, string, error) {
	defer rows.Close()
	data := []appItem{}
	idx := map[string]int{}
	ids := []string{}
	next := ""
	for rows.Next() {
		if len(data) >= size {
			next = ids[size-1]
			break
		}
		x, e := a.readItem(rows)
		if e != nil {
			return nil, "", e
		}
		idx[x.ID] = len(data)
		ids = append(ids, x.ID)
		data = append(data, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	if len(ids) == 0 {
		return data, next, nil
	}
	files, err := a.tx.QueryContext(a.ctx, "SELECT item,id,slot,mime,total,received,checksum FROM lifeos_file WHERE app=$1 AND item=ANY($2) AND (checksum<>'' OR owner=$3)", a.App, ids, a.ID)
	if err != nil {
		return nil, "", err
	}
	defer files.Close()
	for files.Next() {
		var f appFile
		var id string
		if err = files.Scan(&id, &f.ID, &f.Slot, &f.Mime, &f.Size, &f.Received, &f.Checksum); err != nil {
			return nil, "", err
		}
		x := &data[idx[id]]
		if x.Files == nil {
			x.Files = map[string]appFile{}
		}
		key := f.Slot
		if f.Checksum == "" {
			key += "-pending"
		}
		if !x.Owned {
			f.Checksum = ""
		}
		x.Files[key] = f
	}
	return data, next, files.Err()
}
func (a appRequest) save(x appItem, payload any) (appItem, error) {
	if !slices.Contains([]string{"private", "household", "collaborative"}, x.Audience) {
		return x, bad("Choose an audience")
	}
	if x.ID == "" {
		x.ID = randomID()
	}
	if x.owner == "" {
		x.owner = a.ID
	}
	if x.owner != a.ID && x.Audience != "collaborative" {
		return x, forbidden
	}
	if e := a.previousVersion(x, false); e != nil {
		return x, e
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return x, err
	}
	limit := 1 << 20
	if a.App == "learning" && x.Kind == "snapshot" {
		limit = 16 << 20
	}
	if len(data) > limit {
		return x, problem{413, "Choose a smaller record"}
	}
	raw, err := appSeal(a.App, x.owner, "item/"+x.ID+"/"+x.Kind, data, true)
	if err != nil {
		return x, err
	}
	if x.Version == 0 {
		if x.owner != a.ID {
			return x, forbidden
		}
		err = a.tx.QueryRowContext(a.ctx, `INSERT INTO lifeos_item(app,id,owner,kind,parent,audience,payload) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING RETURNING revision,created,changed`, a.App, x.ID, x.owner, x.Kind, x.Parent, x.Audience, raw).Scan(&x.Version, &x.Created, &x.Changed)
	} else {
		err = a.tx.QueryRowContext(a.ctx, `UPDATE lifeos_item SET audience=$6,payload=$7,revision=revision+1,changed=clock_timestamp()
   WHERE app=$1 AND id=$2 AND owner=$3 AND kind=$4 AND revision=$5 AND (owner=$8 OR (audience='collaborative' AND $6='collaborative'))
   RETURNING revision,created,changed`, a.App, x.ID, x.owner, x.Kind, x.Version, x.Audience, raw, a.ID).Scan(&x.Version, &x.Created, &x.Changed)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return x, problem{409, "This item changed on another device. Reload before saving."}
	}
	x.Data = data
	x.Owned = x.owner == a.ID
	if err == nil && x.Owned {
		err = a.writeReceipt()
	}
	return x, err
}
func (a appRequest) personal(kind, parent string) (appItem, error) {
	return a.personalItem(kind, parent, true)
}

// Report readers need only the latest committed value. Never save a snapshot:
// writers use personal to serialize creation and hold the row until commit.
func (a appRequest) personalSnapshot(kind, parent string) (appItem, error) {
	return a.personalItem(kind, parent, false)
}

func (a appRequest) personalItem(kind, parent string, lock bool) (appItem, error) {
	key, err := appProof(a.App, a.ID, "personal/"+kind, parent)
	if err != nil {
		return appItem{}, err
	}
	id := digest(key)
	if lock {
		if _, err = a.tx.ExecContext(a.ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,127))", id); err != nil {
			return appItem{}, err
		}
	}
	x, e := a.get(id, lock)
	if errors.Is(e, sql.ErrNoRows) {
		return appItem{ID: id, Kind: kind, Parent: parent, Audience: "private", Owned: true, owner: a.ID}, nil
	}
	return x, e
}
func (a appRequest) erase(id string, version int) error {
	result, err := a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_item WHERE app=$1 AND owner=$2 AND id=$3 AND revision=$4", a.App, a.ID, id, version)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return problem{409, "Reload the item before deleting it"}
	}
	return a.writeReceipt()
}
func (a appRequest) usage() (int64, error) {
	var used int64
	err := a.tx.QueryRowContext(a.ctx, "SELECT coalesce(sum(total),0) FROM lifeos_file WHERE app=$1 AND owner=$2", a.App, a.ID).Scan(&used)
	return used, err
}
