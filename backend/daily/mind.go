package daily

import (
	dailysessions "lifeos/backend/daily/sessions"
	"lifeos/backend/internal/platform"
	"lifeos/backend/storage"
	"strings"
)

func MindRoutes(s *platform.Server, register func(string, platform.Endpoint)) {
	storage.RegisterApp(s, register, "mind", strings.Fields("timer list save erase"), dailysessions.MindAPI)
	storage.RegisterApp(s, register, platform.MindJournal, strings.Fields("list save erase voice"), dailysessions.MindAPI)
}
