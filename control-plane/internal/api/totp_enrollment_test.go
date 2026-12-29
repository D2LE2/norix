package api

import (
	"context"
	"os"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/pquerna/otp/totp"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

// An open session is not enough to remove 2FA, and a user who must have it can set it up at login (#504).
func TestTOTPEnrollment(t *testing.T) {
	ownerURL, appURL := os.Getenv("NORIX_TEST_DATABASE_URL"), os.Getenv("NORIX_TEST_APP_DATABASE_URL")
	if ownerURL == "" || appURL == "" {
		t.Skip("NORIX_TEST_DATABASE_URL and NORIX_TEST_APP_DATABASE_URL required")
	}
	ctx := context.Background()
	if err := db.Migrate(ownerURL); err != nil {
		t.Fatal(err)
	}
	appPool, err := db.Open(ctx, appURL)
	if err != nil {
		t.Fatal(err)
	}
	defer appPool.Close()
	systemPool, err := db.OpenSystem(ctx, ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer systemPool.Close()

	email, password := "totp"+time.Now().Format("150405.000000")+"@example.com", "integration-test-password"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	var org, user string
	if err := systemPool.QueryRow(ctx, `INSERT INTO organizations (name, slug, mandatory_2fa) VALUES ('TOTP', $1, TRUE) RETURNING id::text`, email).Scan(&org); err != nil {
		t.Fatal(err)
	}
	if err := systemPool.QueryRow(ctx, `
		INSERT INTO users (organization_id, email, email_normalized, name, role, password_hash)
		VALUES ($1::uuid, $2, $2, 'Owner', 'owner', $3) RETURNING id::text`, org, email, hash).Scan(&user); err != nil {
		t.Fatal(err)
	}
	authService, teams := NewAuthService(appPool, systemPool), NewTeamService(appPool)
	login := func(code string) (*paasv1.LoginResponse, error) {
		return authService.Login(ctx, &paasv1.LoginRequest{Email: email, Password: password, TotpCode: code})
	}
	code := func(secret string) string {
		t.Helper()
		value, err := totp.GenerateCode(secret, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	wrong := func(secret string) string {
		if code(secret) == "000000" {
			return "111111"
		}
		return "000000"
	}
	// The test cannot wait 30 seconds for the next code.
	forgetLastCode := func() {
		t.Helper()
		if _, err := systemPool.Exec(ctx, `UPDATE user_totp_secrets SET last_step = 0 WHERE user_id = $1::uuid`, user); err != nil {
			t.Fatal(err)
		}
	}
	wantCode := func(what string, err error, want connect.Code) {
		t.Helper()
		if err == nil || connect.CodeOf(err) != want {
			t.Fatalf("%s: err = %v, want %v", what, err, want)
		}
	}

	// Mandatory 2FA and no authenticator yet: a session that only enrols.
	started, err := login("")
	if err != nil || started.GetToken() != "" || started.GetTotpEnrollmentToken() == "" {
		t.Fatalf("login without enrollment = %v, %v", started, err)
	}
	limited := auth.HashSessionToken(started.GetTotpEnrollmentToken())
	if _, err := findActiveSession(ctx, systemPool, limited); err == nil {
		t.Fatal("the enrollment session works as a full session")
	}
	for _, procedure := range []string{"/v1.AuthService/GetCurrentUser", "/v1.AuthService/CreatePersonalAccessToken", "/v1.TeamService/ListTeams", "/v1.WorkloadService/Deploy"} {
		if _, err := findSessionFor(ctx, systemPool, procedure, limited); err == nil {
			t.Errorf("the enrollment session can call %s", procedure)
		}
	}
	if _, err := authService.RenewSession(ctx, &paasv1.RenewSessionRequest{Token: started.GetTotpEnrollmentToken()}); err == nil {
		t.Fatal("the enrollment session can be extended")
	}
	identity, err := findSessionFor(ctx, systemPool, "/v1.TeamService/EnableTOTP", limited)
	if err != nil {
		t.Fatal(err)
	}
	session := contextWithSession(ctx, identity)

	_, err = teams.VerifyTOTP(session, &paasv1.VerifyTOTPRequest{Code: "000000"})
	wantCode("verify before starting", err, connect.CodeInvalidArgument)
	first, err := teams.EnableTOTP(session, &paasv1.EnableTOTPRequest{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = teams.VerifyTOTP(session, &paasv1.VerifyTOTPRequest{Code: wrong(first.GetSecret())})
	wantCode("verify with a wrong code", err, connect.CodeInvalidArgument)
	// Made once: 30 seconds later there is another valid code.
	used := code(first.GetSecret())
	if _, err := teams.VerifyTOTP(session, &paasv1.VerifyTOTPRequest{Code: used}); err != nil {
		t.Fatal(err)
	}
	if done, err := login(used); err != nil || done.GetToken() == "" {
		t.Fatalf("login after enrolling = %v, %v", done, err)
	}
	_, err = login(used)
	wantCode("the same code again", err, connect.CodeUnauthenticated)
	_, err = teams.EnableTOTP(session, &paasv1.EnableTOTPRequest{CurrentCode: used})
	wantCode("the same code again to replace", err, connect.CodeInvalidArgument)
	forgetLastCode()

	// 2FA is on: the session alone cannot replace it.
	_, err = teams.EnableTOTP(session, &paasv1.EnableTOTPRequest{})
	wantCode("replace without a code", err, connect.CodeFailedPrecondition)
	_, err = teams.EnableTOTP(session, &paasv1.EnableTOTPRequest{CurrentCode: wrong(first.GetSecret())})
	wantCode("replace with a wrong code", err, connect.CodeInvalidArgument)
	_, err = login("")
	wantCode("login without a code", err, connect.CodeFailedPrecondition)

	// The old authenticator works until the new one is verified, and not after.
	second, err := teams.EnableTOTP(session, &paasv1.EnableTOTPRequest{CurrentCode: code(first.GetSecret())})
	if err != nil {
		t.Fatal(err)
	}
	forgetLastCode()
	if _, err := login(code(first.GetSecret())); err != nil {
		t.Fatalf("old authenticator before verifying the new one: %v", err)
	}
	_, err = login(code(second.GetSecret()))
	wantCode("new authenticator before verifying it", err, connect.CodeUnauthenticated)
	if _, err := teams.VerifyTOTP(session, &paasv1.VerifyTOTPRequest{Code: code(second.GetSecret())}); err != nil {
		t.Fatal(err)
	}
	if _, err := login(code(second.GetSecret())); err != nil {
		t.Fatalf("new authenticator: %v", err)
	}
	_, err = login(code(first.GetSecret()))
	wantCode("old authenticator after the change", err, connect.CodeUnauthenticated)

	for range authAttemptLimit {
		_, _ = login("000000")
	}
	forgetLastCode()
	_, err = login(code(second.GetSecret()))
	wantCode("right code after too many wrong ones", err, connect.CodeResourceExhausted)

	var enabled, replaced int
	if err := systemPool.QueryRow(ctx, `
		SELECT COUNT(*) FILTER (WHERE action = 'user.totp_enabled'), COUNT(*) FILTER (WHERE action = 'user.totp_replaced')
		FROM audit_events WHERE organization_id = $1::uuid`, org).Scan(&enabled, &replaced); err != nil {
		t.Fatal(err)
	}
	if enabled != 1 || replaced != 1 {
		t.Errorf("audit: enabled=%d replaced=%d, want 1 and 1", enabled, replaced)
	}
}
