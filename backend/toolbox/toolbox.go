package toolbox

import (
	"lifeos/backend/internal/platform"
	"lifeos/backend/storage"
	toolboxmodel "lifeos/backend/toolbox/model"
	"strings"
)

func ToolboxRoutes(s *platform.Server, register func(string, platform.Endpoint)) {
	storage.RegisterApp(s, register, "toolbox", strings.Fields("catalog begin chunk finish stream preset plan run pause resume cancel retry delete"), toolboxmodel.ToolboxAPI)
	register("GET /api/v1/toolbox/archive/{id}", platform.BindEndpoint(s, toolboxmodel.TbArchive))
	register("POST /api/v1/toolbox/timeline", platform.BindEndpoint(s, toolboxmodel.TbTimeline))
}
