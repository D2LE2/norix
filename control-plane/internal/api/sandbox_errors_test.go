package api

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

// A program decides with these, so they do not change (#385).
func TestSandboxErrors(t *testing.T) {
	for reason, want := range map[db.SandboxReason]struct {
		name string
		code connect.Code
	}{
		db.SandboxInvalid:     {"SANDBOX_ERROR_REASON_INVALID", connect.CodeInvalidArgument},
		db.SandboxNotFound:    {"SANDBOX_ERROR_REASON_NOT_FOUND", connect.CodeNotFound},
		db.SandboxQuota:       {"SANDBOX_ERROR_REASON_QUOTA", connect.CodeFailedPrecondition},
		db.SandboxNoNode:      {"SANDBOX_ERROR_REASON_NO_NODE", connect.CodeFailedPrecondition},
		db.SandboxIsolation:   {"SANDBOX_ERROR_REASON_ISOLATION", connect.CodeFailedPrecondition},
		db.SandboxNodeOffline: {"SANDBOX_ERROR_REASON_NODE_OFFLINE", connect.CodeUnavailable},
		db.SandboxNotRunning:  {"SANDBOX_ERROR_REASON_NOT_RUNNING", connect.CodeFailedPrecondition},
		db.SandboxFileError:   {"SANDBOX_ERROR_REASON_FILE", connect.CodeFailedPrecondition},
		db.SandboxUnsupported: {"SANDBOX_ERROR_REASON_UNSUPPORTED", connect.CodeUnimplemented},
		db.SandboxStart:       {"SANDBOX_ERROR_REASON_START", connect.CodeFailedPrecondition},
	} {
		var got *connect.Error
		if !errors.As(sandboxError("test", db.SandboxProblemf(reason, "why")), &got) || got.Code() != want.code || got.Message() != "why" || len(got.Details()) != 1 {
			t.Errorf("%s: %v", want.name, got)
			continue
		}
		detail, err := connectproto.UnmarshalErrorDetail(got.Details()[0])
		if err != nil || detail.(*paasv1.SandboxError).GetReason().String() != want.name {
			t.Errorf("%s: %v %v", want.name, detail, err)
		}
	}
	if len(sandboxCodes) != len(paasv1.SandboxErrorReason_name)-1 {
		t.Error("a reason has no code")
	}
	if code := connect.CodeOf(sandboxError("test", context.Canceled)); code != connect.CodeCanceled {
		t.Errorf("a client that left: %v", code)
	}
}
