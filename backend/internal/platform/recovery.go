package platform

import (
	"context"
	"database/sql"
	"encoding/json"
)

func SaveVersion(ctx context.Context, tx *sql.Tx, owner, app, id, kind string, rev int, data any, removed bool) error {
	raw, e := json.Marshal(data)
	if e != nil {
		return e
	}
	key := RandomID()
	body, e := AppSeal(app, owner, "recycle/"+key, raw, true)
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO lifeos_record_history(id,app,member,kind,item,revision,body,removed)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8 WHERE coalesce((SELECT days FROM lifeos_record_history_policy WHERE member=$3),30)>0`, key, app, owner, kind, id, rev, body, removed)
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, `DELETE FROM lifeos_record_history WHERE id IN (SELECT id FROM lifeos_record_history WHERE app=$1 AND member=$2 AND item=$3 AND NOT removed ORDER BY created DESC OFFSET 15)`, app, owner, id)
	return e
}

func (a AppRequest) PreviousVersion(x AppItem, removed bool) error {
	if x.Version < 1 || x.Owner != "" && x.Owner != a.ID || !(a.App == "projects" && x.Kind == "project" || a.App == "music" && x.Kind == "playlist" || a.App == "learning" && x.Kind == "course") {
		return nil
	}
	prev, e := a.Get(x.ID, true)
	if e != nil {
		return e
	}
	if prev.Version != x.Version || !prev.Owned {
		return Problem{409, "Reload before editing this version"}
	}
	return SaveVersion(a.Ctx, a.Tx, a.ID, a.App, prev.ID, prev.Kind, prev.Version, prev.Data, removed)
}
