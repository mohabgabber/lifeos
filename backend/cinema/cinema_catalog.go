package cinema

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	musicmodel "lifeos/backend/music/model"
	musicservice "lifeos/backend/music/service"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

type CinemaInput struct {
	OfflineIDs  []string                     `json:"offlineIDs"`
	Connect     *musicmodel.ConnectInput     `json:"connect"`
	Room        mediamodel.RoomCommand       `json:"room"`
	Operation   string                       `json:"operation"`
	SeasonArt   string                       `json:"seasonArt"`
	Shelf       cinemamodel.CinemaShelf      `json:"shelf"`
	Options     cinemamodel.CinemaOptions    `json:"options"`
	Artwork     string                       `json:"artwork"`
	YouTube     mediamodel.YoutubeInput      `json:"youtube"`
	Collection  cinemamodel.CinemaCollection `json:"collection"`
	Transfer    cinemamodel.TransferAction   `json:"transfer"`
	Quality     string                       `json:"quality"`
	Source      string                       `json:"source"`
	Path        string                       `json:"path"`
	ID          string                       `json:"id"`
	Asset       string                       `json:"asset"`
	Purpose     string                       `json:"purpose"`
	Metadata    cinemamodel.CinemaMeta       `json:"metadata"`
	Progress    cinemamodel.CinemaProgress   `json:"progress"`
	Version     int                          `json:"version"`
	Shared      bool                         `json:"shared"`
	Confirm     bool                         `json:"confirm"`
	Playing     bool                         `json:"playing"`
	Viewed      [][2]int64                   `json:"viewed,omitempty"`
	Size        int64                        `json:"size"`
	Fingerprint string                       `json:"fingerprint"`
	Checksum    string                       `json:"checksum"`
	Cursor      string                       `json:"cursor"`
}

