package model

import (
	"context"
	"database/sql"
	"errors"
	"lifeos/backend/internal/platform"
	"strings"
	"unicode/utf8"
)

type CinemaCollection struct {
	CoverStamp string   `json:"coverStamp,omitempty"`
	Manual     bool     `json:"-"`
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Revision   int      `json:"revision"`
	Items      []string `json:"items"`
	HasCover   bool     `json:"hasCover,omitempty"`
	CoverPhoto *[]byte  `json:"coverPhoto,omitempty"` // Omitted preserves, empty removes.
}

// The random staging directory distinguishes two downloads of the same torrent.
// Neither the raw torrent hash nor its name is needed for polling the library.
func CollectionKey(j TransferJob) string {
	return platform.Digest("cinema/collection/" + j.Dir + "/" + j.ID)
}

func collectionName(owner, id, name string) ([]byte, error) {
	return CinemaCrypt(owner, false, "collection/"+id, []byte(name), true)
}

func CollectionRevision(ctx context.Context, tx *sql.Tx, a CinemaActor) (int64, error) {
	var n int64
	err := tx.QueryRowContext(ctx, `SELECT coalesce(sum(c.revision),0)+
 coalesce((SELECT revision FROM cinema_layouts WHERE owner=$1 AND concealed=$2),0)+
 (SELECT coalesce(sum(o.version),0) FROM cinema_objects o WHERE o.owner=$1 AND o.concealed=$2 AND o.purpose='video' AND o.state='ready')
 FROM cinema_collections c WHERE c.owner=$1 AND EXISTS(SELECT FROM cinema_collection_items i JOIN cinema_objects o ON o.id=i.item WHERE i.collection=c.id AND o.owner=$1 AND o.concealed=$2)`, a.ID, a.Hidden()).Scan(&n)
	return n, err
}

func CinemaCollections(ctx context.Context, tx *sql.Tx, a CinemaActor) ([]CinemaCollection, int64, error) {
	if a.Restricted || a.Age < 18 {
		return nil, 0, nil
	}
	rev, e := CollectionRevision(ctx, tx, a)
	if e != nil || rev == 0 {
		return nil, rev, e
	}
	rows, e := tx.QueryContext(ctx, `SELECT c.id,c.name,c.revision,c.cover IS NOT NULL,coalesce(encode(sha256(c.cover),'hex'),''),c.custom_order,string_agg(o.id,',' ORDER BY i.position,o.id)
 FROM cinema_collections c JOIN cinema_collection_items i ON i.collection=c.id
 JOIN cinema_objects o ON o.id=i.item AND o.owner=c.owner
 WHERE c.owner=$1 AND o.concealed=$3 AND o.state='ready' AND o.purpose='video' AND o.age<=$2
 GROUP BY c.id ORDER BY c.changed DESC,c.id`, a.ID, a.Age, a.Hidden())
	if e != nil {
		return nil, 0, e
	}
	defer rows.Close()
	out := []CinemaCollection{}
	for rows.Next() {
		var result CinemaCollection
		var sealed []byte
		var ids string
		if e = rows.Scan(&result.ID, &sealed, &result.Revision, &result.HasCover, &result.CoverStamp, &result.Manual, &ids); e != nil {
			return nil, 0, e
		}
		// Object ids are server-generated base64url keys.
		result.Items = strings.Split(ids, ",")
		raw, e := CinemaCrypt(a.ID, a.Hidden(), "collection/"+result.ID, sealed, false)
		if e != nil {
			return nil, 0, e
		}
		result.Name = string(raw)
		out = append(out, result)
	}
	return out, rev, rows.Err()
}

// Only fetch a cover for a collection with a video the current profile can
// still see. Listing the library never downloads image data.
func ReadCollectionCover(ctx context.Context, tx *sql.Tx, a CinemaActor, id string) (any, error) {
	if a.Hidden() || a.Restricted || a.Age < 18 {
		return nil, platform.Forbidden
	}
	var sealed []byte
	err := tx.QueryRowContext(ctx, `SELECT c.cover FROM cinema_collections c
 WHERE c.owner=$1 AND c.id=$2 AND c.cover IS NOT NULL AND EXISTS(
 SELECT FROM cinema_collection_items i JOIN cinema_objects o ON o.id=i.item
 WHERE i.collection=c.id AND o.owner=c.owner AND o.purpose='video' AND o.state='ready' AND NOT o.concealed AND o.age<=$3)`, a.ID, id, a.Age).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platform.Missing
	}
	if err != nil {
		return nil, err
	}
	data, err := CinemaCrypt(a.ID, false, "cover/"+id, sealed, false)
	if err != nil {
		return nil, err
	}
	return platform.Fields{"image": data}, nil
}

