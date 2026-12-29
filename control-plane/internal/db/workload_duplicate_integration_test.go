package db_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestDuplicateWorkload(t *testing.T) {
	f := newAdoptFixture(t)
	t.Setenv("NORIX_BUILD_SECRETS_KEY", strings.Repeat("ab", 32))
	project := f.home().Projects[0].ID
	staging, err := db.CreateEnvironment(f.ctx, f.app, f.org, project, "Staging", "", db.AuditActor{})
	f.must(err)
	made, err := db.CreateWorkload(f.ctx, f.app, f.org, db.Workload{
		ProjectID: project, Name: "shop", GitURL: "https://example.com/shop.git", Runtime: "container",
		MemoryLimitMB: 96, ContainerPort: 3000, ReplicaCount: 1, PreferredHostPort: 25001,
		Environment:  map[string]string{"KEY": "value", "DATABASE_URL": "postgres://production"},
		VolumeMounts: []db.VolumeMount{{Name: "data", MountPath: "/data"}},
	}, db.AuditActor{})
	f.must(err)
	f.exec(`UPDATE workloads SET image_or_source = 'built:1', update_strategy = 'recreate' WHERE id = $1::uuid`, made.ID)
	f.exec(`INSERT INTO domain_routes (organization_id, workload_id, hostname) VALUES ($1::uuid, $2::uuid, 'shop-617.example.com')`, f.org, made.ID)
	f.exec(`INSERT INTO workload_egress_policies (organization_id, workload_id, mode, allowlist) VALUES ($1::uuid, $2::uuid, 'deny', '[]')`, f.org, made.ID)

	source, err := db.GetWorkload(f.ctx, f.app, f.org, made.ID)
	f.must(err)
	second, err := db.DuplicateWorkload(f.ctx, f.app, f.org, source, staging.ID, "shop", []string{"DATABASE_URL"}, db.AuditActor{})
	f.must(err)
	second, err = db.GetWorkload(f.ctx, f.app, f.org, second.ID)
	f.must(err)
	if second.EnvironmentID != staging.ID || second.GitURL != source.GitURL || second.ContainerPort != 3000 || second.MemoryLimitMB != 96 ||
		second.UpdateStrategy != "recreate" || len(second.VolumeMounts) != 1 {
		t.Errorf("settings: %+v", second)
	}
	if second.ImageOrSource != "pending-build" || second.Status != "pending" || second.PreferredHostPort != 0 {
		t.Errorf("it must be new: %+v", second)
	}
	if len(second.Environment) != 1 || second.Environment["KEY"] != "value" {
		t.Errorf("variables: %v", second.Environment)
	}
	var domains, limits int
	f.must(f.admin.QueryRow(f.ctx, `SELECT (SELECT count(*) FROM domain_routes WHERE workload_id = $1::uuid),
		(SELECT count(*) FROM workload_egress_policies WHERE workload_id = $1::uuid AND mode = 'deny')`, second.ID).Scan(&domains, &limits))
	if domains != 0 || limits != 1 {
		t.Errorf("domains %d, internet limits %d", domains, limits)
	}

	if _, err := db.DuplicateWorkload(f.ctx, f.app, f.org, source, staging.ID, "shop", nil, db.AuditActor{}); err == nil || !strings.Contains(err.Error(), "_name_key") {
		t.Errorf("the same name twice: %v", err)
	}
	source.StackID = "x"
	if _, err := db.DuplicateWorkload(f.ctx, f.app, f.org, source, staging.ID, "other", nil, db.AuditActor{}); !errors.Is(err, db.ErrCannotDuplicate) {
		t.Errorf("a Compose service: %v", err)
	}
}