func cinemaRequest(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	action := strings.TrimPrefix(r.URL.Path, cinemamodel.CinemaRoot)
	var in CinemaInput
	var data []byte
	var offset int64
	var err error
	if action == "chunk" {
		in.ID = r.Header.Get("X-Upload")
		offset, err = strconv.ParseInt(r.Header.Get("X-Offset"), 10, 64)
		if err != nil || offset < 0 || offset%cinemamodel.CinemaChunk != 0 {
			return nil, platform.Bad("Invalid upload position")
		}
		data, err = io.ReadAll(r.Body)
		if err != nil || len(data) < 1 || len(data) > cinemamodel.CinemaChunk {
			return nil, platform.Bad("Send up to one MiB per part")
		}
	} else if err = platform.Decode(r, &in); err != nil {
		return nil, err
	}
	proof := ""
	switch r.Header.Get("X-Cinema-Scope") {
	case "library":
		if r.Header.Get("X-Cinema-Grant") != "" {
			return nil, platform.Forbidden
		}
	case "personal":
		if r.Header.Get("X-Cinema-Grant") == "" {
			return nil, cinemamodel.CinemaLocked
		}
		proof = platform.Digest(r.Header.Get("X-Cinema-Grant"))
	default:
		return nil, platform.Forbidden
	}
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	a, err := cinemamodel.CinemaMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if err = a.Authorize(ctx, tx, proof); err != nil {
		return nil, err
	}
	// Keep household-only commands outside a private library session.
	if a.Hidden() && (in.Shared || action == "room" || (action == "layout" && in.Operation == "share")) {
		return nil, platform.Forbidden
	}
	var result any = platform.Done
	switch action {
	case "room":
		if a.Hidden() {
			return nil, platform.Forbidden
		}
		if in.Room.Action == "resolve" {
			x, e := cinemamodel.CinemaOne(ctx, tx, a, in.Room.Item, false)
			if e != nil || x.Purpose != "video" || !x.Shared || x.State != "ready" {
				return nil, platform.Missing
			}
			result = platform.Fields{"media": x}
			break
		}
		result, err = mediamodel.MediaRoom("cinema", a.ID, a.Name, a.Session, in.Room, func(id string) bool {
			x, e := cinemamodel.CinemaOne(ctx, tx, a, id, false)
			return e == nil && x.Purpose == "video" && x.State == "ready" && x.Shared
		})
		if err == nil && in.Room.Action == "invite" {
			err = mediamodel.InviteHousehold(ctx, tx, "cinema", a.ID, in.Room.Code)
		}
	case "youtube":
		if a.Age < 18 {
			return nil, platform.Forbidden
		}
		result, err = mediamodel.ManageScopedImports(platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: platform.AppSession{Member: a.Member, App: "cinema", Quota: a.Quota}}, in.YouTube, a.Hidden())
	case "thumbnail":
		if in.Operation == "preview" {
			if a.Hidden() || in.Progress.Position < 0 || in.Progress.Position > 864000 {
				return nil, platform.Forbidden
			}
			x, e := cinemamodel.CinemaOne(ctx, tx, a, in.ID, false)
			if e != nil || x.Version != in.Version || x.State != "ready" || x.Purpose != "video" {
				return nil, platform.Missing
			}
			if e = tx.Commit(); e != nil {
				return nil, e
			}
			return cinemamodel.PreviewFrame(s, ctx, x, int(in.Progress.Position))
		}
		result, err = cinemamodel.PrivateFrame(ctx, tx, a, in.ID)
	case "catalog":
		return lookupCinema(s, r, tx, a, in)
	case "layout":
		result, err = PutLayout(ctx, tx, a, in)
	case "captions":
		result = platform.Fields{"queued": true}
		if a.Hidden() || a.Restricted || a.Age < 18 {
			return nil, platform.Forbidden
		}
		x, e := cinemamodel.CinemaOne(ctx, tx, a, in.ID, false)
		if e != nil || !x.Owned || x.State != "ready" || x.Purpose != "video" {
			return nil, platform.Missing
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO cinema_caption_jobs(item) VALUES($1) ON CONFLICT(item) DO UPDATE SET due=now(),attempts=0,state='queued' WHERE cinema_caption_jobs.state NOT IN ('working','queued') AND (cinema_caption_jobs.checked IS NULL OR cinema_caption_jobs.checked<now()-interval '1 minute')`, in.ID)
	case "cover":
		if strings.HasPrefix(in.Collection.ID, "art-") {
			result, err = cinemamodel.LayoutCover(ctx, tx, a, in.Collection.ID)
		} else {
			result, err = cinemamodel.ReadCollectionCover(ctx, tx, a, in.Collection.ID)
		}
	case "collection":
		id := in.Collection.ID
		if in.Collection.CoverPhoto != nil {
			if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(42951083)"); err != nil {
				return nil, err
			}
		}
		if id == "" && in.Collection.Revision == 0 {
			id, err = cinemamodel.SaveManualCollection(ctx, tx, a, in.Collection)
		} else {
			err = cinemamodel.EditCinemaCollection(ctx, tx, a, in.Collection)
		}
		if err == nil && in.Collection.CoverPhoto != nil {
			err = saveCollectionCover(ctx, tx, a, id, *in.Collection.CoverPhoto)
		}
		result = platform.Fields{"id": id}
	case "transfers":
		downloader := scopedTransfers(a)
		if downloader == nil {
			return nil, platform.Forbidden
		}
		result, err = downloader.TransferRequest(ctx, tx, a, in.Transfer)
	case "render":
		result, err = cinemaRender(ctx, tx, a, in)
	case "sources", "preview", "pull":
		result, err = cinemaImport(ctx, tx, a, action, in)
	case "library":
		if in.Connect != nil {
			if !cinemamodel.CanContinue(a) {
				return nil, platform.Forbidden
			}
			result, err = musicservice.ConnectPlayer(platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: platform.AppSession{Member: a.Member, App: "cinema", Session: a.Session}}, &a, *in.Connect)
			break
		}
		if in.Operation == "offline-revisions" {
			if a.Hidden() || len(in.OfflineIDs) == 0 || len(in.OfflineIDs) > 128 {
				return nil, platform.Bad("Choose up to 128 regular downloads")
			}
			rows, e := tx.QueryContext(ctx, `SELECT o.id,o.version FROM cinema_objects o WHERE `+cinemamodel.CinemaWhere+` AND o.id=ANY($4) AND o.purpose='video' AND o.state='ready'`, a.ID, false, a.Age, in.OfflineIDs)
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
			return platform.Fields{"versions": versions}, rows.Err()
		}
		if in.Operation == "package" {
			return cinemamodel.CinemaPackageIDs(ctx, tx, a)
		}
		return CinemaLibrary(ctx, tx, a, in.Cursor)
	case "begin":
		result, err = CinemaBegin(ctx, tx, a, in)
	case "chunk":
		result, err = cinemamodel.CinemaWrite(ctx, tx, a, in.ID, offset, data)
	case "finish":
		result, err = CinemaFinish(ctx, tx, a, in)
	case "stream":
		result, err = cinemaTicket(ctx, tx, a, in)
	case "lease":
		title, e := cinemamodel.CinemaOne(ctx, tx, a, in.ID, false)
		if e != nil {
			return nil, e
		}
		if title.State != "ready" || title.Purpose != "video" {
			return nil, platform.Missing
		}
		until := time.Now().UTC().Add(15 * time.Minute)
		if !a.Expires.IsZero() && a.Expires.Before(until) {
			until = a.Expires
		}
		var sessionExpiry time.Time
		if err = tx.QueryRowContext(ctx, "SELECT expires FROM sessions WHERE digest=$1", a.Session).Scan(&sessionExpiry); err != nil {
			return nil, err
		}
		if sessionExpiry.Before(until) {
			until = sessionExpiry
		}
		material, e := cinemamodel.CinemaMAC(a.ID, "device-key", a.Session+"/"+title.ID+"/"+strconv.FormatBool(a.Hidden()))
		if e != nil {
			return nil, e
		}
		// The short start window authorizes an in-memory viewing session.
		// Never extend a restricted profile, a concealed collection or a PIN.
		playUntil := until
		if !a.Restricted && !a.Protected && !a.Hidden() && a.Age >= 18 {
			playUntil = time.Now().UTC().Add(6 * time.Hour)
			if sessionExpiry.Before(playUntil) {
				playUntil = sessionExpiry
			}
			if !a.Expires.IsZero() && a.Expires.Before(playUntil) {
				playUntil = a.Expires
			}
		}
		key := base64.StdEncoding.EncodeToString(material)
		grant := platform.Fields{"key": key, "expiresAt": until, "playUntil": playUntil}
		checksum := title.Checksum
		if checksum == "" {
			// cinemaOne strips the global digest on household reads. Only
			// the current device's grant can verify this scoped result.
			if err = tx.QueryRowContext(ctx, "SELECT checksum FROM cinema_objects WHERE id=$1 AND state='ready'", title.ID).Scan(&checksum); err != nil {
				return nil, err
			}
		}
		if len(checksum) == 64 {
			grant["verification"] = platform.Digest("offline-file/" + key + "/" + strings.ToLower(checksum))
		}
		result = grant
	case "metadata", "progress", "remove", "restore", "erase", "delete":
		if action == "progress" && in.Operation == "captions" {
			result, err = cinemaCaptionPreference(ctx, tx, a, in)
			break
		}
		err = CinemaChange(ctx, tx, a, action, in)
		if err == cinemamodel.ErrScreenMoved {
			return platform.Fields{"moved": true}, nil
		}
	case "clear":
		if !in.Confirm {
			return nil, platform.Bad("Confirm clearing watch history")
		}
		err = cinemamodel.CinemaClear(ctx, tx, a)
	default:
		return nil, platform.Missing
	}
	if err != nil {
		return nil, err
	}
	return result, tx.Commit()
}

func CinemaLibrary(ctx context.Context, tx *sql.Tx, a cinemamodel.CinemaActor, cursor string) (any, error) {
	rows, err := tx.QueryContext(ctx, cinemamodel.CinemaSelect+` AND ($4='' OR o.id>$4) AND (o.purpose='video' OR NOT EXISTS(SELECT FROM cinema_attachments WHERE asset=o.id)) ORDER BY o.id LIMIT 101`, a.ID, a.Hidden(), a.Age, cursor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []cinemamodel.CinemaTitle{}
	for rows.Next() {
		item, e := cinemamodel.CinemaRead(rows, a)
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
		trackRows, e := tx.QueryContext(ctx, `SELECT id,metadata FROM cinema_objects WHERE owner=$1 AND concealed=$2 AND id=ANY($3) AND state='ready' AND purpose IN ('audio','captions')`, x.Owner, a.Hidden(), refs)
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
			plain, e := cinemamodel.CinemaCrypt(x.Owner, a.Hidden(), "metadata/"+id, raw, false)
			if e != nil {
				trackRows.Close()
				return nil, e
			}
			var m cinemamodel.CinemaMeta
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
	if !a.Hidden() {
		if err = cinemamodel.LoadFindings(ctx, tx, items); err != nil {
			return nil, err
		}
	}
	if err = cinemamodel.CinemaQualities(ctx, tx, items); err != nil {
		return nil, err
	}
	if err = tx.QueryRowContext(ctx, "SELECT coalesce(sum(bytes),0) FROM cinema_storage WHERE owner=$1 AND concealed=$2", a.ID, a.Hidden()).Scan(&used); err != nil {
		return nil, err
	}
	var collections []cinemamodel.CinemaCollection
	var revision int64
	if next == "" {
		collections, revision, err = cinemamodel.CinemaCollections(ctx, tx, a)
		if err != nil {
			return nil, err
		}
	}
	var shelves []cinemamodel.CinemaShelf
	l := cinemamodel.CinemaLayout{Options: cinemamodel.DefaultCinemaOptions()}
	if next == "" {
		l, err = cinemamodel.ReadLayout(ctx, tx, a)
		if err != nil {
			return nil, err
		}
		shelves, _, err = cinemamodel.ShelfData(ctx, tx, a, l, collections)
		if err != nil {
			return nil, err
		}
	}
	var previews []string
	if a.Hidden() && next == "" {
		previews, err = cinemamodel.PrivateFrameIDs(ctx, tx, a)
		if err != nil {
			return nil, err
		}
	}
	return map[string]any{"thumbnails": previews, "shelves": shelves, "options": l.Options, "layoutVersion": l.Revision, "undoGrouping": len(l.Previous) > 0 && time.Now().Unix() < l.UndoUntil, "collections": collections, "collectionRevision": revision, "transfersEnabled": scopedTransfers(a) != nil, "renderEnabled": cinemamodel.CinemaWorkerEnabled(), "items": items, "nextCursor": next, "used": used, "quotaMB": a.Quota, "chunkBytes": cinemamodel.CinemaChunk, "device": platform.DeviceID(a.Session)}, nil
}

func CinemaBegin(ctx context.Context, tx *sql.Tx, a cinemamodel.CinemaActor, in CinemaInput) (any, error) {
	if !slices.Contains([]string{"video", "poster", "backdrop", "captions", "audio"}, in.Purpose) {
		return nil, platform.Bad("Choose a video, artwork or track")
	}
	if in.Size < 1 || a.Quota > 0 && in.Size > int64(a.Quota)<<20 || (in.Purpose == "captions" && in.Size > 2<<20) || ((in.Purpose == "poster" || in.Purpose == "backdrop") && in.Size > 10<<20) {
		return nil, platform.Problem{Code: 413, Text: "Choose a smaller file"}
	}
	if len(in.Fingerprint) < 12 || len(in.Fingerprint) > 512 {
		return nil, platform.Bad("Supply a file fingerprint")
	}
	if in.Metadata.Age > a.Age || a.Restricted {
		return nil, platform.Forbidden
	}
	in.Metadata.Poster = ""
	in.Metadata.Backdrop = ""
	in.Metadata.Audio = nil
	in.Metadata.Captions = nil
	key, e := cinemamodel.CinemaMAC(a.ID, "upload", in.Fingerprint+":"+strconv.FormatInt(in.Size, 10))
	if e != nil {
		return nil, e
	}
	fingerprint := fmt.Sprintf("%x", key)
	if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(42951083)"); e != nil {
		return nil, e
	}
	var id string
	var received int64
	err := tx.QueryRowContext(ctx, `SELECT id,received FROM cinema_objects WHERE owner=$1 AND concealed=$2 AND purpose=$3 AND fingerprint=$4 AND state='pending'`, a.ID, a.Hidden(), in.Purpose, fingerprint).Scan(&id, &received)
	if err == nil {
		return map[string]any{"id": id, "received": received, "chunkBytes": cinemamodel.CinemaChunk}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if a.Quota > 0 {
		var used int64
		if err = tx.QueryRowContext(ctx, "SELECT coalesce(sum(bytes),0) FROM cinema_storage WHERE owner=$1", a.ID).Scan(&used); err != nil {
			return nil, err
		}
		if in.Size > (int64(a.Quota)<<20)-used {
			return nil, platform.Problem{Code: 413, Text: "Member storage limit reached. Contact your household owner."}
		}
	}
	// Reserve space once, before accepting bytes. Do not rely on an app allowance
	// for physical disk exhaustion or count already completed films against this.
	var pending int64
	if err = tx.QueryRowContext(ctx, "SELECT coalesce(sum(bytes-received),0) FROM cinema_objects WHERE state='pending'").Scan(&pending); err != nil {
		return nil, err
	}
	stats := platform.Fields{}
	platform.PlatformResources(stats)
	if free, ok := stats["diskAvailableBytes"].(uint64); ok && (uint64(pending) >= free || uint64(in.Size) >= free-uint64(pending)) {
		return nil, platform.Problem{Code: 413, Text: "Insufficient available server space for this upload."}
	}
	id = platform.RandomID()
	raw, err := cinemamodel.CinemaMetaBytes(a, id, in.Metadata)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO cinema_objects(id,owner,concealed,age,purpose,state,bytes,metadata,fingerprint) VALUES($1,$2,$3,$4,$5,'pending',$6,$7,$8)`, id, a.ID, a.Hidden(), in.Metadata.Age, in.Purpose, in.Size, raw, fingerprint)
	return map[string]any{"id": id, "received": 0, "chunkBytes": cinemamodel.CinemaChunk}, err
}

