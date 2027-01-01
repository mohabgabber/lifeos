package health

import (
	dailypkg "lifeos/backend/daily"
	dailyrecords "lifeos/backend/daily/records"
	healthmodel "lifeos/backend/health/model"
	healthservice "lifeos/backend/health/service"
	"lifeos/backend/internal/platform"
	"lifeos/backend/storage"
	"net/http"
	"strings"
)

func HealthRoutes(s *platform.Server, register func(string, platform.Endpoint)) {
	storage.RegisterApp(s, register, "health", strings.Fields("life-progress snapshot save erase targets foods product recipe-import recognize machine gym photos photo-add photo-view photo-remove coach scan planner continuation recaps"), func(a platform.AppRequest, op string, r *http.Request) (any, error) {
		if op == "gym" {
			return healthmodel.GymSession(a, r)
		}
		if op == "machine" {
			return healthservice.RecognizeMachine(s, a, r)
		}
		if op == "life-progress" {
			return dailypkg.LifeProgress(s, a, r)
		}
		if op == "continuation" {
			return dailyrecords.WellbeingContinuation(s, a, r)
		}
		if op == "recaps" {
			return dailyrecords.WellbeingRecap(s, a, r)
		}
		if op == "planner" {
			return healthservice.HealthPlanAPI(a, r)
		}
		if op == "coach" {
			return dailypkg.CoachAPI(s, a, r)
		}
		if op == "scan" {
			return healthservice.RecognizeWithCloud(a, r, s)
		}
		if op == "snapshot" {
			return dailyrecords.HealthBoard(s, a, r)
		}
		return healthservice.HealthAPI(a, op, r)
	})
}
