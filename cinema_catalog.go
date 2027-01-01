package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const cinemaChunk = 1 << 20

type cinemaChapter struct {
	Name    string  `json:"name"`
	Seconds float64 `json:"seconds"`
}

type cinemaMeta struct {
	Title       string          `json:"title"`
	Alternate   string          `json:"alternate,omitempty"`
	Kind        string          `json:"kind"`
	Year        int             `json:"year,omitempty"`
	Description string          `json:"description,omitempty"`
	Genre       string          `json:"genre,omitempty"`
	Cast        string          `json:"cast,omitempty"`
	Country     string          `json:"country,omitempty"`
	Language    string          `json:"language,omitempty"`
	Tags        string          `json:"tags,omitempty"`
	Folder      string          `json:"folder,omitempty"`
	Collection  string          `json:"collection,omitempty"`
	Edition     string          `json:"edition,omitempty"`
	Series      string          `json:"series,omitempty"`
	Season      int             `json:"season,omitempty"`
	Episode     int             `json:"episode,omitempty"`
	Age         int             `json:"age"`
	Rating      float64         `json:"rating,omitempty"`
	Poster      string          `json:"poster,omitempty"`
	Backdrop    string          `json:"backdrop,omitempty"`
	Captions    []string        `json:"captions,omitempty"`
	Audio       []string        `json:"audio,omitempty"`
	Chapters    []cinemaChapter `json:"chapters,omitempty"`
}

func (m cinemaMeta) validate() error {
	if strings.TrimSpace(m.Title) == "" || len(m.Title) > 512 || len(m.Description) > 8000 || len(m.Cast) > 3000 || len(m.Tags) > 1500 || m.Rating < 0 || m.Rating > 10 || m.Age < 0 || m.Age > 18 || m.Year < 0 || m.Year > 9999 || m.Season < 0 || m.Episode < 0 || len(m.Audio) > 12 || len(m.Captions) > 30 || len(m.Chapters) > 150 {
		return bad("Check the title details, rating and age restriction")
	}
	for _, s := range []string{m.Alternate, m.Genre, m.Country, m.Language, m.Folder, m.Collection, m.Series, m.Edition} {
		if len(s) > 1000 {
			return bad("Shorten the title details")
		}
	}
	if !slices.Contains([]string{"Film", "Series", "Episode", "Documentary", "Home video", "Album", "Extra"}, m.Kind) {
		return bad("Choose a supported title type")
	}
	last := -1.0
	for _, c := range m.Chapters {
		if c.Seconds <= last || c.Seconds < 0 || len(c.Name) > 180 || strings.TrimSpace(c.Name) == "" {
			return bad("Add chapter names in time order")
		}
		last = c.Seconds
	}
	return nil
}
func (m cinemaMeta) attachments() map[string][]string {
	return map[string][]string{"poster": {m.Poster}, "backdrop": {m.Backdrop}, "captions": m.Captions, "audio": m.Audio}
}

type cinemaProgress struct {
	Caption       string `json:"caption,omitempty"`
	CaptionCut    string `json:"captionCut,omitempty"`
	CaptionEdited int64  `json:"captionEdited,omitempty"`

	Timing        map[string]cinemaAlignment `json:"timing,omitempty"`
	SkipMode      string                     `json:"skipMode,omitempty"`
	CaptionOffset float64                    `json:"captionOffset,omitempty"`
	PlaylistOrder map[string]int             `json:"playlistOrder,omitempty"`
	Position      float64                    `json:"position"`
	Duration      float64                    `json:"duration"`
	Watched       bool                       `json:"watched"`
	Favorite      bool                       `json:"favorite"`
	Watchlist     bool                       `json:"watchlist"`
	Rating        int                        `json:"rating"`
	Playlists     []string                   `json:"playlists"`
	PlayedAt      *time.Time                 `json:"playedAt,omitempty"`
}
type cinemaTitle struct {
	Findings *cinemaFindings   `json:"findings,omitempty"`
	ID       string            `json:"id"`
	Owned    bool              `json:"owned"`
	Shared   bool              `json:"shared"`
	Purpose  string            `json:"purpose"`
	Mime     string            `json:"mime"`
	Size     int64             `json:"size"`
	Received int64             `json:"received"`
	Created  time.Time         `json:"created"`
	Version  int               `json:"version"`
	State    string            `json:"state"`
	Checksum string            `json:"checksum,omitempty"`
	Metadata cinemaMeta        `json:"metadata"`
	Progress cinemaProgress    `json:"progress"`
	Tracks   map[string]string `json:"tracks,omitempty"`
	Quality  map[string]string `json:"quality,omitempty"`
	owner    string
}
type cinemaInput struct {
	OfflineIDs  []string         `json:"offlineIDs"`
	Connect     *connectInput    `json:"connect"`
	Room        roomCommand      `json:"room"`
	Operation   string           `json:"operation"`
	SeasonArt   string           `json:"seasonArt"`
	Shelf       cinemaShelf      `json:"shelf"`
	Options     cinemaOptions    `json:"options"`
	Artwork     string           `json:"artwork"`
	YouTube     youtubeInput     `json:"youtube"`
	Collection  cinemaCollection `json:"collection"`
	Transfer    transferAction   `json:"transfer"`
	Quality     string           `json:"quality"`
	Source      string           `json:"source"`
	Path        string           `json:"path"`
	ID          string           `json:"id"`
	Asset       string           `json:"asset"`
	Purpose     string           `json:"purpose"`
	Metadata    cinemaMeta       `json:"metadata"`
	Progress    cinemaProgress   `json:"progress"`
	Version     int              `json:"version"`
	Shared      bool             `json:"shared"`
	Confirm     bool             `json:"confirm"`
	Playing     bool             `json:"playing"`
	Viewed      [][2]int64       `json:"viewed,omitempty"`
	Size        int64            `json:"size"`
	Fingerprint string           `json:"fingerprint"`
	Checksum    string           `json:"checksum"`
	Cursor      string           `json:"cursor"`
}

