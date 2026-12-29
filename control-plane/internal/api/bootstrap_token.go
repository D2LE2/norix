package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"log/slog"
	"strings"
	"sync"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/secrets"
)

// bootstrapToken proves that whoever creates the first admin can read the logs of the server (#368).
// It comes from NORIX_BUILD_SECRETS_KEY, so it is the same after a restart and in every replica, and
// nothing is stored. It is useless once there is an owner.
var bootstrapToken = sync.OnceValue(func() string {
	key, err := secrets.KeyFromEnv()
	if err != nil { // only with NORIX_ALLOW_INSECURE_DEV_SECRETS=1: a new token on each start
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			panic(err)
		}
	}
	return deriveBootstrapToken(key)
})

func deriveBootstrapToken(key []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("norix first admin"))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

func validBootstrapToken(token string) bool {
	given := strings.ToLower(strings.TrimSpace(token))
	return subtle.ConstantTimeCompare([]byte(given), []byte(bootstrapToken())) == 1
}

// LogBootstrapToken writes the token to the log while there is no owner. get-norix.sh reads it there.
func (service AuthService) LogBootstrapToken(ctx context.Context, logger *slog.Logger) error {
	exists, err := db.OwnerExists(ctx, service.systemPool)
	if err != nil || exists {
		return err
	}
	logger.Info("no administrator yet: use this one-time token to create the first one", "bootstrap_token", bootstrapToken())
	return nil
}
