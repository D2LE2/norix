package auth

import "time"

type SessionIdentity struct {
	UserID         string
	OrganizationID string
	Email          string
	Name           string
	Role           string
	ExpiresAt      time.Time
	Token          bool // An access token, and not a person who signed in.
	ReadOnly       bool // An access token that can look and not change anything (#352).
}