func (s *server) cinemaRequest(_ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	action := strings.TrimPrefix(r.URL.Path, cinemaRoot)
	var in cinemaInput
	var data []byte
	var offset int64
	var err error
	if action == "chunk" {
		in.ID = r.Header.Get("X-Upload")
		offset, err = strconv.ParseInt(r.Header.Get("X-Offset"), 10, 64)
		if err != nil || offset < 0 || offset%cinemaChunk != 0 {
			return nil, bad("Invalid upload position")
		}
		data, err = io.ReadAll(r.Body)
		if err != nil || len(data) < 1 || len(data) > cinemaChunk {
			return nil, bad("Send up to one MiB per part")
		}
	} else if err = decode(r, &in); err != nil {
		return nil, err
	}
	proof := ""
	switch r.Header.Get("X-Cinema-Scope") {
	case "library":
		if r.Header.Get("X-Cinema-Grant") != "" {
			return nil, forbidden
		}
	case "personal":
		if r.Header.Get("X-Cinema-Grant") == "" {
			return nil, cinemaLocked
		}
		proof = digest(r.Header.Get("X-Cinema-Grant"))
	default:
		return nil, forbidden
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	a, err := cinemaMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if err = a.authorize(ctx, tx, proof); err != nil {
		return nil, err
	}
	// Keep household-only commands outside a private library session.
	if a.hidden() && (in.Shared || action == "room" || (action == "layout" && in.Operation == "share")) {
		return nil, forbidden
	}
	var result any = done
	switch action {
	case "room":
		if a.hidden() {
			return nil, forbidden
		}
		if in.Room.Action == "resolve" {
			x, e := cinemaOne(ctx, tx, a, in.Room.Item, false)
			if e != nil || x.Purpose != "video" || !x.Shared || x.State != "ready" {
				return nil, missing
			}
			result = fields{"media": x}
			break
		}
		result, err = mediaRoom("cinema", a.ID, a.Name, a.session, in.Room, func(id string) bool {
			x, e := cinemaOne(ctx, tx, a, id, false)
			return e == nil && x.Purpose == "video" && x.State == "ready" && x.Shared
		})
		if err == nil && in.Room.Action == "invite" {
			err = inviteHousehold(ctx, tx, "cinema", a.ID, in.Room.Code)
		}
	case "youtube":
		if a.age < 18 {
			return nil, forbidden
		}
		result, err = manageScopedImports(appRequest{ctx, tx, appSession{member: a.member, App: "cinema", Quota: a.quota}}, in.YouTube, a.hidden())
	case "thumbnail":
		if in.Operation == "preview" {
			if a.hidden() || in.Progress.Position < 0 || in.Progress.Position > 864000 {
				return nil, forbidden
			}
			x, e := cinemaOne(ctx, tx, a, in.ID, false)
			if e != nil || x.Version != in.Version || x.State != "ready" || x.Purpose != "video" {
				return nil, missing
			}
			if e = tx.Commit(); e != nil {
				return nil, e
			}
			return s.previewFrame(ctx, x, int(in.Progress.Position))
		}
		result, err = privateFrame(ctx, tx, a, in.ID)
	case "catalog":
		return s.lookupCinema(r, tx, a, in)
	case "layout":
		result, err = putLayout(ctx, tx, a, in)
	case "captions":
		result = fields{"queued": true}
		if a.hidden() || a.Restricted || a.age < 18 {
			return nil, forbidden
		}
		x, e := cinemaOne(ctx, tx, a, in.ID, false)
		if e != nil || !x.Owned || x.State != "ready" || x.Purpose != "video" {
			return nil, missing
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO cinema_caption_jobs(item) VALUES($1) ON CONFLICT(item) DO UPDATE SET due=now(),attempts=0,state='queued' WHERE cinema_caption_jobs.state NOT IN ('working','queued') AND (cinema_caption_jobs.checked IS NULL OR cinema_caption_jobs.checked<now()-interval '1 minute')`, in.ID)
	case "cover":
		if strings.HasPrefix(in.Collection.ID, "art-") {
			result, err = layoutCover(ctx, tx, a, in.Collection.ID)
		} else {
			result, err = readCollectionCover(ctx, tx, a, in.Collection.ID)
		}
	case "collection":
		id := in.Collection.ID
		if in.Collection.CoverPhoto != nil {
			if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(42951083)"); err != nil {
				return nil, err
			}
		}
		if id == "" && in.Collection.Revision == 0 {
			id, err = saveManualCollection(ctx, tx, a, in.Collection)
		} else {
			err = editCinemaCollection(ctx, tx, a, in.Collection)
		}
		if err == nil && in.Collection.CoverPhoto != nil {
			err = saveCollectionCover(ctx, tx, a, id, *in.Collection.CoverPhoto)
		}
		result = fields{"id": id}
	case "transfers":
		downloader := scopedTransfers(a)
		if downloader == nil {
			return nil, forbidden
		}
		result, err = downloader.transferRequest(ctx, tx, a, in.Transfer)
	case "render":
		result, err = cinemaRender(ctx, tx, a, in)
	case "sources", "preview", "pull":
		result, err = cinemaImport(ctx, tx, a, action, in)
	case "library":
		if in.Connect != nil {
			if !canContinue(a) {
				return nil, forbidden
			}
			result, err = connectPlayer(appRequest{ctx, tx, appSession{member: a.member, App: "cinema", Session: a.session}}, &a, *in.Connect)
			break
		}
		if in.Operation == "offline-revisions" {
			if a.hidden() || len(in.OfflineIDs) == 0 || len(in.OfflineIDs) > 128 {
				return nil, bad("Choose up to 128 regular downloads")
			}
			rows, e := tx.QueryContext(ctx, `SELECT o.id,o.version FROM cinema_objects o WHERE `+cinemaWhere+` AND o.id=ANY($4) AND o.purpose='video' AND o.state='ready'`, a.ID, false, a.age, in.OfflineIDs)
			if e != nil {
				return nil, e
			}
			defer rows.Close()
			versions := map[string]int{}
			for rows.Next() {
				var id string
				var version int
				if err = rows.Scan(&id, &version); err != nil {
					return nil, err
				}
				versions[id] = version
			}
			return fields{"versions": versions}, rows.Err()
		}
		if in.Operation == "package" {
			return cinemaPackageIDs(ctx, tx, a)
		}
		return cinemaLibrary(ctx, tx, a, in.Cursor)
	case "begin":
		result, err = cinemaBegin(ctx, tx, a, in)
	case "chunk":
		result, err = cinemaWrite(ctx, tx, a, in.ID, offset, data)
	case "finish":
		result, err = cinemaFinish(ctx, tx, a, in)
	case "stream":
		result, err = cinemaTicket(ctx, tx, a, in)
	case "lease":
		title, e := cinemaOne(ctx, tx, a, in.ID, false)
		if e != nil {
			return nil, e
		}
		if title.State != "ready" || title.Purpose != "video" {
			return nil, missing
		}
		until := time.Now().UTC().Add(15 * time.Minute)
		if !a.expires.IsZero() && a.expires.Before(until) {
			until = a.expires
		}
		var sessionExpiry time.Time
		if err = tx.QueryRowContext(ctx, "SELECT expires FROM sessions WHERE digest=$1", a.session).Scan(&sessionExpiry); err != nil {
			return nil, err
		}
		if sessionExpiry.Before(until) {
			until = sessionExpiry
		}
		material, e := cinemaMAC(a.ID, "device-key", a.session+"/"+title.ID+"/"+strconv.FormatBool(a.hidden()))
		if e != nil {
			return nil, e
		}
		// The short start window authorizes an in-memory viewing session.
		// Never extend a restricted profile, a concealed collection or a PIN.
		playUntil := until
		if !a.Restricted && !a.protected && !a.hidden() && a.age >= 18 {
			playUntil = time.Now().UTC().Add(6 * time.Hour)
			if sessionExpiry.Before(playUntil) {
				playUntil = sessionExpiry
			}
			if !a.expires.IsZero() && a.expires.Before(playUntil) {
				playUntil = a.expires
			}
		}
		key := base64.StdEncoding.EncodeToString(material)
		grant := fields{"key": key, "expiresAt": until, "playUntil": playUntil}
		checksum := title.Checksum
		if checksum == "" {
			// cinemaOne strips the global digest on household reads. Only
			// the current device's grant can verify this scoped result.
			if err = tx.QueryRowContext(ctx, "SELECT checksum FROM cinema_objects WHERE id=$1 AND state='ready'", title.ID).Scan(&checksum); err != nil {
				return nil, err
			}
		}
		if len(checksum) == 64 {
			grant["verification"] = digest("offline-file/" + key + "/" + strings.ToLower(checksum))
		}
		result = grant
	case "metadata", "progress", "remove", "restore", "erase", "delete":
		if action == "progress" && in.Operation == "captions" {
			result, err = cinemaCaptionPreference(ctx, tx, a, in)
			break
		}
		err = cinemaChange(ctx, tx, a, action, in)
		if err == errScreenMoved {
			return fields{"moved": true}, nil
		}
	case "clear":
		if !in.Confirm {
			return nil, bad("Confirm clearing watch history")
		}
		err = cinemaClear(ctx, tx, a)
	default:
		return nil, missing
	}
	if err != nil {
		return nil, err
	}
	return result, tx.Commit()
}

// The same predicate is applied before returning a title, issuing a ticket,
// updating progress, and reading each authenticated range.
const cinemaWhere = ` o.state<>'checking' AND o.concealed=$2 AND (
 (o.owner=$1 AND (o.age<=$3 OR o.purpose<>'video')) OR
 (NOT $2 AND o.share AND o.purpose='video' AND o.state='ready' AND o.age<=$3 AND EXISTS(SELECT FROM members WHERE id=o.owner AND active)))`
const cinemaSelect = `SELECT o.id,o.owner,o.share,o.purpose,o.media_type,o.bytes,o.received,o.created,o.version,o.state,o.checksum,o.metadata,p.details FROM cinema_objects o
 LEFT JOIN cinema_personal p ON p.object_id=o.id AND p.member=$1 WHERE ` + cinemaWhere

func cinemaRead(row interface{ Scan(...any) error }, a cinemaActor) (cinemaTitle, error) {
	var x cinemaTitle
	var raw, details []byte
	err := row.Scan(&x.ID, &x.owner, &x.Shared, &x.Purpose, &x.Mime, &x.Size, &x.Received, &x.Created, &x.Version, &x.State, &x.Checksum, &raw, &details)
	if err != nil {
		return x, err
	}
	// The opaque token binds a preference to one member, mode and exact
	// source. Metadata edits never turn an offset into a different cut.
	cut := ""
	if x.Purpose == "video" && x.State == "ready" {
		cut = digest(fmt.Sprintf("cinema-captions/v1/%s/%t/%s/%s/%d", a.ID, a.hidden(), x.ID, x.Checksum, x.Size))
	}
	x.Owned = x.owner == a.ID
	if !x.Owned {
		x.Checksum = ""
	}
	raw, err = cinemaCrypt(x.owner, a.hidden(), "metadata/"+x.ID, raw, false)
	if err != nil {
		return x, err
	}
	if err = json.Unmarshal(raw, &x.Metadata); err != nil {
		return x, err
	}
	if len(details) > 0 {
		raw, err = cinemaCrypt(a.ID, a.hidden(), "progress/"+x.ID, details, false)
		if err != nil {
			return x, err
		}
		err = json.Unmarshal(raw, &x.Progress)
	}
	if cut != "" {
		if x.Progress.CaptionCut != "" && x.Progress.CaptionCut != cut {
			x.Progress.Caption, x.Progress.CaptionOffset, x.Progress.CaptionEdited, x.Progress.Timing = "", 0, 0, nil
		}
		x.Progress.CaptionCut = cut
	}
	return x, err
}
func cinemaOne(ctx context.Context, tx *sql.Tx, a cinemaActor, id string, lock bool) (cinemaTitle, error) {
	q := cinemaSelect + " AND o.id=$4"
	if lock {
		q += " FOR UPDATE OF o"
	}
	return cinemaRead(tx.QueryRowContext(ctx, q, a.ID, a.hidden(), a.age, id), a)
}
func cinemaLibrary(ctx context.Context, tx *sql.Tx, a cinemaActor, cursor string) (any, error) {
	rows, err := tx.QueryContext(ctx, cinemaSelect+` AND ($4='' OR o.id>$4) AND (o.purpose='video' OR NOT EXISTS(SELECT FROM cinema_attachments WHERE asset=o.id)) ORDER BY o.id LIMIT 101`, a.ID, a.hidden(), a.age, cursor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []cinemaTitle{}
	for rows.Next() {
		item, e := cinemaRead(rows, a)
		if e != nil {
			return nil, e
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	next := ""
	if len(items) > 100 {
		items = items[:100]
		next = items[99].ID
	}
	for i := range items {
		x := &items[i]
		refs := append(slices.Clone(x.Metadata.Audio), x.Metadata.Captions...)
		if len(refs) == 0 {
			continue
		}
		trackRows, e := tx.QueryContext(ctx, `SELECT id,metadata FROM cinema_objects WHERE owner=$1 AND concealed=$2 AND id=ANY($3) AND state='ready' AND purpose IN ('audio','captions')`, x.owner, a.hidden(), refs)
		if e != nil {
			return nil, e
		}
		x.Tracks = map[string]string{}
		for trackRows.Next() {
			var id string
			var raw []byte
			if e = trackRows.Scan(&id, &raw); e != nil {
				trackRows.Close()
				return nil, e
			}
			plain, e := cinemaCrypt(x.owner, a.hidden(), "metadata/"+id, raw, false)
			if e != nil {
				trackRows.Close()
				return nil, e
			}
			var m cinemaMeta
			if e = json.Unmarshal(plain, &m); e != nil {
				trackRows.Close()
				return nil, e
			}
			x.Tracks[id] = m.Title
		}
		trackRows.Close()
		if e = trackRows.Err(); e != nil {
			return nil, e
		}
	}
	var used int64
	if !a.hidden() {
		if err = loadFindings(ctx, tx, items); err != nil {
			return nil, err
		}
	}
	if err = cinemaQualities(ctx, tx, items); err != nil {
		return nil, err
	}
	if err = tx.QueryRowContext(ctx, "SELECT coalesce(sum(bytes),0) FROM cinema_storage WHERE owner=$1 AND concealed=$2", a.ID, a.hidden()).Scan(&used); err != nil {
		return nil, err
	}
	var collections []cinemaCollection
	var revision int64
	if next == "" {
		collections, revision, err = cinemaCollections(ctx, tx, a)
		if err != nil {
			return nil, err
		}
	}
	var shelves []cinemaShelf
	l := cinemaLayout{Options: defaultCinemaOptions()}
	if next == "" {
		l, err = readLayout(ctx, tx, a)
		if err != nil {
			return nil, err
		}
		shelves, _, err = shelfData(ctx, tx, a, l, collections)
		if err != nil {
			return nil, err
		}
	}
	var previews []string
	if a.hidden() && next == "" {
		previews, err = privateFrameIDs(ctx, tx, a)
		if err != nil {
			return nil, err
		}
	}
	return map[string]any{"thumbnails": previews, "shelves": shelves, "options": l.Options, "layoutVersion": l.Revision, "undoGrouping": len(l.Previous) > 0 && time.Now().Unix() < l.UndoUntil, "collections": collections, "collectionRevision": revision, "transfersEnabled": scopedTransfers(a) != nil, "renderEnabled": cinemaWorkerEnabled(), "items": items, "nextCursor": next, "used": used, "quotaMB": a.quota, "chunkBytes": cinemaChunk, "device": deviceID(a.session)}, nil
}

func cinemaMetaBytes(a cinemaActor, id string, m cinemaMeta) ([]byte, error) {
	if err := m.validate(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return cinemaCrypt(a.ID, a.hidden(), "metadata/"+id, raw, true)
}
func cinemaBegin(ctx context.Context, tx *sql.Tx, a cinemaActor, in cinemaInput) (any, error) {
	if !slices.Contains([]string{"video", "poster", "backdrop", "captions", "audio"}, in.Purpose) {
		return nil, bad("Choose a video, artwork or track")
	}
	if in.Size < 1 || a.quota > 0 && in.Size > int64(a.quota)<<20 || (in.Purpose == "captions" && in.Size > 2<<20) || ((in.Purpose == "poster" || in.Purpose == "backdrop") && in.Size > 10<<20) {
		return nil, problem{413, "Choose a smaller file"}
	}
	if len(in.Fingerprint) < 12 || len(in.Fingerprint) > 512 {
		return nil, bad("Supply a file fingerprint")
	}
	if in.Metadata.Age > a.age || a.Restricted {
		return nil, forbidden
	}
	in.Metadata.Poster = ""
	in.Metadata.Backdrop = ""
	in.Metadata.Audio = nil
	in.Metadata.Captions = nil
	key, e := cinemaMAC(a.ID, "upload", in.Fingerprint+":"+strconv.FormatInt(in.Size, 10))
	if e != nil {
		return nil, e
	}
	fingerprint := fmt.Sprintf("%x", key)
	if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(42951083)"); e != nil {
		return nil, e
	}
	var id string
	var received int64
	err := tx.QueryRowContext(ctx, `SELECT id,received FROM cinema_objects WHERE owner=$1 AND concealed=$2 AND purpose=$3 AND fingerprint=$4 AND state='pending'`, a.ID, a.hidden(), in.Purpose, fingerprint).Scan(&id, &received)
	if err == nil {
		return map[string]any{"id": id, "received": received, "chunkBytes": cinemaChunk}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if a.quota > 0 {
		var used int64
		if err = tx.QueryRowContext(ctx, "SELECT coalesce(sum(bytes),0) FROM cinema_storage WHERE owner=$1", a.ID).Scan(&used); err != nil {
			return nil, err
		}
		if in.Size > (int64(a.quota)<<20)-used {
			return nil, problem{413, "Member storage limit reached. Contact your household owner."}
		}
	}
	// Reserve space once, before accepting bytes. Do not rely on an app allowance
	// for physical disk exhaustion or count already completed films against this.
	var pending int64
	if err = tx.QueryRowContext(ctx, "SELECT coalesce(sum(bytes-received),0) FROM cinema_objects WHERE state='pending'").Scan(&pending); err != nil {
		return nil, err
	}
	stats := fields{}
	platformResources(stats)
	if free, ok := stats["diskAvailableBytes"].(uint64); ok && (uint64(pending) >= free || uint64(in.Size) >= free-uint64(pending)) {
		return nil, problem{413, "Insufficient available server space for this upload."}
	}
	id = randomID()
	raw, err := cinemaMetaBytes(a, id, in.Metadata)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO cinema_objects(id,owner,concealed,age,purpose,state,bytes,metadata,fingerprint) VALUES($1,$2,$3,$4,$5,'pending',$6,$7,$8)`, id, a.ID, a.hidden(), in.Metadata.Age, in.Purpose, in.Size, raw, fingerprint)
	return map[string]any{"id": id, "received": 0, "chunkBytes": cinemaChunk}, err
}

func cinemaStoreProgress(ctx context.Context, tx *sql.Tx, a cinemaActor, id string, p cinemaProgress) error {
	if len(p.Timing) > 30 || !slices.Contains([]string{"", "ask", "auto", "off"}, p.SkipMode) {
		return bad("Check playback preferences")
	}
	for k, t := range p.Timing {
		if k == "" || len(k) > 160 || math.Abs(t.Rate) > .05 || math.Abs(t.Offset) > 60 {
			return bad("Check subtitle alignment")
		}
	}
	if math.Abs(p.CaptionOffset) > 60 || p.Position < 0 || p.Duration < 0 || p.Duration > 864000 || p.Position > p.Duration || p.Rating < 0 || p.Rating > 5 || len(p.Playlists) > 100 || math.IsNaN(p.Position) {
		return bad("Check playback position or rating")
	}
	for label, index := range p.PlaylistOrder {
		if !slices.Contains(p.Playlists, label) || index < 1 || index > 5000 {
			delete(p.PlaylistOrder, label)
		}
	}
	for _, label := range p.Playlists {
		if strings.TrimSpace(label) == "" || utf8.RuneCountInString(label) > 100 {
			return bad("Check playlist names")
		}
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	data, err := cinemaCrypt(a.ID, a.hidden(), "progress/"+id, raw, true)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO cinema_personal(member,object_id,details) VALUES($1,$2,$3) ON CONFLICT(member,object_id) DO UPDATE SET details=excluded.details,touched=now()`, a.ID, id, data)
	return err
}
func cinemaClear(ctx context.Context, tx *sql.Tx, a cinemaActor) error {
	if !a.hidden() {
		if _, err := tx.ExecContext(ctx, "DELETE FROM cinema_play_intervals WHERE member=$1", a.ID); err != nil {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT p.object_id,p.details FROM cinema_personal p JOIN cinema_objects o ON o.id=p.object_id WHERE p.member=$1 AND o.concealed=$2 ORDER BY p.object_id FOR UPDATE OF p`, a.ID, a.hidden())
	if err != nil {
		return err
	}
	defer rows.Close()
	history := map[string]cinemaProgress{}
	for rows.Next() {
		var id string
		var data []byte
		if err = rows.Scan(&id, &data); err != nil {
			return err
		}
		raw, err := cinemaCrypt(a.ID, a.hidden(), "progress/"+id, data, false)
		if err != nil {
			return err
		}
		var p cinemaProgress
		if err = json.Unmarshal(raw, &p); err != nil {
			return err
		}
		p.PlayedAt = nil
		p.Watched = false
		p.Position = 0
		p.Duration = 0
		history[id] = p
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for id, p := range history {
		if err = cinemaStoreProgress(ctx, tx, a, id, p); err != nil {
			return err
		}
	}
	return nil
}

// Subtitle preferences are separate from playback heartbeats. A delayed
// device edit must never claim the output or roll back the playhead.
func mergeCinemaCaption(x cinemaTitle, edit cinemaProgress, now time.Time) (cinemaProgress, error) {
	p := x.Progress
	if x.State != "ready" || x.Purpose != "video" || p.CaptionCut == "" || edit.CaptionCut != p.CaptionCut {
		return p, problem{409, "Video changed. Reopen it to adjust subtitles."}
	}
	if edit.CaptionEdited <= 0 || len(edit.Timing) > 30 || (edit.Caption != "off" && !slices.Contains(x.Metadata.Captions, edit.Caption)) {
		return p, bad("Choose an available subtitle track")
	}
	if edit.CaptionEdited <= p.CaptionEdited {
		return p, nil
	}
	// A bad device clock must not suppress later edits indefinitely.
	p.CaptionEdited = min(edit.CaptionEdited, now.Add(2*time.Minute).UnixMilli())
	p.Caption = edit.Caption
	p.CaptionOffset = 0
	timing := make(map[string]cinemaAlignment)
	for id, t := range p.Timing {
		if slices.Contains(x.Metadata.Captions, id) {
			timing[id] = t
		}
	}
	for id, t := range edit.Timing {
		if !slices.Contains(x.Metadata.Captions, id) || math.Abs(t.Offset) > 60 || math.Abs(t.Rate) > .05 {
			return x.Progress, bad("Check subtitle timing")
		}
		timing[id] = t
	}
	p.Timing = timing
	return p, nil
}
func cinemaCaptionPreference(ctx context.Context, tx *sql.Tx, a cinemaActor, in cinemaInput) (any, error) {
	x, err := cinemaOne(ctx, tx, a, in.ID, true)
	if err != nil {
		return nil, err
	}
	p, err := mergeCinemaCaption(x, in.Progress, time.Now())
	if err != nil {
		return nil, err
	}
	if p.CaptionEdited > x.Progress.CaptionEdited {
		if err = cinemaStoreProgress(ctx, tx, a, x.ID, p); err != nil {
			return nil, err
		}
	}
	return fields{"caption": p.Caption, "captionCut": p.CaptionCut, "captionEdited": p.CaptionEdited, "captionOffset": p.CaptionOffset, "timing": p.Timing}, nil
}

func cinemaChange(ctx context.Context, tx *sql.Tx, a cinemaActor, action string, in cinemaInput) error {
	x, err := cinemaOne(ctx, tx, a, in.ID, true)
	if err != nil {
		return err
	}
	if action == "progress" {
		if x.State != "ready" || x.Purpose != "video" {
			return missing
		}
		p := in.Progress
		if in.Playing {
			moved, e := moveScreen(ctx, tx, a, in)
			if e != nil {
				return e
			}
			if moved {
				return errScreenMoved
			}
			now := time.Now().UTC()
			p = x.Progress
			p.PlayedAt = &now
			if in.Progress.CaptionCut == "" && x.Progress.CaptionEdited == 0 {
				p.CaptionOffset = in.Progress.CaptionOffset
				if in.Progress.Caption == "off" || slices.Contains(x.Metadata.Captions, in.Progress.Caption) {
					p.Caption = in.Progress.Caption
				}
				if in.Progress.Timing != nil {
					if p.Timing == nil {
						p.Timing = map[string]cinemaAlignment{}
					}
					for k := range p.Timing {
						if !slices.Contains(x.Metadata.Captions, k) {
							delete(p.Timing, k)
						}
					}
					for k, t := range in.Progress.Timing {
						if slices.Contains(x.Metadata.Captions, k) {
							p.Timing[k] = t
						}
					}
				}
			}
			if in.Progress.SkipMode != "" {
				p.SkipMode = in.Progress.SkipMode
			}
			p.Position, p.Duration, p.Watched = in.Progress.Position, in.Progress.Duration, in.Progress.Watched
		} else {
			p.CaptionCut, p.CaptionEdited = x.Progress.CaptionCut, x.Progress.CaptionEdited
			p.CaptionOffset = x.Progress.CaptionOffset
			p.Caption = x.Progress.Caption
			p.Timing, p.SkipMode = x.Progress.Timing, x.Progress.SkipMode
			p.PlayedAt, p.Position, p.Duration, p.Watched = x.Progress.PlayedAt, x.Progress.Position, x.Progress.Duration, x.Progress.Watched
		}
		if err := cinemaStoreProgress(ctx, tx, a, x.ID, p); err != nil {
			return err
		}
		if in.Playing && !a.hidden() && !a.protected && !a.Restricted && len(in.Viewed) <= 40 {
			now := time.Now().UnixMilli()
			for _, span := range in.Viewed {
				if span[0] < now-3600000 || span[1] > now+60000 || span[1] <= span[0] || span[1]-span[0] > 30000 {
					continue
				}
				_, err = tx.ExecContext(ctx, `INSERT INTO cinema_play_intervals(member,object_id,since_ms,until_ms)
				VALUES($1,$2,$3,$4) ON CONFLICT(member,object_id,since_ms) DO UPDATE SET until_ms=greatest(cinema_play_intervals.until_ms,excluded.until_ms)`, a.ID, x.ID, span[0], span[1])
				if err != nil {
					return err
				}
			}
		}
		return nil
	}
	if !x.Owned {
		return missing
	}
	if in.Version != x.Version {
		return problem{409, "Reload this title before editing"}
	}
	switch action {
	case "metadata":
		if x.State != "ready" || x.Purpose != "video" || a.Restricted || in.Metadata.Age > a.age || in.Shared != x.Shared {
			return forbidden
		}
		raw, e := cinemaMetaBytes(a, x.ID, in.Metadata)
		if e != nil {
			return e
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM cinema_attachments WHERE parent=$1", x.ID); err != nil {
			return err
		}
		for purpose, ids := range in.Metadata.attachments() {
			for _, id := range ids {
				if id == "" {
					continue
				}
				var ok bool
				if err = tx.QueryRowContext(ctx, "SELECT true FROM cinema_objects WHERE owner=$1 AND concealed=$2 AND purpose=$3 AND id=$4 AND state='ready' FOR SHARE", a.ID, a.hidden(), purpose, id).Scan(&ok); err != nil {
					return err
				}
				if _, err = tx.ExecContext(ctx, "INSERT INTO cinema_attachments(parent,asset) VALUES($1,$2) ON CONFLICT DO NOTHING", x.ID, id); err != nil {
					return err
				}
			}
		}
		_, err = tx.ExecContext(ctx, "UPDATE cinema_objects SET metadata=$2,share=$3,age=$4,version=version+1,changed=now() WHERE id=$1", x.ID, raw, in.Shared, in.Metadata.Age)
	case "remove", "restore":
		state, from := "removed", "ready"
		if action == "restore" {
			state, from = from, state
		}
		if x.State != from || x.Purpose != "video" {
			return bad("Check the current library state")
		}
		_, err = tx.ExecContext(ctx, "UPDATE cinema_objects SET state=$2,share=false,version=version+1,changed=now() WHERE id=$1", x.ID, state)
	case "delete", "erase":
		// A dedicated action keeps older clients' reversible Remove safe.
		if action == "delete" {
			if !a.hidden() || x.Purpose != "video" || (x.State != "ready" && x.State != "removed") {
				return forbidden
			}
			if !in.Confirm {
				return bad("Confirm permanent deletion first")
			}
		} else if !in.Confirm || x.State == "ready" && x.Purpose == "video" {
			return bad("Remove the title first and confirm permanent erasure")
		}
		var referenced bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM cinema_attachments WHERE asset=$1)", x.ID).Scan(&referenced); err != nil {
			return err
		}
		if referenced {
			return bad("Detach this file from its titles before erasing it")
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM cinema_objects WHERE id=$1", x.ID)
	default:
		return missing
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM cinema_streams WHERE parent=$1 OR object_id=$1", x.ID)
	return err
}
