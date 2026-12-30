package simulated

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"
)

// validJWT checks it as GitHub does: the signature, the App, and that it lasts less than ten minutes.
func validJWT(text string, key *rsa.PublicKey) bool {
	parts := strings.Split(text, ".")
	if len(parts) != 3 {
		return false
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err != nil || rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], signature) != nil {
		return false
	}
	claims, err := base64.RawURLEncoding.DecodeString(parts[1])
	var in struct {
		Issuer  string `json:"iss"`
		Issued  int64  `json:"iat"`
		Expires int64  `json:"exp"`
	}
	now := time.Now().Unix()
	return err == nil && json.Unmarshal(claims, &in) == nil && in.Issuer == "7" && in.Issued <= now && in.Expires > now && in.Expires <= now+600
}
