package platform

import (
	"net/http"
)

func (s *Server) HasSession(r *http.Request) bool {
	key := SessionDigest(r)
	if key == "" || s.Db == nil {
		return false
	}
	var valid bool
	return s.Db.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT FROM sessions s JOIN members m ON m.id=s.member
  WHERE digest=$1 AND expires>now() AND m.active)`, key).Scan(&valid) == nil && valid
}
