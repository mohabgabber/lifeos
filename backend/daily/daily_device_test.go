package daily

import (
	dailymodel "lifeos/backend/daily/model"
	"net/http/httptest"
	"testing"
)

func TestDailyExtensionOriginScope(t *testing.T) {
	for _, tc := range []struct {
		method, path, origin, auth, cookie string
		ok                                 bool
	}{
		{"POST", "/api/v1/daily/device-import", dailymodel.DailyExtensionOrigin, "Device fixture", "", true},
		{"POST", "/api/v1/daily/device-import", dailymodel.DailyExtensionOrigin, "Device fixture", "token=private", false},
		{"POST", "/api/v1/daily/device-import", dailymodel.DailyExtensionOrigin, "Bearer fixture", "", false},
		{"POST", "/api/v1/daily/device-import", "https://example.org", "Device fixture", "", false},
		{"POST", "/api/v1/daily/board", dailymodel.DailyExtensionOrigin, "Device fixture", "", false},
		{"GET", "/api/v1/daily/device-import", dailymodel.DailyExtensionOrigin, "Device fixture", "", false},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Authorization", tc.auth)
		r.Header.Set("Cookie", tc.cookie)
		if dailymodel.DailyExtensionRequest(r) != tc.ok {
			t.Fatal(tc)
		}
	}
}
