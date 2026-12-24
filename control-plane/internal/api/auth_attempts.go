package api

import (
	"crypto/sha256"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
)

// Failed passwords and authenticator codes allowed for one account, wherever they come from.
// 3 of the 10^6 codes are valid at a time, so 5 tries every 15 minutes leave 0.15 % a day to
// somebody who already has the password.
const (
	authAttemptLimit  = 5
	authAttemptWindow = 15 * time.Minute
)

func newAuthAttempts() *RateLimiter {
	return newRateLimiter(authAttemptLimit, authAttemptWindow)
}

// accountKey is the same size for any email, and does not say if the account exists.
func accountKey(email string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(strings.ToLower(email))))
	return string(sum[:])
}

// startAttempt counts the attempt before checking it, so parallel guesses cannot pass the limit.
// Call forgive or refund when it was not a failure.
func (limiter *RateLimiter) startAttempt(key string) error {
	if !limiter.allow(key, limiter.limit) {
		return connect.NewError(connect.CodeResourceExhausted, "too many failed attempts for this account; try again in 15 minutes")
	}
	return nil
}

// refund takes back one attempt that was neither right nor wrong.
func (limiter *RateLimiter) refund(key string) {
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	if current := limiter.buckets[key]; current != nil && current.count > 0 {
		current.count--
	}
}

// forgive forgets the failures of an account after a success.
func (limiter *RateLimiter) forgive(key string) {
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	delete(limiter.buckets, key)
}
