package api

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect/v2"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

// A member must not see a password, or copy or replace the data (#511, #512). The request has no id,
// so an allowed role gets past the check and then fails for that.
func TestManagedDatabaseActionsNeedAnAdmin(t *testing.T) {
	service := DatabaseService{}
	calls := map[string]func(context.Context) error{
		"reveal": func(ctx context.Context) error {
			_, err := service.RevealManagedDatabaseUri(ctx, &paasv1.RevealManagedDatabaseUriRequest{})
			return err
		},
		"backup": func(ctx context.Context) error {
			_, err := service.BackupManagedDatabase(ctx, &paasv1.BackupManagedDatabaseRequest{})
			return err
		},
		"restore": func(ctx context.Context) error {
			_, err := service.RestoreManagedDatabase(ctx, &paasv1.RestoreManagedDatabaseRequest{})
			return err
		},
		"backup plan": func(ctx context.Context) error {
			_, err := service.SetManagedDatabaseBackups(ctx, &paasv1.SetManagedDatabaseBackupsRequest{})
			return err
		},
		"add a replica": func(ctx context.Context) error {
			_, err := service.AddManagedDatabaseReplica(ctx, &paasv1.AddManagedDatabaseReplicaRequest{})
			return err
		},
		"remove a replica": func(ctx context.Context) error {
			_, err := service.RemoveManagedDatabaseReplica(ctx, &paasv1.RemoveManagedDatabaseReplicaRequest{})
			return err
		},
		"promote a replica": func(ctx context.Context) error {
			_, err := service.PromoteManagedDatabaseReplica(ctx, &paasv1.PromoteManagedDatabaseReplicaRequest{})
			return err
		},
		"delete a backup": func(ctx context.Context) error {
			_, err := service.DeleteManagedDatabaseBackup(ctx, &paasv1.DeleteManagedDatabaseBackupRequest{})
			return err
		},
	}
	for name, call := range calls {
		for role, want := range map[string]connect.Code{
			"member": connect.CodePermissionDenied,
			"viewer": connect.CodePermissionDenied,
			"admin":  connect.CodeInvalidArgument,
			"owner":  connect.CodeInvalidArgument,
		} {
			ctx := contextWithSession(context.Background(), auth.SessionIdentity{UserID: "u", OrganizationID: "o", Role: role})
			var failure *connect.Error
			if err := call(ctx); !errors.As(err, &failure) || failure.Code() != want {
				t.Errorf("%s as %s = %v, want %v", name, role, failure, want)
			}
		}
	}
}
