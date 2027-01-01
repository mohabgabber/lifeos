package platform

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

type AppItem struct {
	Award    *StudyAward        `json:"studyAward,omitempty"`
	ID       string             `json:"id"`
	Kind     string             `json:"kind"`
	Parent   string             `json:"parent,omitempty"`
	Audience string             `json:"audience"`
	Version  int                `json:"version"`
	Owned    bool               `json:"owned"`
	Created  time.Time          `json:"created"`
	Changed  time.Time          `json:"changed"`
	Data     json.RawMessage    `json:"data"`
	Files    map[string]AppFile `json:"files,omitempty"`
	Owner    string             `json:"-"`
}

const AppItemQuery = `SELECT i.id,i.kind,i.parent,i.audience,i.revision,i.owner,i.created,i.changed,i.payload
 FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active
 WHERE i.app=$1 AND (i.owner=$2 OR i.audience<>'private')`

func (a AppRequest) ReadItem(row interface{ Scan(...any) error }) (AppItem, error) {
	var x AppItem
	var raw []byte
	err := row.Scan(&x.ID, &x.Kind, &x.Parent, &x.Audience, &x.Version, &x.Owner, &x.Created, &x.Changed, &raw)
	if err != nil {
		return x, err
	}
	x.Owned = x.Owner == a.ID
	x.Data, err = AppSeal(a.App, x.Owner, "item/"+x.ID+"/"+x.Kind, raw, false)
	return x, err
}

func (a AppRequest) Get(id string, lock bool) (AppItem, error) {
	suffix := " AND i.id=$3"
	if lock {
		suffix += " FOR UPDATE OF i"
	}
	return a.ReadItem(a.Tx.QueryRowContext(a.Ctx, AppItemQuery+suffix, a.App, a.ID, id))
}

func (a AppRequest) Items(kinds []string, cursor string) ([]AppItem, string, error) {
	return a.ItemPage(kinds, cursor, 100)
}

// Large catalogs can amortize follow-up round trips without delaying the first page.
func (a AppRequest) ItemPage(kinds []string, cursor string, size int) ([]AppItem, string, error) {
	rows, err := a.Tx.QueryContext(a.Ctx, AppItemQuery+" AND i.id>$3 AND i.kind=ANY($4) ORDER BY i.id LIMIT $5", a.App, a.ID, cursor, kinds, size+1)
	if err != nil {
		return nil, "", err
	}
	return a.ScanPage(rows, size)
}

func (a AppRequest) ScanPage(rows *sql.Rows, size int) ([]AppItem, string, error) {
	defer rows.Close()
	data := []AppItem{}
	idx := map[string]int{}
	ids := []string{}
	next := ""
	for rows.Next() {
		if len(data) >= size {
			next = ids[size-1]
			break
		}
		x, e := a.ReadItem(rows)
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
	files, err := a.Tx.QueryContext(a.Ctx, "SELECT item,id,slot,mime,total,received,checksum FROM lifeos_file WHERE app=$1 AND item=ANY($2) AND (checksum<>'' OR owner=$3)", a.App, ids, a.ID)
	if err != nil {
		return nil, "", err
	}
	defer files.Close()
	for files.Next() {
		var f AppFile
		var id string
		if err = files.Scan(&id, &f.ID, &f.Slot, &f.Mime, &f.Size, &f.Received, &f.Checksum); err != nil {
			return nil, "", err
		}
		x := &data[idx[id]]
		if x.Files == nil {
			x.Files = map[string]AppFile{}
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

func (a AppRequest) Save(x AppItem, payload any) (AppItem, error) {
	if !slices.Contains([]string{"private", "household", "collaborative"}, x.Audience) {
		return x, Bad("Choose an audience")
	}
	if x.ID == "" {
		x.ID = RandomID()
	}
	if x.Owner == "" {
		x.Owner = a.ID
	}
	if x.Owner != a.ID && x.Audience != "collaborative" {
		return x, Forbidden
	}
	if e := a.PreviousVersion(x, false); e != nil {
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
		return x, Problem{413, "Choose a smaller record"}
	}
	raw, err := AppSeal(a.App, x.Owner, "item/"+x.ID+"/"+x.Kind, data, true)
	if err != nil {
		return x, err
	}
	if x.Version == 0 {
		if x.Owner != a.ID {
			return x, Forbidden
		}
		err = a.Tx.QueryRowContext(a.Ctx, `INSERT INTO lifeos_item(app,id,owner,kind,parent,audience,payload) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING RETURNING revision,created,changed`, a.App, x.ID, x.Owner, x.Kind, x.Parent, x.Audience, raw).Scan(&x.Version, &x.Created, &x.Changed)
	} else {
		err = a.Tx.QueryRowContext(a.Ctx, `UPDATE lifeos_item SET audience=$6,payload=$7,revision=revision+1,changed=clock_timestamp()
   WHERE app=$1 AND id=$2 AND owner=$3 AND kind=$4 AND revision=$5 AND (owner=$8 OR (audience='collaborative' AND $6='collaborative'))
   RETURNING revision,created,changed`, a.App, x.ID, x.Owner, x.Kind, x.Version, x.Audience, raw, a.ID).Scan(&x.Version, &x.Created, &x.Changed)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return x, Problem{409, "This item changed on another device. Reload before saving."}
	}
	x.Data = data
	x.Owned = x.Owner == a.ID
	if err == nil && x.Owned {
		err = a.WriteReceipt()
	}
	return x, err
}

func (a AppRequest) Personal(kind, parent string) (AppItem, error) {
	return a.personalItem(kind, parent, true)
}

// Report readers need only the latest committed value. Never save a snapshot:
// writers use personal to serialize creation and hold the row until commit.
func (a AppRequest) PersonalSnapshot(kind, parent string) (AppItem, error) {
	return a.personalItem(kind, parent, false)
}

func (a AppRequest) personalItem(kind, parent string, lock bool) (AppItem, error) {
	key, err := AppProof(a.App, a.ID, "personal/"+kind, parent)
	if err != nil {
		return AppItem{}, err
	}
	id := Digest(key)
	if lock {
		if _, err = a.Tx.ExecContext(a.Ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,127))", id); err != nil {
			return AppItem{}, err
		}
	}
	x, e := a.Get(id, lock)
	if errors.Is(e, sql.ErrNoRows) {
		return AppItem{ID: id, Kind: kind, Parent: parent, Audience: "private", Owned: true, Owner: a.ID}, nil
	}
	return x, e
}

func (a AppRequest) Erase(id string, version int) error {
	result, err := a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_item WHERE app=$1 AND owner=$2 AND id=$3 AND revision=$4", a.App, a.ID, id, version)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return Problem{409, "Reload the item before deleting it"}
	}
	return a.WriteReceipt()
}

func (a AppRequest) Usage() (int64, error) {
	var used int64
	err := a.Tx.QueryRowContext(a.Ctx, "SELECT coalesce(sum(total),0) FROM lifeos_file WHERE app=$1 AND owner=$2", a.App, a.ID).Scan(&used)
	return used, err
}
