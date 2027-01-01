package backend

import (
	identitymodel "lifeos/backend/identity/model"
	platformpkg "lifeos/backend/internal/platform"
	profilemodel "lifeos/backend/profile/model"
	profileservice "lifeos/backend/profile/service"
	"lifeos/backend/serverinfo"
)

func securityRoutes(s *platformpkg.Server, register func(string, platformpkg.Endpoint)) {
	register("POST /api/v1/privacy/{operation}", platformpkg.BindEndpoint(s, profileservice.PrivacyData))
	register("GET /api/v1/settings", platformpkg.BindEndpoint(s, profilemodel.AccountSettings))
	register("GET /api/v1/settings/server", platformpkg.BindEndpoint(s, serviceStatus))
	register("POST /api/v1/settings/server/storage", platformpkg.BindEndpoint(s, serverinfo.SetStorageLimit))
	register("GET /api/v1/security", platformpkg.BindEndpoint(s, identitymodel.Security))
	for _, action := range []string{"lock", "unlock", "pin", "revoke", "totp/start", "totp/confirm", "totp/disable"} {
		register("POST /api/v1/security/"+action, platformpkg.BindEndpoint(s, identitymodel.Security))
	}
}
