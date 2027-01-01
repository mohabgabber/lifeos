package platform

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"os"
)

// A dedicated host key takes precedence. Existing hosted installations
// already have a high-entropy database credential outside the database.
// Pin that value as LIFEOS_SECURITY_KEY before rotating a legacy credential.
func SecurityKey(purpose string) ([]byte, error) {
	seed := os.Getenv("LIFEOS_SECURITY_KEY")
	if seed == "" {
		if u, err := url.Parse(os.Getenv("DATABASE_URL")); err == nil && u.User != nil {
			seed, _ = u.User.Password()
		}
	}
	if len(seed) < 32 {
		return nil, Problem{503, "Configure the LifeOS security key before enabling this feature"}
	}
	mac := hmac.New(sha256.New, []byte(seed))
	mac.Write([]byte("lifeos/v1/" + purpose))
	return mac.Sum(nil), nil
}

func (s *Server) pinMaterial(memberID, pin string) (string, error) {
	key, err := SecurityKey("pin/finance/" + memberID)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(pin))
	return base64.RawStdEncoding.EncodeToString(mac.Sum(nil)), nil
}
