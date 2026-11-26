package api

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/auth"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

func TestRequireMutator(t *testing.T) {
	if err := requireMutator(auth.SessionIdentity{Role: "owner"}); err != nil {
		t.Fatalf("owner should mutate: %v", err)
	}
	if err := requireMutator(auth.SessionIdentity{Role: "admin"}); err != nil {
		t.Fatalf("admin should mutate: %v", err)
	}
	err := requireMutator(auth.SessionIdentity{Role: "member"})
	if err == nil {
		t.Fatal("member should be denied")
	}
	var connectError *connect.Error
	if !errors.As(err, &connectError) || connectError.Code() != connect.CodePermissionDenied {
		t.Fatalf("want PermissionDenied, got %v", err)
	}
}

func TestExecSandboxRequiresMutator(t *testing.T) {
	ctx := contextWithSession(context.Background(), auth.SessionIdentity{Role: "member", OrganizationID: "00000000-0000-0000-0000-000000000001"})
	_, err := SandboxService{}.ExecSandbox(ctx, &paasv1.ExecSandboxRequest{Id: "x"})
	var connectError *connect.Error
	if !errors.As(err, &connectError) || connectError.Code() != connect.CodePermissionDenied {
		t.Fatalf("member exec: want PermissionDenied, got %v", err)
	}
}
