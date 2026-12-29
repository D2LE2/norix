package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func signGitHubBody(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestVerifyGitHubSignature(t *testing.T) {
	body := []byte(`{"ref":"refs/heads/main"}`)
	secret := "webhook-secret-token"

	if !verifyGitHubSignature(secret, signGitHubBody(secret, body), body) {
		t.Fatal("valid signature rejected")
	}
	if verifyGitHubSignature(secret, signGitHubBody("other", body), body) {
		t.Fatal("invalid signature accepted")
	}
	if verifyGitHubSignature(secret, "", body) {
		t.Fatal("missing signature accepted")
	}
	if verifyGitHubSignature(secret, "sha1=deadbeef", body) {
		t.Fatal("wrong algorithm accepted")
	}
	if verifyGitHubSignature("", signGitHubBody(secret, body), body) {
		t.Fatal("empty secret accepted")
	}
}

func TestGitHubWebhookRequiresSignature(t *testing.T) {
	// Unknown token path still 401 before signature; with nil pool we only assert
	// the handler rejects missing signature when token lookup is short-circuited.
	// Unit coverage for verifyGitHubSignature above; integration needs DB.
	handler := http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		token := "tok"
		body := []byte(`{}`)
		if !verifyGitHubSignature(token, request.Header.Get("X-Hub-Signature-256"), body) {
			http.Error(response, "invalid signature", http.StatusUnauthorized)
			return
		}
		response.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodPost, "/hooks/github/tok", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing sig status = %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/hooks/github/tok", strings.NewReader(`{}`))
	req.Header.Set("X-Hub-Signature-256", signGitHubBody("tok", []byte(`{}`)))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid sig status = %d", rec.Code)
	}
}

func TestGitHubPushBuildRef(t *testing.T) {
	cases := []struct {
		name      string
		event     string
		payload   githubPushPayload
		wantRef   string
		buildable bool
	}{
		{name: "branch push", event: "push", payload: githubPushPayload{Ref: "refs/heads/feature/x"}, wantRef: "feature/x", buildable: true},
		{name: "no event header treated as push", payload: githubPushPayload{Ref: "refs/heads/main"}, wantRef: "main", buildable: true},
		{name: "empty ref uses the branch of the application", event: "push", buildable: true},
		{name: "ping ignored", event: "ping", payload: githubPushPayload{Ref: "refs/heads/main"}},
		{name: "pull_request ignored", event: "pull_request"},
		{name: "tag push ignored", event: "push", payload: githubPushPayload{Ref: "refs/tags/v1.0.0"}},
		{name: "branch deletion ignored", event: "push", payload: githubPushPayload{Ref: "refs/heads/old", Deleted: true}},
		{name: "bare refs/heads/ ignored", event: "push", payload: githubPushPayload{Ref: "refs/heads/"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ref, buildable, reason := githubPushBuildRef(tc.event, tc.payload)
			if buildable != tc.buildable {
				t.Fatalf("buildable = %v (reason %q), want %v", buildable, reason, tc.buildable)
			}
			if buildable && ref != tc.wantRef {
				t.Fatalf("ref = %q, want %q", ref, tc.wantRef)
			}
			if !buildable && reason == "" {
				t.Fatal("ignored delivery must carry a reason")
			}
		})
	}
}