func cinemaCaptionPreference(ctx context.Context, tx *sql.Tx, a cinemamodel.CinemaActor, in CinemaInput) (any, error) {
	x, err := cinemamodel.CinemaOne(ctx, tx, a, in.ID, true)
	if err != nil {
		return nil, err
	}
	p, err := cinemamodel.MergeCinemaCaption(x, in.Progress, time.Now())
	if err != nil {
		return nil, err
	}
	if p.CaptionEdited > x.Progress.CaptionEdited {
		if err = cinemamodel.CinemaStoreProgress(ctx, tx, a, x.ID, p); err != nil {
			return nil, err
		}
	}
	return platform.Fields{"caption": p.Caption, "captionCut": p.CaptionCut, "captionEdited": p.CaptionEdited, "captionOffset": p.CaptionOffset, "timing": p.Timing}, nil
}

func CinemaChange(ctx context.Context, tx *sql.Tx, a cinemamodel.CinemaActor, action string, in CinemaInput) error {
	x, err := cinemamodel.CinemaOne(ctx, tx, a, in.ID, true)
	if err != nil {
		return err
	}
	if action == "progress" {
		if x.State != "ready" || x.Purpose != "video" {
			return platform.Missing
		}
		p := in.Progress
		if in.Playing {
			moved, e := moveScreen(ctx, tx, a, in)
			if e != nil {
				return e
			}
			if moved {
				return cinemamodel.ErrScreenMoved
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
						p.Timing = map[string]cinemamodel.CinemaAlignment{}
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
		if err := cinemamodel.CinemaStoreProgress(ctx, tx, a, x.ID, p); err != nil {
			return err
		}
		if in.Playing && !a.Hidden() && !a.Protected && !a.Restricted && len(in.Viewed) <= 40 {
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
		return platform.Missing
	}
	if in.Version != x.Version {
		return platform.Problem{Code: 409, Text: "Reload this title before editing"}
	}
	switch action {
	case "metadata":
		if x.State != "ready" || x.Purpose != "video" || a.Restricted || in.Metadata.Age > a.Age || in.Shared != x.Shared {
			return platform.Forbidden
		}
		raw, e := cinemamodel.CinemaMetaBytes(a, x.ID, in.Metadata)
		if e != nil {
			return e
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM cinema_attachments WHERE parent=$1", x.ID); err != nil {
			return err
		}
		for purpose, ids := range in.Metadata.Attachments() {
			for _, id := range ids {
				if id == "" {
					continue
				}
				var ok bool
				if err = tx.QueryRowContext(ctx, "SELECT true FROM cinema_objects WHERE owner=$1 AND concealed=$2 AND purpose=$3 AND id=$4 AND state='ready' FOR SHARE", a.ID, a.Hidden(), purpose, id).Scan(&ok); err != nil {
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
			return platform.Bad("Check the current library state")
		}
		_, err = tx.ExecContext(ctx, "UPDATE cinema_objects SET state=$2,share=false,version=version+1,changed=now() WHERE id=$1", x.ID, state)
	case "delete", "erase":
		// A dedicated action keeps older clients' reversible Remove safe.
		if action == "delete" {
			if !a.Hidden() || x.Purpose != "video" || (x.State != "ready" && x.State != "removed") {
				return platform.Forbidden
			}
			if !in.Confirm {
				return platform.Bad("Confirm permanent deletion first")
			}
		} else if !in.Confirm || x.State == "ready" && x.Purpose == "video" {
			return platform.Bad("Remove the title first and confirm permanent erasure")
		}
		var referenced bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM cinema_attachments WHERE asset=$1)", x.ID).Scan(&referenced); err != nil {
			return err
		}
		if referenced {
			return platform.Bad("Detach this file from its titles before erasing it")
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM cinema_objects WHERE id=$1", x.ID)
	default:
		return platform.Missing
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM cinema_streams WHERE parent=$1 OR object_id=$1", x.ID)
	return err
}
