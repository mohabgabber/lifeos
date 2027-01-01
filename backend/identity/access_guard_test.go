package identity

import (
	identitymodel "lifeos/backend/identity/model"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"testing"
)

func TestAuthenticatedProxyBoundary(t *testing.T) {
	t.Setenv("TRUSTED_PROXY_CIDRS", "10.0.0.2/32")
	s := platform.Server{Secure: true}
	req := httptest.NewRequest("POST", "/api/login", nil)
	req.RemoteAddr = "192.0.2.3:80"
	req.Header.Set("X-Real-IP", "2001:db8:1234:5678::4")
	if identitymodel.Peer(&s, req) != "192.0.2.3" {
		t.Fatal("untrusted header")
	}
	req.RemoteAddr = "10.0.0.2:80"
	if identitymodel.Peer(&s, req) != "2001:db8:1234:5678::/64" {
		t.Fatal("IPv6 grouping")
	}
}
