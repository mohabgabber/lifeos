package music

import (
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	musicservice "lifeos/backend/music/service"
	"lifeos/backend/storage"
	"strings"
)

func MusicRoutes(s *platform.Server, register func(string, platform.Endpoint)) {
	register("GET /api/v1/music/events", platform.BindEndpoint(s, musicservice.MediaEvents))
	register("GET "+cinemamodel.CinemaRoot+"events", platform.BindEndpoint(s, musicservice.MediaEvents))
	storage.RegisterApp(s, register, "music", strings.Fields("flow resume-queue room waveform identify library shows episodes follow youtube begin chunk finish edit erase cancel playlist progress queue devices remote receive claim handoff stop history clear settings stream render radio subscribe unsubscribe refresh opml export fetch discard"), musicservice.MusicAPI)
}