func EditCinemaCollection(ctx context.Context, tx *sql.Tx, a CinemaActor, in CinemaCollection) error {
	if a.Hidden() || a.Restricted || a.Age < 18 {
		return platform.Forbidden
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || !utf8.ValidString(name) || len(name) > 1000 || len(in.Items) == 0 || len(in.Items) > 20000 {
		return platform.Bad("Check the collection name and videos")
	}
	var rev int
	e := tx.QueryRowContext(ctx, "SELECT revision FROM cinema_collections WHERE owner=$1 AND id=$2 FOR UPDATE", a.ID, in.ID).Scan(&rev)
	if errors.Is(e, sql.ErrNoRows) {
		return platform.Missing
	}
	if e != nil {
		return e
	}
	changed := platform.Problem{Code: 409, Text: "This collection changed. Reopen it to review its latest order."}
	if rev != in.Revision {
		return changed
	}
	var count int
	e = tx.QueryRowContext(ctx, `SELECT count(*) FROM cinema_collection_items i JOIN cinema_objects o ON o.id=i.item
 WHERE i.collection=$1 AND o.owner=$2 AND NOT o.concealed AND o.state='ready' AND o.age<=$3`, in.ID, a.ID, a.Age).Scan(&count)
	if e != nil {
		return e
	}
	if len(in.Items) != count {
		return changed
	}
	// Only a full permutation is accepted. Do not accept arbitrary object ids.
	q, e := tx.ExecContext(ctx, `UPDATE cinema_collection_items i SET position=s.rank
 FROM unnest($1::text[]) WITH ORDINALITY AS s(item,rank)
 JOIN cinema_objects o ON o.id=s.item AND o.owner=$3 AND NOT o.concealed AND o.state='ready' AND o.age<=$4
 WHERE i.collection=$2 AND i.item=s.item`, in.Items, in.ID, a.ID, a.Age)
	if e != nil {
		return e
	}
	if n, _ := q.RowsAffected(); n != int64(count) {
		return changed
	}
	sealed, e := collectionName(a.ID, in.ID, name)
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, "UPDATE cinema_collections SET name=$2,custom_order=true,revision=revision+1,changed=now() WHERE id=$1", in.ID, sealed)
	return e
}

// Older imports stored the collection name in each video's encrypted metadata.
// On the first edit, save the member's order separately without rewriting or
// sharing those titles. Lock in ID order to serialize edits from two screens.
func SaveManualCollection(ctx context.Context, tx *sql.Tx, a CinemaActor, in CinemaCollection) (string, error) {
	if a.Hidden() || a.Restricted || a.Age < 18 {
		return "", platform.Forbidden
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 1000 || !utf8.ValidString(name) || len(in.Items) == 0 || len(in.Items) > 20000 {
		return "", platform.Bad("Check the collection name and videos")
	}
	if _, e := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(42951083)"); e != nil {
		return "", e
	}
	layout, e := ReadLayout(ctx, tx, a)
	if e != nil {
		return "", e
	}
	used := cinemaAssigned(layout)
	for _, id := range in.Items {
		if used[id] {
			return "", platform.Problem{Code: 409, Text: "A selected video already belongs to a collection"}
		}
	}
	rows, e := tx.QueryContext(ctx, `SELECT id FROM cinema_objects WHERE owner=$1 AND id=ANY($2)
 AND purpose='video' AND state='ready' AND NOT concealed AND age<=$3 ORDER BY id FOR UPDATE`, a.ID, in.Items, a.Age)
	if e != nil {
		return "", e
	}
	count := 0
	for rows.Next() {
		count++
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return "", e
	}
	if count != len(in.Items) {
		return "", platform.Missing
	}
	var taken bool
	if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM cinema_collection_items WHERE item=ANY($1))", in.Items).Scan(&taken); e != nil {
		return "", e
	}
	if taken {
		return "", platform.Problem{Code: 409, Text: "This collection changed. Open it again for the latest order."}
	}
	id := platform.RandomID()
	sealed, e := collectionName(a.ID, id, name)
	if e != nil {
		return "", e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO cinema_collections(id,owner,name,custom_order,phase) VALUES($1,$2,$3,true,'done')", id, a.ID, sealed); e != nil {
		return "", e
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO cinema_collection_items(collection,item,position)
 SELECT $1,item,rank FROM unnest($2::text[]) WITH ORDINALITY s(item,rank)`, id, in.Items)
	return id, e
}

// Overrides take precedence over original collections. A package must never
// create an invisible second membership for a manually organized video.
func cinemaAssigned(l CinemaLayout) map[string]bool {
	used := map[string]bool{}
	for _, g := range l.Groups {
		for _, id := range g.Items {
			used[id] = true
		}
	}
	return used
}

func CinemaPackageIDs(ctx context.Context, tx *sql.Tx, a CinemaActor) (any, error) {
	if a.Hidden() || a.Restricted || a.Age < 18 {
		return nil, platform.Forbidden
	}
	l, e := ReadLayout(ctx, tx, a)
	if e != nil {
		return nil, e
	}
	used := cinemaAssigned(l)
	rows, e := tx.QueryContext(ctx, `SELECT id FROM cinema_objects o WHERE owner=$1 AND NOT concealed AND age<=$2 AND state='ready' AND purpose='video'
 AND NOT EXISTS(SELECT FROM cinema_collection_items i WHERE i.item=o.id) ORDER BY id`, a.ID, a.Age)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if e := rows.Scan(&id); e != nil {
			return nil, e
		}
		if !used[id] {
			ids = append(ids, id)
		}
	}
	return platform.Fields{"ids": ids}, rows.Err()
}
