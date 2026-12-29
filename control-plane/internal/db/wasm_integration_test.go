package db_test

import (
	"errors"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestWasmFunctionWaitsForANodeAndIsDeleted(t *testing.T) {
	f := newAdoptFixture(t)
	var project string
	f.must(f.admin.QueryRow(f.ctx, `SELECT project_id::text FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&project))
	made, err := db.CreateWasmFunction(f.ctx, f.app, f.org, db.WasmFunction{ProjectID: project, Name: "hash", ImageRef: "https://example.com/hash.wasm"})
	f.must(err)
	status := func() string {
		t.Helper()
		items, err := db.ListWasmFunctions(f.ctx, f.app, f.org, project)
		f.must(err)
		if len(items) == 0 {
			return ""
		}
		return items[0].Status
	}
	if made.Status != "pending" || status() != "pending" {
		t.Fatalf("no node has it yet: %q, %q", made.Status, status())
	}
	f.must(db.ApplyObservedWasm(f.ctx, f.app, f.org, []db.ObservedWasmFunction{{ID: made.ID, Status: "running"}}))
	if status() != "running" {
		t.Fatalf("status %q", status())
	}

	const other = "00000000-0000-4000-8000-0000000000aa"
	if err := db.DeleteWasmFunction(f.ctx, f.app, other, made.ID, db.AuditActor{}); !errors.Is(err, db.ErrWasmFunctionNotFound) {
		t.Fatalf("another organization: %v", err)
	}
	f.must(db.DeleteWasmFunction(f.ctx, f.app, f.org, made.ID, db.AuditActor{}))
	if status() != "" {
		t.Fatal("it is still there")
	}
	for _, id := range []string{made.ID, "not-an-id"} {
		if err := db.DeleteWasmFunction(f.ctx, f.app, f.org, id, db.AuditActor{}); !errors.Is(err, db.ErrWasmFunctionNotFound) {
			t.Fatalf("%s: %v", id, err)
		}
	}
	// The node may answer about it late.
	f.must(db.ApplyObservedWasm(f.ctx, f.app, f.org, []db.ObservedWasmFunction{{ID: made.ID, Status: "running"}}))
}
