package db

import (
	"context"
	"encoding/base32"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/secrets"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
)

type TOTPEnrollment struct {
	Secret     string
	OTPAUTHURL string
}

const totpPeriod = 30

// ValidateTOTPCode checks a 6-digit code against a base32 secret using a ±1 step window.
func ValidateTOTPCode(secret, code string, at time.Time) bool {
	_, ok := totpStep(secret, code, at)
	return ok
}

// totpStep returns the 30-second step the code belongs to.
func totpStep(secret, code string, at time.Time) (int64, bool) {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return 0, false
	}
	now := at.Unix() / totpPeriod
	for step := now - 1; step <= now+1; step++ {
		ok, err := totp.ValidateCustom(code, secret, time.Unix(step*totpPeriod, 0), totp.ValidateOpts{
			Period:    totpPeriod,
			Digits:    otp.DigitsSix,
			Algorithm: otp.AlgorithmSHA1,
		})
		if err == nil && ok {
			return step, true
		}
	}
	return 0, false
}

// useTOTPCode accepts each code once (RFC 6238, 5.2). The caller must hold the row lock from
// loadTOTPSecret and commit.
func useTOTPCode(ctx context.Context, tx pgx.Tx, organizationID, userID, secret, code string) (bool, error) {
	step, ok := totpStep(secret, code, time.Now())
	if !ok {
		return false, nil
	}
	tag, err := tx.Exec(ctx, `
		UPDATE user_totp_secrets SET last_step = $3
		WHERE organization_id = $1::uuid AND user_id = $2::uuid AND last_step < $3`, organizationID, userID, step)
	if err != nil {
		return false, fmt.Errorf("record totp step: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

func encryptTOTPSecret(plain string) (enc string, nonce []byte, err error) {
	key, keyErr := secrets.KeyFromEnv()
	if keyErr != nil {
		// Dev fallback when NORIX_BUILD_SECRETS_KEY is unset (matches network secrets).
		return plain, []byte(secrets.DevNonceMarker), nil
	}
	ciphertext, nonce, err := secrets.Encrypt(key, []byte(plain))
	if err != nil {
		return "", nil, err
	}
	return base32.StdEncoding.EncodeToString(ciphertext), nonce, nil
}

func decryptTOTPSecret(enc string, nonce []byte) (string, error) {
	if secrets.IsDevNonce(nonce) {
		return enc, nil
	}
	key, err := secrets.KeyFromEnv()
	if err != nil {
		return "", fmt.Errorf("decrypt totp secret: %w", err)
	}
	ciphertext, err := base32.StdEncoding.DecodeString(enc)
	if err != nil {
		return "", fmt.Errorf("decode totp ciphertext: %w", err)
	}
	plain, err := secrets.Decrypt(key, ciphertext, nonce)
	if err != nil {
		return "", fmt.Errorf("decrypt totp secret: %w", err)
	}
	return string(plain), nil
}

var (
	ErrTOTPCodeRequired = errors.New("a code of the current authenticator is required")
	ErrTOTPInvalidCode  = errors.New("invalid verification code")
	ErrTOTPNotStarted   = errors.New("totp enrollment was not started")
)

// EnableTOTP stores a new secret as pending. A secret already in use keeps working until VerifyTOTP
// accepts the new one, and replacing it needs one of its codes: an open session is not enough (#504).
func EnableTOTP(ctx context.Context, pool *pgxpool.Pool, organizationID, userID, email, currentCode string) (TOTPEnrollment, error) {
	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      "Norix",
		AccountName: email,
		Period:      30,
		Digits:      otp.DigitsSix,
		Algorithm:   otp.AlgorithmSHA1,
		SecretSize:  20,
	})
	if err != nil {
		return TOTPEnrollment{}, fmt.Errorf("generate totp secret: %w", err)
	}
	secret := key.Secret()
	enc, nonce, err := encryptTOTPSecret(secret)
	if err != nil {
		return TOTPEnrollment{}, fmt.Errorf("encrypt totp secret: %w", err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return TOTPEnrollment{}, fmt.Errorf("begin enable totp: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return TOTPEnrollment{}, err
	}
	current, enabled, err := loadTOTPSecret(ctx, tx, organizationID, userID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return TOTPEnrollment{}, err
	}
	if enabled {
		if strings.TrimSpace(currentCode) == "" {
			return TOTPEnrollment{}, ErrTOTPCodeRequired
		}
		ok, err := useTOTPCode(ctx, tx, organizationID, userID, current, currentCode)
		if err != nil {
			return TOTPEnrollment{}, err
		}
		if !ok {
			return TOTPEnrollment{}, ErrTOTPInvalidCode
		}
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO user_totp_secrets (organization_id, user_id, secret_enc, pending_secret_enc, pending_secret_nonce, enabled)
		VALUES ($1::uuid, $2::uuid, '', $3, $4, FALSE)
		ON CONFLICT (user_id) DO UPDATE SET
			pending_secret_enc = EXCLUDED.pending_secret_enc,
			pending_secret_nonce = EXCLUDED.pending_secret_nonce`,
		organizationID, userID, enc, nonce); err != nil {
		return TOTPEnrollment{}, fmt.Errorf("store totp secret: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return TOTPEnrollment{}, fmt.Errorf("commit totp: %w", err)
	}
	return TOTPEnrollment{Secret: secret, OTPAUTHURL: key.URL()}, nil
}

// loadTOTPSecret returns the secret in use. It is empty while the user has not verified one.
func loadTOTPSecret(ctx context.Context, tx pgx.Tx, organizationID, userID string) (secret string, enabled bool, err error) {
	var enc string
	var nonce []byte
	err = tx.QueryRow(ctx, `
		SELECT secret_enc, secret_nonce, enabled FROM user_totp_secrets
		WHERE organization_id = $1::uuid AND user_id = $2::uuid
		FOR UPDATE`, organizationID, userID).Scan(&enc, &nonce, &enabled)
	if err != nil || !enabled {
		return "", false, err
	}
	if enc == "" {
		return "", true, fmt.Errorf("totp secret is empty; re-enroll required")
	}
	secret, err = decryptTOTPSecret(enc, nonce)
	return secret, true, err
}

// VerifyTOTP makes the pending secret the one in use, once the user proves they have it.
func VerifyTOTP(ctx context.Context, pool *pgxpool.Pool, organizationID, userID, code string, actor AuditActor) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin verify totp: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return err
	}
	var enc *string
	var nonce []byte
	var replaced bool
	err = tx.QueryRow(ctx, `
		SELECT pending_secret_enc, pending_secret_nonce, enabled FROM user_totp_secrets
		WHERE organization_id = $1::uuid AND user_id = $2::uuid
		FOR UPDATE`, organizationID, userID).Scan(&enc, &nonce, &replaced)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && enc == nil {
		return ErrTOTPNotStarted
	}
	if err != nil {
		return fmt.Errorf("load pending totp secret: %w", err)
	}
	secret, err := decryptTOTPSecret(*enc, nonce)
	if err != nil {
		return err
	}
	if !ValidateTOTPCode(secret, code, time.Now()) {
		return ErrTOTPInvalidCode
	}
	if _, err := tx.Exec(ctx, `
		UPDATE user_totp_secrets
		SET secret_enc = pending_secret_enc, secret_nonce = pending_secret_nonce,
		    pending_secret_enc = NULL, pending_secret_nonce = NULL,
		    enabled = TRUE, verified_at = NOW(), last_step = 0
		WHERE organization_id = $1::uuid AND user_id = $2::uuid`, organizationID, userID); err != nil {
		return fmt.Errorf("mark totp verified: %w", err)
	}
	action := "user.totp_enabled"
	if replaced {
		action = "user.totp_replaced"
	}
	if err := writeAudit(ctx, tx, organizationID, action, "user", userID, actor, nil); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit totp verify: %w", err)
	}
	return nil
}

// ValidateUserTOTP verifies a login-time code. The same code is not accepted again.
func ValidateUserTOTP(ctx context.Context, pool *pgxpool.Pool, organizationID, userID, code string) (bool, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return false, err
	}
	secret, enabled, err := loadTOTPSecret(ctx, tx, organizationID, userID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return false, fmt.Errorf("totp is not configured for this user")
		}
		return false, err
	}
	if !enabled {
		return false, fmt.Errorf("totp is not verified for this user")
	}
	ok, err := useTOTPCode(ctx, tx, organizationID, userID, secret, code)
	if err != nil || !ok {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit totp step: %w", err)
	}
	return true, nil
}

func UserTOTPEnabled(ctx context.Context, pool *pgxpool.Pool, organizationID, userID string) (bool, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return false, err
	}
	var enabled bool
	err = tx.QueryRow(ctx, `
		SELECT enabled FROM user_totp_secrets
		WHERE organization_id = $1::uuid AND user_id = $2::uuid`, organizationID, userID).Scan(&enabled)
	if err != nil {
		if err == pgx.ErrNoRows {
			return false, nil
		}
		return false, err
	}
	return enabled, nil
}

func OrganizationMandatory2FA(ctx context.Context, pool *pgxpool.Pool, organizationID string) (bool, error) {
	var mandatory bool
	err := pool.QueryRow(ctx, `SELECT mandatory_2fa FROM organizations WHERE id = $1::uuid`, organizationID).Scan(&mandatory)
	if err != nil {
		return false, fmt.Errorf("mandatory 2fa flag: %w", err)
	}
	return mandatory, nil
}
