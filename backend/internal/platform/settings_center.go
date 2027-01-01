package platform

import (
	"net/http"
)

func ClientChannel(r *http.Request) string {
	switch r.Header.Get("X-LifeOS-Client") {
	case "Windows", "Android", "Web":
		return r.Header.Get("X-LifeOS-Client")
	}
	if NativeClient(r) {
		return "Android"
	}
	return "Web"
}
