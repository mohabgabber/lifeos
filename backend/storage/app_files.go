package storage

import (
	"database/sql"
	"errors"
	"lifeos/backend/internal/platform"
	musicservice "lifeos/backend/music/service"
	"net/http"
	"strings"
	"time"
)

func serveAppFile(s *platform.Server, w http.ResponseWriter, r *http.Request, app string) error {
	f := platform.AppStream{Ctx: r.Context(), Db: s.Db, App: app, Token: platform.Digest(r.PathValue("token")), Session: platform.SessionDigest(r), Index: -1}
	if f.Session == "" {
		return platform.Unauthenticated
	}
	var mime string
	if err := s.Db.QueryRowContext(f.Ctx, "SELECT f.owner,f.id,f.total,f.mime"+platform.AppFileACL, app, f.Token, f.Session).Scan(&f.Owner, &f.Id, &f.Size, &mime); err != nil {
		if app == "music" && errors.Is(err, sql.ErrNoRows) {
			return musicservice.ServePodcast(s, w, r, f.Token, f.Session)
		}
		return err
	}
	if strings.Contains(r.Header.Get("Range"), ",") {
		return platform.Bad("Request one byte range at a time")
	}
	h := w.Header()
	h.Set("Content-Type", mime)
	h.Set("Cache-Control", "private, no-store")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Content-Disposition", "inline")
	// A session-bound strong validator protects resumed reads without exposing
	// content fingerprints across members or devices.
	h.Set("ETag", `"`+platform.Digest("range/"+f.Session+"/"+f.Id)+`"`)
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	http.ServeContent(w, r, "", time.Time{}, &f)
	return nil
}
